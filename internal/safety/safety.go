// Package safety implements the Windows Safety Guard: every path Jarvis might
// scan, move, rename, recycle or quarantine is classified into one of four
// protection levels, and every action is checked against that level at the
// moment it runs.
//
//	Level 1 – Critical Windows files: never modified, no override.
//	Level 2 – Installed programs and app data: warning + explicit approval,
//	          never touched by automatic or scheduled operations.
//	Level 3 – Personal files: allowed with normal confirmation and undo.
//	Level 4 – Unknown or risky: risk warning + explicit approval, never automatic.
package safety

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"jarvis/internal/config"
	"jarvis/internal/winx"
)

// Level is a protection level.
type Level int

// Protection levels.
const (
	Critical Level = 1
	Program  Level = 2
	Personal Level = 3
	Unknown  Level = 4
)

// Name returns a human-readable level name.
func (l Level) Name() string {
	switch l {
	case Critical:
		return winx.Local("Critical Windows file")
	case Program:
		return "Installed program"
	case Personal:
		return "Personal file"
	default:
		return "Unknown / risky"
	}
}

// Verdict is the classification of one path.
type Verdict struct {
	Path      string   `json:"path"`
	Level     Level    `json:"level"`
	LevelName string   `json:"levelName"`
	Reason    string   `json:"reason"`
	App       string   `json:"app,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

// AppDir associates an install folder with an application name.
type AppDir struct {
	Path string
	Name string
}

// Rule is a user-defined protection.
type Rule struct {
	Path  string `json:"path"`
	Level Level  `json:"level"`
	Note  string `json:"note"`
}

// Env is everything the classifier needs to know about this PC.
type Env struct {
	Sys            winx.SystemDirs
	Known          config.Known
	AppDirs        []AppDir
	PluginDirs     []string
	CacheDirs      []string
	PersonalRoots  []string
	CustomRules    []Rule
	Exclusions     []string
	JarvisDirs     []string
	QuarantineDirs []string
}

type prefixRule struct {
	root   string // normalised
	level  Level
	reason string
	app    string
	tag    string
	exact  bool // matches only the folder itself, not its contents
}

// Guard classifies paths. It is safe for concurrent use; call Update when the
// environment changes (e.g. after an inventory scan).
type Guard struct {
	mu         sync.RWMutex
	env        Env
	rules      []prefixRule
	exclusions []string
	lock       func() bool
	meta       func(path string, owner bool) winx.FileMeta
	resolve    func(path string) string
}

// NewGuard builds a guard. lockFn reports whether the Permanent Safety Lock is on.
func NewGuard(env Env, lockFn func() bool) *Guard {
	g := &Guard{lock: lockFn, meta: winx.FileMetaOf, resolve: resolveReal}
	g.Update(env)
	return g
}

// SetMetaFunc overrides file attribute lookup (used by tests).
func (g *Guard) SetMetaFunc(f func(string, bool) winx.FileMeta) { g.meta = f }

// SetResolveFunc overrides real-path resolution (used by tests).
func (g *Guard) SetResolveFunc(f func(string) string) { g.resolve = f }

// Env returns the current environment.
func (g *Guard) Env() Env {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.env
}

// LockEnabled reports the Permanent Safety Lock state.
func (g *Guard) LockEnabled() bool { return g.lock == nil || g.lock() }

// Norm normalises a path for comparison: forward slashes, lower case, cleaned,
// no \\?\ prefix, no trailing slash (except a drive root such as "c:/").
func Norm(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if lp := strings.ToLower(p); strings.HasPrefix(lp, "//?/unc/") {
		p = "//" + p[len("//?/unc/"):]
	} else if strings.HasPrefix(p, "//?/") || strings.HasPrefix(p, "//./") {
		p = p[4:]
	}
	unc := strings.HasPrefix(p, "//")
	p = path.Clean(p)
	if unc && !strings.HasPrefix(p, "//") {
		p = "/" + p
	}
	p = strings.ToLower(p)
	if len(p) == 2 && p[1] == ':' {
		p += "/"
	}
	return p
}

func under(p, root string) bool {
	if root == "" || p == "" {
		return false
	}
	if p == root {
		return true
	}
	if strings.HasSuffix(root, "/") {
		return strings.HasPrefix(p, root)
	}
	return strings.HasPrefix(p, root+"/")
}

func isDriveRoot(p string) bool {
	return (len(p) == 3 && p[1] == ':' && p[2] == '/') || p == "/"
}

// Update rebuilds the rule table from a new environment.
func (g *Guard) Update(env Env) {
	var rules []prefixRule
	add := func(p string, l Level, reason, app, tag string, exact bool) {
		n := Norm(p)
		if n == "" {
			return
		}
		rules = append(rules, prefixRule{root: n, level: l, reason: reason, app: app, tag: tag, exact: exact})
	}
	s := env.Sys
	if s.Mac {
		macRules(env, add)
	} else {
		windowsRules(env, add)
	}
	// ---- custom rules (user-defined protections are always at least as strict)
	for _, r := range env.CustomRules {
		if r.Level >= Critical && r.Level <= Unknown {
			add(r.Path, r.Level, "Protected by your rule: "+r.Note, "", "custom", false)
		}
	}

	var ex []string
	for _, e := range env.Exclusions {
		if n := Norm(e); n != "" {
			ex = append(ex, n)
		}
	}
	g.mu.Lock()
	g.env, g.rules, g.exclusions = env, rules, ex
	g.mu.Unlock()
}

// addRule adds one built-in rule.
type addRule func(p string, l Level, reason, app, tag string, exact bool)

// appRules protects the folders of installed applications.
func appRules(env Env, broad []string, add addRule) {
	for _, a := range env.AppDirs {
		// Ignore bogus install locations (drive roots, Program Files itself, or a
		// folder that contains personal folders) so they can't mislabel user data.
		n := Norm(a.Path)
		if n == "" || isDriveRoot(n) {
			continue
		}
		tooBroad := false
		for _, b := range broad {
			if bn := Norm(b); bn != "" && under(bn, n) {
				tooBroad = true
				break
			}
		}
		if !tooBroad {
			add(a.Path, Program, "Installed application folder", a.Name, "", false)
		}
	}
}

func windowsRules(env Env, add addRule) {
	s := env.Sys
	sysDrive := Norm(s.SystemDrive)
	if sysDrive != "" && !strings.HasSuffix(sysDrive, "/") {
		sysDrive += "/"
	}

	// ---- Level 1: critical Windows locations (built-in, cannot be edited)
	add(s.SystemRoot, Critical, "Windows system folder", "Windows", "", false)
	if sysDrive != "" {
		for _, d := range []string{"boot", "recovery", "efi", "$windows.~bt", "$windows.~ws", "$winreagent", "$sysreset",
			"config.msi", "documents and settings", "perflogs", "$getcurrent", "windows.old", "onedrivetemp", "msocache"} {
			add(sysDrive+d, Critical, "Windows boot, recovery or setup files", "Windows", "", false)
		}
		for _, f := range []string{"bootmgr", "bootnxt", "pagefile.sys", "hiberfil.sys", "swapfile.sys", "dumpstack.log",
			"dumpstack.log.tmp", "bootsect.bak", "autoexec.bat", "config.sys"} {
			add(sysDrive+f, Critical, "Windows boot or memory file", "Windows", "", true)
		}
	}
	for _, d := range []string{s.ProgramFiles, s.ProgramFilesX86, s.ProgramData, s.CommonFiles, s.CommonFilesX86,
		s.UsersRoot, s.UserProfile, s.AppData, s.LocalAppData, s.PublicDir, s.StartMenuUser, s.StartMenuCommon} {
		add(d, Critical, "Core Windows folder (the folder itself)", "Windows", "", true)
	}
	if s.UsersRoot != "" {
		for _, d := range []string{"default", "default user", "all users"} {
			add(filepath.Join(s.UsersRoot, d), Critical, "Windows default user profile", "Windows", "", false)
		}
	}
	if s.LocalAppData != "" {
		add(filepath.Join(s.LocalAppData, "Microsoft", "Windows"), Critical, "Windows shell and user registry data", "Windows", "", false)
	}
	for _, k := range []string{env.Known.Home, env.Known.Documents, env.Known.Downloads, env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos, s.OneDrive} {
		add(k, Critical, "Windows known folder (the folder itself)", "Windows", "", true)
	}

	// ---- Level 3 refinements that sit inside Level 2 areas
	add(s.Temp, Personal, "Temporary files folder", "", "temp", false)
	if s.LocalAppData != "" {
		add(filepath.Join(s.LocalAppData, "Temp"), Personal, "Temporary files folder", "", "temp", false)
		add(filepath.Join(s.LocalAppData, "CrashDumps"), Personal, "Application crash dumps", "", "cache", false)
	}
	for _, c := range env.CacheDirs {
		add(c, Personal, "Application cache (rebuilt automatically)", "", "cache", false)
	}
	for _, q := range env.QuarantineDirs {
		add(q, Personal, "Jarvis quarantine", "Jarvis", "quarantine", false)
	}

	// ---- Level 2: installed programs and application data
	broad := []string{s.UserProfile, s.UsersRoot, s.ProgramFiles, s.ProgramFilesX86, s.ProgramData, s.AppData, s.LocalAppData,
		env.Known.Documents, env.Known.Downloads, env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos, s.OneDrive}
	appRules(env, broad, add)
	for _, p := range env.PluginDirs {
		add(p, Program, "Creative application plug-in folder", "", "plugin", false)
	}
	for _, j := range env.JarvisDirs {
		add(j, Program, "Jarvis program or data folder", "Jarvis", "", false)
	}
	add(s.ProgramFiles, Program, "Program Files", "", "", false)
	add(s.ProgramFilesX86, Program, "Program Files (x86)", "", "", false)
	add(s.CommonFiles, Program, "Shared program components", "", "", false)
	add(s.CommonFilesX86, Program, "Shared program components", "", "", false)
	add(s.ProgramData, Program, "Application data for all users", "", "", false)
	add(s.AppData, Program, "Application settings (AppData\\Roaming)", "", "", false)
	add(s.LocalAppData, Program, "Application data (AppData\\Local)", "", "", false)
	add(s.StartMenuUser, Program, "Start menu shortcuts", "", "", false)
	add(s.StartMenuCommon, Program, "Start menu shortcuts", "", "", false)
	if s.UserProfile != "" {
		add(filepath.Join(s.UserProfile, "AppData"), Program, "Application data", "", "", false)
	}

	// ---- Level 3: personal locations
	for _, k := range []string{env.Known.Documents, env.Known.Downloads, env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos, s.OneDrive} {
		add(k, Personal, "Personal folder", "", "", false)
	}
	for _, p := range env.PersonalRoots {
		add(p, Personal, "Folder you marked as personal", "", "", false)
	}
	add(s.UserProfile, Personal, "Your user folder", "", "", false)
}

// classifyNorm applies the rule table to a normalised path. Exact rules win
// for the folder itself; otherwise the deepest (longest) matching root wins,
// and when two roots are equally deep the stricter (lower) level wins. Custom
// rules can only make a path stricter.
func (g *Guard) classifyNorm(n string) Verdict {
	v := Verdict{Level: Unknown, Reason: "Location not recognised as personal or program data"}
	if n == "" {
		v.Level, v.Reason = Critical, "Empty path"
		return v
	}
	if isDriveRoot(n) {
		v.Level, v.Reason, v.App = Critical, "Drive root", "Windows"
		return v
	}
	if strings.HasPrefix(n, "//") {
		v.Reason = "Network location"
		v.Tags = append(v.Tags, "network")
	}
	// alternate data streams / device paths
	if strings.Count(n, ":") > 1 || (strings.Contains(n, ":") && !(len(n) > 1 && n[1] == ':')) {
		v.Level, v.Reason = Critical, "Device path or alternate data stream"
		return v
	}
	segs := strings.Split(n, "/")
	if v, ok := g.macPath(n, segs); ok {
		return g.stricter(n, v)
	}
	for _, s := range segs {
		if s == "system volume information" || s == "$recycle.bin" {
			v.Level, v.Reason, v.App = Critical, "Windows system-managed folder", "Windows"
			return v
		}
	}
	g.mu.RLock()
	rules := g.rules
	g.mu.RUnlock()
	var best *prefixRule
	var custom *prefixRule
	for i := range rules {
		r := &rules[i]
		if r.exact {
			if n == r.root && r.level == Critical {
				return Verdict{Level: Critical, Reason: r.reason, App: r.app}
			}
			continue
		}
		if !under(n, r.root) {
			continue
		}
		if r.tag == "custom" {
			if custom == nil || r.level < custom.level {
				custom = r
			}
			continue
		}
		if best == nil || len(r.root) > len(best.root) || (len(r.root) == len(best.root) && r.level < best.level) {
			best = r
		}
	}
	if best != nil {
		v = Verdict{Level: best.level, Reason: best.reason, App: best.app}
		if best.tag != "" {
			v.Tags = append(v.Tags, best.tag)
		}
		if best.level == Program && v.App == "" {
			v.App = guessApp(n, best.root)
		}
	}
	if custom != nil && custom.level < v.Level {
		v.Level, v.Reason = custom.level, custom.reason
		v.Tags = append(v.Tags, "custom")
	}
	// Other drives: program-looking folders are treated as Level 2.
	if v.Level == Unknown {
		for _, s := range segs {
			switch s {
			case "program files", "program files (x86)", "programdata", "steamlibrary", "steamapps", "epic games", "windowsapps", "xboxgames":
				v.Level, v.Reason = Program, "Program installation folder on another drive"
				v.App = guessApp(n, "")
			case "windows":
				if len(segs) > 1 && segs[1] == "windows" { // X:\Windows on another drive (e.g. old installs)
					v.Level, v.Reason, v.App = Critical, "Windows system folder on another drive", "Windows"
					return v
				}
			}
		}
	}
	return v
}

func guessApp(n, root string) string {
	rest := strings.TrimPrefix(n, root)
	rest = strings.TrimPrefix(rest, "/")
	parts := strings.Split(rest, "/")
	if root == "" {
		for i, p := range parts {
			if (p == "program files" || p == "program files (x86)" || p == "steamapps") && i+1 < len(parts) {
				return titleCase(parts[i+1])
			}
		}
		return ""
	}
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	name := parts[0]
	if len(parts) > 1 && (name == "adobe" || name == "blackmagic design" || name == "microsoft" || name == "common files" || name == "programs" || name == "packages") {
		name = name + " / " + parts[1]
	}
	return titleCase(name)
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 && w[0] >= 'a' && w[0] <= 'z' {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// Classify returns the protection level for a path, also considering file
// attributes, TrustedInstaller ownership and the resolved real location (so a
// junction inside Documents that points into C:\Windows is still Level 1).
func (g *Guard) Classify(p string) Verdict {
	n := Norm(p)
	v := g.classifyNorm(n)
	v.Path = p
	if v.Level == Critical {
		v.LevelName = v.Level.Name()
		return v
	}
	if g.resolve != nil {
		if real := g.resolve(p); real != "" && Norm(real) != n {
			rv := g.classifyNorm(Norm(real))
			if rv.Level < v.Level {
				rv.Path = p
				rv.Reason = rv.Reason + " (reached through a link)"
				rv.Tags = append(rv.Tags, "link-target")
				v = rv
			}
		}
	}
	if g.meta != nil && v.Level != Critical {
		m := g.meta(p, true)
		if m.Exists {
			if m.OwnedByTrustedInstall {
				v.Level, v.Reason, v.App = Critical, "Owned by Windows (TrustedInstaller)", "Windows"
				v.Tags = append(v.Tags, "trustedinstaller")
			} else if m.Reparse {
				if v.Level == Personal {
					v.Level = Unknown
				}
				v.Reason = "Link or junction (target may be elsewhere)"
				v.Tags = append(v.Tags, "reparse")
			} else if m.System && v.Level == Personal {
				v.Level, v.Reason = Unknown, "File marked as a system file"
				v.Tags = append(v.Tags, "system-attribute")
			}
			if m.Hidden {
				v.Tags = append(v.Tags, "hidden")
			}
		}
	}
	v.LevelName = v.Level.Name()
	return v
}

// IsExcluded reports whether a path is inside a user scan exclusion.
func (g *Guard) IsExcluded(p string) bool {
	n := Norm(p)
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, e := range g.exclusions {
		if under(n, e) {
			return true
		}
	}
	return false
}

// CanScanInto reports whether a recursive scan may descend into a folder.
// Level 1 folders and exclusions are never scanned.
func (g *Guard) CanScanInto(dir string) (bool, string) {
	if g.IsExcluded(dir) {
		return false, "Excluded in Settings"
	}
	if g.meta != nil {
		if m := g.meta(dir, false); m.Exists && m.Reparse {
			return false, "Links and junctions are not followed"
		}
	}
	// Judge the folder by what lives inside it: Downloads itself is protected
	// from being moved, but its contents are personal and may be scanned.
	v := g.Classify(filepath.Join(dir, "_jarvis_probe_"))
	if v.Level == Critical {
		return false, v.Reason
	}
	return true, ""
}

// ----------------------------------------------------------------- actions

// Action kinds checked by Check.
const (
	ActMove       = "move"
	ActRename     = "rename"
	ActRecycle    = "recycle"
	ActQuarantine = "quarantine"
	ActRemoveDir  = "rmdir"
	ActWriteInto  = "write-into" // creating files inside a folder (organizer/restore/transfer destinations)
)

// Mode describes who is asking.
type Mode struct {
	Automatic bool   // scheduled / unattended operation
	Feature   string // organizer | renamer | cleanup | restore | transfer
	AckLevel2 bool   // user explicitly approved Level 2 warnings
	AckLevel4 bool   // user explicitly approved Level 4 risk warnings
}

// Decision is the outcome of a safety check.
type Decision struct {
	Allowed bool    `json:"allowed"`
	Verdict Verdict `json:"verdict"`
	Needs   string  `json:"needs,omitempty"` // "", "level2", "level4"
	Message string  `json:"message"`
}

// Check decides whether an action may run on a path right now.
func (g *Guard) Check(action, p string, m Mode) Decision {
	v := g.Classify(p)
	d := Decision{Verdict: v}
	if g.IsExcluded(p) && action != ActWriteInto {
		d.Message = "Blocked: this location is excluded in Settings > Safety."
		return d
	}
	switch v.Level {
	case Critical:
		d.Message = fmt.Sprintf(winx.Local("Blocked by Windows Safety Guard (Level 1): %s. Jarvis never changes critical Windows files, and this cannot be overridden."), v.Reason)
		return d
	case Program:
		if m.Automatic {
			d.Message = "Blocked: automatic operations never change program files (Level 2)."
			return d
		}
		if m.Feature == "organizer" || action == ActWriteInto && m.Feature != "restore" {
			d.Message = fmt.Sprintf("Blocked: %s belongs to installed software (Level 2). The organizer and transfers never move files into or out of program folders.", nonEmpty(v.App, "This location"))
			return d
		}
		if !m.AckLevel2 {
			d.Needs = "level2"
			d.Message = fmt.Sprintf("Warning (Level 2): %s. Changing it may break %s. Prefer the official uninstaller.", v.Reason, nonEmpty(v.App, "the program that uses it"))
			return d
		}
	case Unknown:
		if m.Automatic {
			d.Message = "Blocked: automatic operations only run in personal folders."
			return d
		}
		if !m.AckLevel4 {
			d.Needs = "level4"
			d.Message = fmt.Sprintf("Risk warning (Level 4): %s. Jarvis can't confirm this is a personal file; changing it could affect other software.", v.Reason)
			return d
		}
	}
	d.Allowed = true
	d.Message = "Allowed (" + v.LevelName + ")"
	return d
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// BuiltinRules returns the Level 1 and Level 2 rules for display in Settings.
func (g *Guard) BuiltinRules() []Verdict {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := []Verdict{}
	seen := map[string]bool{}
	for _, r := range g.rules {
		if r.tag == "custom" || seen[r.root] {
			continue
		}
		seen[r.root] = true
		reason := r.reason
		if r.exact {
			reason += " — the folder itself"
		}
		out = append(out, Verdict{Path: r.root, Level: r.level, LevelName: r.level.Name(), Reason: reason, App: r.app})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level < out[j].Level
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func resolveReal(p string) string {
	dir := filepath.Dir(p)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	return filepath.Join(real, filepath.Base(p))
}
