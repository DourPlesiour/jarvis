package safety

import (
	"path"
	"strings"
)

// macRules is the rule table for macOS.
func macRules(env Env, add addRule) {
	s, home := env.Sys, env.Sys.UserProfile

	// ---- Level 1: macOS itself
	for _, d := range []string{"/System", "/usr", "/bin", "/sbin", "/private", "/etc", "/var", "/tmp", "/dev", "/cores", "/.vol", "/Library/Apple"} {
		add(d, Critical, "Part of macOS", "macOS", "", false)
	}
	for _, d := range []string{"/Applications", "/Library", "/Users", "/Users/Shared", "/Volumes", "/opt", home, home + "/Library", s.LocalAppData,
		home + "/Library/Mobile Documents", home + "/Library/CloudStorage"} {
		add(d, Critical, "Core macOS folder (the folder itself)", "macOS", "", true)
	}
	for _, k := range []string{env.Known.Home, env.Known.Documents, env.Known.Downloads, env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos} {
		add(k, Critical, "Personal folder (the folder itself)", "macOS", "", true)
	}
	add(home+"/Library/Keychains", Critical, "Your passwords and keys", "macOS", "", false)

	// ---- Level 3 refinements inside protected areas
	add(s.Temp, Personal, "Temporary files folder", "", "temp", false)
	if strings.HasPrefix(s.Temp, "/var/") {
		add("/private"+s.Temp, Personal, "Temporary files folder", "", "temp", false)
	}
	for _, c := range env.CacheDirs {
		add(c, Personal, "Application cache (rebuilt automatically)", "", "cache", false)
	}
	for _, q := range env.QuarantineDirs {
		add(q, Personal, "Jarvis quarantine", "Jarvis", "quarantine", false)
	}

	// ---- Level 2: apps and their data
	appRules(env, []string{home, "/Users", "/Applications", "/Library", home + "/Library", s.LocalAppData, env.Known.Documents, env.Known.Downloads,
		env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos}, add)
	for _, p := range env.PluginDirs {
		add(p, Program, "Creative application plug-in folder", "", "plugin", false)
	}
	for _, j := range env.JarvisDirs {
		add(j, Program, "Jarvis program or data folder", "Jarvis", "", false)
	}
	add("/Applications", Program, "Applications", "", "", false)
	add(home+"/Applications", Program, "Applications", "", "", false)
	add("/Library", Program, "Application data for everyone on this Mac", "", "", false)
	add("/opt", Program, "Command-line programs", "", "", false)
	add("/usr/local", Program, "Command-line programs", "", "", false)
	add(home+"/Library", Program, "Application data and settings", "", "", false)
	add(home+"/.Trash", Program, "The Trash", "", "", false)

	// ---- Level 3: personal locations
	for _, k := range []string{env.Known.Documents, env.Known.Downloads, env.Known.Desktop, env.Known.Music, env.Known.Pictures, env.Known.Videos} {
		add(k, Personal, "Personal folder", "", "", false)
	}
	add(home+"/Library/Mobile Documents/com~apple~CloudDocs", Personal, "iCloud Drive", "", "", false)
	add(home+"/Library/CloudStorage", Personal, "Cloud files", "", "", false)
	for _, p := range env.PersonalRoots {
		add(p, Personal, "Folder you marked as personal", "", "", false)
	}
	add(home, Personal, "Your user folder", "", "", false)
}

// macPackages are folders that macOS shows as one file. What is inside belongs
// together and is never moved on its own.
var macPackages = map[string]bool{".app": true, ".photoslibrary": true, ".aplibrary": true, ".musiclibrary": true, ".tvlibrary": true, ".fcpbundle": true,
	".imovielibrary": true, ".logicx": true, ".band": true, ".bundle": true, ".framework": true, ".plugin": true, ".component": true, ".vst": true, ".vst3": true,
	".pages": true, ".numbers": true, ".key": true, ".rtfd": true, ".xcodeproj": true, ".sparsebundle": true, ".lrdata": true, ".lrlibrary": true, ".kext": true}

// IsMacPackage reports whether a folder name is one of those.
func IsMacPackage(name string) bool { return macPackages[strings.ToLower(path.Ext(name))] }

// macPath handles what a rule table can't say: packages, hidden settings and
// the top of other volumes.
func (g *Guard) macPath(n string, segs []string) (Verdict, bool) {
	g.mu.RLock()
	sys := g.env.Sys
	g.mu.RUnlock()
	if !sys.Mac {
		return Verdict{}, false
	}
	if len(segs) == 3 && segs[1] == "volumes" {
		return Verdict{Level: Critical, Reason: "Top of a drive", App: "macOS"}, true
	}
	for _, s := range segs {
		switch s {
		case ".trashes", ".spotlight-v100", ".fseventsd", ".documentrevisions-v100", ".temporaryitems":
			return Verdict{Level: Critical, Reason: "macOS system-managed folder", App: "macOS"}, true
		}
	}
	if under(n, "/system") || under(n, "/usr") && !under(n, "/usr/local") {
		return Verdict{}, false
	}
	for i, s := range segs[:len(segs)-1] {
		if macPackages[path.Ext(s)] && len(s) > len(path.Ext(s)) {
			return Verdict{Level: Program, Reason: "Part of " + segs[i], App: titleCase(strings.TrimSuffix(s, path.Ext(s)))}, true
		}
	}
	// .ssh, .config and other hidden settings directly in the home folder
	if home := Norm(sys.UserProfile); home != "" && strings.HasPrefix(n, home+"/.") {
		return Verdict{Level: Program, Reason: "Hidden settings of an app or tool"}, true
	}
	return Verdict{}, false
}

// stricter applies your own rules to a verdict that didn't come from the table.
func (g *Guard) stricter(n string, v Verdict) Verdict {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, r := range g.rules {
		if r.tag == "custom" && r.level < v.Level && under(n, r.root) {
			v.Level, v.Reason = r.level, r.reason
			v.Tags = []string{"custom"}
		}
	}
	return v
}
