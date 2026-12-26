// Package plugins inventories plug-ins, extensions, scripts and presets for
// creative applications (After Effects, Premiere Pro, DaVinci Resolve,
// Photoshop, OFX and audio hosts). It reads only — nothing is modified.
package plugins

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Location is a folder to scan.
type Location struct {
	ID       int64  `json:"id"`
	Path     string `json:"path"`
	Host     string `json:"host"`
	Kind     string `json:"kind"` // hint: plugins | scripts | presets | extensions | luts | audio
	Custom   bool   `json:"custom"`
	Exists   bool   `json:"exists"`
	Enabled  bool   `json:"enabled"`
	MaxDepth int    `json:"-"`
}

// Plugin is one detected item.
type Plugin struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Kind     string `json:"kind"` // plugin | extension | script | preset | lut | font | dependency
	Format   string `json:"format"`
	Version  string `json:"version"`
	Vendor   string `json:"vendor"`
	Path     string `json:"path"`
	Location string `json:"location"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Status   string `json:"status"` // detected | duplicate | unreadable
	DupGroup string `json:"dupGroup"`
	BuiltIn  bool   `json:"builtIn"`
}

// Scan is a saved scan.
type Scan struct {
	ID         int64    `json:"id"`
	StartedAt  string   `json:"startedAt"`
	FinishedAt string   `json:"finishedAt"`
	Locations  []string `json:"locations"`
	Total      int      `json:"total"`
	Duplicates int      `json:"duplicates"`
	Hosts      []string `json:"hosts"`
}

// Manager is the module.
type Manager struct {
	DB    *store.DB
	Sys   winx.SystemDirs
	Known struct{ Documents string }
	// VersionOf reads binary version info (overridable for tests).
	VersionOf func(string) winx.VersionInfo
}

// New creates the manager.
func New(db *store.DB, sys winx.SystemDirs, documents string) *Manager {
	m := &Manager{DB: db, Sys: sys, VersionOf: winx.FileVersion}
	m.Known.Documents = documents
	return m
}

func glob(pattern string) []string {
	m, _ := filepath.Glob(pattern)
	return m
}

// StandardLocations returns the documented plug-in folders for supported hosts.
func (m *Manager) StandardLocations() []Location {
	s := m.Sys
	var out []Location
	add := func(p, host, kind string) {
		if p == "" {
			return
		}
		out = append(out, Location{Path: p, Host: host, Kind: kind, Enabled: true, MaxDepth: 6})
	}
	pf, pfx, cf, cfx, pd, ad := s.ProgramFiles, s.ProgramFilesX86, s.CommonFiles, s.CommonFilesX86, s.ProgramData, s.AppData
	if pf != "" {
		for _, d := range glob(filepath.Join(pf, "Adobe", "Common", "Plug-ins", "*", "MediaCore")) {
			add(d, "After Effects + Premiere Pro (shared)", "plugins")
		}
		for _, d := range glob(filepath.Join(pf, "Adobe", "Adobe After Effects*")) {
			host := "After Effects"
			if v := yearRe.FindString(filepath.Base(d)); v != "" {
				host += " " + v
			}
			add(filepath.Join(d, "Support Files", "Plug-ins"), host, "plugins")
			add(filepath.Join(d, "Support Files", "Scripts"), host, "scripts")
		}
		for _, d := range glob(filepath.Join(pf, "Adobe", "Adobe Premiere Pro*")) {
			host := "Premiere Pro"
			if v := yearRe.FindString(filepath.Base(d)); v != "" {
				host += " " + v
			}
			add(filepath.Join(d, "Plug-ins"), host, "plugins")
		}
		for _, d := range glob(filepath.Join(pf, "Adobe", "Adobe Photoshop*")) {
			add(filepath.Join(d, "Plug-ins"), "Photoshop", "plugins")
		}
		for _, d := range glob(filepath.Join(pf, "Adobe", "Adobe Media Encoder*")) {
			add(filepath.Join(d, "Plug-ins"), "Media Encoder", "plugins")
		}
		add(filepath.Join(pf, "VSTPlugins"), "Audio (VST)", "audio")
		add(filepath.Join(pf, "Steinberg", "VSTPlugins"), "Audio (VST)", "audio")
		add(filepath.Join(pf, "Blackmagic Design", "DaVinci Resolve", "Fusion", "Plugins"), "DaVinci Resolve (Fusion)", "plugins")
	}
	if cf != "" {
		add(filepath.Join(cf, "OFX", "Plugins"), "OFX (DaVinci Resolve, Vegas, Nuke…)", "plugins")
		add(filepath.Join(cf, "Adobe", "Plug-Ins", "CC"), "Photoshop (shared)", "plugins")
		add(filepath.Join(cf, "Adobe", "CEP", "extensions"), "Adobe panels (CEP)", "extensions")
		add(filepath.Join(cf, "Adobe", "UXP", "extensions"), "Adobe panels (UXP)", "extensions")
		add(filepath.Join(cf, "Adobe", "UXP", "Plugins", "External"), "Adobe panels (UXP)", "extensions")
		add(filepath.Join(cf, "VST3"), "Audio (VST3)", "audio")
		add(filepath.Join(cf, "VST2"), "Audio (VST)", "audio")
		add(filepath.Join(cf, "CLAP"), "Audio (CLAP)", "audio")
	}
	if cfx != "" && !strings.EqualFold(cfx, cf) {
		add(filepath.Join(cfx, "Adobe", "CEP", "extensions"), "Adobe panels (CEP)", "extensions")
		add(filepath.Join(cfx, "OFX", "Plugins"), "OFX (32-bit hosts)", "plugins")
	}
	_ = pfx
	if pd != "" {
		bm := filepath.Join(pd, "Blackmagic Design", "DaVinci Resolve", "Support")
		add(filepath.Join(bm, "LUT"), "DaVinci Resolve", "luts")
		add(filepath.Join(bm, "Workflow Integration Plugins"), "DaVinci Resolve", "extensions")
		add(filepath.Join(bm, "Fusion", "Scripts"), "DaVinci Resolve (Fusion)", "scripts")
		add(filepath.Join(bm, "Fusion", "Templates"), "DaVinci Resolve (Fusion)", "presets")
		add(filepath.Join(bm, "Fusion", "Fuses"), "DaVinci Resolve (Fusion)", "scripts")
	}
	if ad != "" {
		add(filepath.Join(ad, "Adobe", "CEP", "extensions"), "Adobe panels (CEP)", "extensions")
		add(filepath.Join(ad, "Adobe", "UXP", "Plugins", "External"), "Adobe panels (UXP)", "extensions")
		add(filepath.Join(ad, "Adobe", "Common", "Essential Graphics"), "Premiere Pro", "presets")
		bm := filepath.Join(ad, "Blackmagic Design", "DaVinci Resolve", "Support", "Fusion")
		add(filepath.Join(bm, "Scripts"), "DaVinci Resolve (Fusion)", "scripts")
		add(filepath.Join(bm, "Templates"), "DaVinci Resolve (Fusion)", "presets")
		add(filepath.Join(bm, "Fuses"), "DaVinci Resolve (Fusion)", "scripts")
		add(filepath.Join(bm, "Macros"), "DaVinci Resolve (Fusion)", "presets")
		add(filepath.Join(ad, "Blackmagic Design", "DaVinci Resolve", "Support", "LUT"), "DaVinci Resolve", "luts")
	}
	if m.Known.Documents != "" {
		for _, d := range glob(filepath.Join(m.Known.Documents, "Adobe", "After Effects *", "User Presets")) {
			add(d, "After Effects", "presets")
		}
		for _, d := range glob(filepath.Join(m.Known.Documents, "Adobe", "Premiere Pro", "*", "Profile-*")) {
			add(d, "Premiere Pro", "presets")
		}
	}
	for i := range out {
		if fi, err := os.Stat(out[i].Path); err == nil && fi.IsDir() {
			out[i].Exists = true
		}
		if out[i].Kind == "presets" || out[i].Kind == "luts" {
			out[i].MaxDepth = 4
		}
	}
	return out
}

var yearRe = regexp.MustCompile(`20\d\d|CC|CS\d`)

// Locations returns standard plus custom locations.
func (m *Manager) Locations() []Location {
	out := m.StandardLocations()
	rows, err := m.DB.Query(`SELECT id,path,host,enabled FROM plugin_locations ORDER BY id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var l Location
			var en int
			rows.Scan(&l.ID, &l.Path, &l.Host, &en)
			l.Custom, l.Enabled, l.Kind, l.MaxDepth = true, en == 1, "plugins", 6
			if fi, err := os.Stat(l.Path); err == nil && fi.IsDir() {
				l.Exists = true
			}
			out = append(out, l)
		}
	}
	return out
}

// AddLocation stores a custom scan folder.
func (m *Manager) AddLocation(path, host string) error {
	path = filepath.Clean(strings.TrimSpace(path))
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return fmt.Errorf("folder not found: %s", path)
	}
	if host == "" {
		host = "Custom location"
	}
	_, err := m.DB.Exec(`INSERT INTO plugin_locations(path,host,enabled,created_at) VALUES(?,?,1,?) ON CONFLICT(path) DO UPDATE SET host=excluded.host, enabled=1`, path, host, store.Now())
	return err
}

// RemoveLocation deletes a custom location.
func (m *Manager) RemoveLocation(id int64) error {
	_, err := m.DB.Exec(`DELETE FROM plugin_locations WHERE id=?`, id)
	return err
}

// PluginDirs returns existing standard plug-in folders (for the Safety Guard).
func (m *Manager) PluginDirs() []string {
	var out []string
	for _, l := range m.Locations() {
		if l.Exists {
			out = append(out, l.Path)
		}
	}
	return out
}

var photoshopExt = map[string]bool{"8bf": true, "8bi": true, "8ba": true, "8be": true, "8bx": true, "8bs": true, "8li": true, "8by": true, "8bc": true, "8ly": true}

// classify returns kind and format for a file name in a location.
func classify(name string, loc Location) (kind, format string) {
	lower := strings.ToLower(name)
	ext := strings.TrimPrefix(filepath.Ext(lower), ".")
	switch {
	case ext == "aex":
		return "plugin", "After Effects plug-in (.aex)"
	case ext == "prm":
		return "plugin", "Premiere Pro plug-in (.prm)"
	case photoshopExt[ext]:
		return "plugin", "Photoshop plug-in (." + ext + ")"
	case strings.HasSuffix(lower, ".ofx.bundle") || ext == "ofx":
		return "plugin", "OpenFX plug-in"
	case ext == "vst3":
		return "plugin", "VST3 audio plug-in"
	case ext == "clap":
		return "plugin", "CLAP audio plug-in"
	case ext == "dll" && loc.Kind == "audio":
		return "plugin", "VST2 audio plug-in (.dll)"
	case ext == "jsx" || ext == "jsxbin":
		return "script", "ExtendScript (." + ext + ")"
	case ext == "lua" && loc.Kind == "scripts":
		return "script", "Lua script"
	case ext == "py" && loc.Kind == "scripts":
		return "script", "Python script"
	case ext == "fuse":
		return "script", "Fusion Fuse"
	case ext == "ffx":
		return "preset", "After Effects preset (.ffx)"
	case ext == "prfpset":
		return "preset", "Premiere Pro effect presets (.prfpset)"
	case ext == "mogrt":
		return "preset", "Motion Graphics template (.mogrt)"
	case ext == "setting":
		return "preset", "Fusion macro/template (.setting)"
	case ext == "drfx":
		return "preset", "DaVinci Resolve effects bundle (.drfx)"
	case ext == "cube" || ext == "3dl" || ext == "dat" && loc.Kind == "luts" || ext == "ilut" || ext == "olut":
		return "lut", "Colour LUT (." + ext + ")"
	case ext == "ttf" || ext == "otf" || ext == "ttc":
		return "font", "Font (." + ext + ")"
	case ext == "dll" || ext == "bundle" || ext == "sys" || ext == "exe":
		return "dependency", "Supporting file (." + ext + ")"
	}
	return "", ""
}

type manifestCEP struct {
	BundleName    string `xml:"ExtensionBundleName,attr"`
	BundleID      string `xml:"ExtensionBundleId,attr"`
	BundleVersion string `xml:"ExtensionBundleVersion,attr"`
	Hosts         []struct {
		Name string `xml:"Name,attr"`
	} `xml:"ExecutionEnvironment>HostList>Host"`
}

var cepHosts = map[string]string{"PS": "Photoshop", "ID": "InDesign", "XD": "Adobe XD", "AEFT": "After Effects", "PPRO": "Premiere Pro", "PHXS": "Photoshop", "PHSP": "Photoshop", "ILST": "Illustrator",
	"AUDT": "Audition", "AME": "Media Encoder", "IDSN": "InDesign", "FLPR": "Animate", "DRWV": "Dreamweaver", "KBRG": "Bridge"}

func readExtension(dir string) (name, version, hosts string, ok bool) {
	if b, err := os.ReadFile(filepath.Join(dir, "CSXS", "manifest.xml")); err == nil {
		var mf manifestCEP
		if xml.Unmarshal(b, &mf) == nil {
			name, version = mf.BundleName, mf.BundleVersion
			if name == "" {
				name = mf.BundleID
			}
			var hs []string
			seen := map[string]bool{}
			for _, h := range mf.Hosts {
				n := cepHosts[h.Name]
				if n == "" {
					n = h.Name
				}
				if !seen[n] {
					seen[n] = true
					hs = append(hs, n)
				}
			}
			return name, version, strings.Join(hs, ", "), true
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		var mf struct {
			Name    string          `json:"name"`
			ID      string          `json:"id"`
			Version string          `json:"version"`
			Host    json.RawMessage `json:"host"`
		}
		if json.Unmarshal(b, &mf) == nil && (mf.Name != "" || mf.ID != "") {
			var hs []string
			var one struct {
				App string `json:"app"`
			}
			var many []struct {
				App string `json:"app"`
			}
			if json.Unmarshal(mf.Host, &many) == nil {
				for _, h := range many {
					if n := cepHosts[h.App]; n != "" {
						hs = append(hs, n)
					} else {
						hs = append(hs, h.App)
					}
				}
			} else if json.Unmarshal(mf.Host, &one) == nil && one.App != "" {
				if n := cepHosts[one.App]; n != "" {
					hs = append(hs, n)
				} else {
					hs = append(hs, one.App)
				}
			}
			n := mf.Name
			if n == "" {
				n = mf.ID
			}
			return n, mf.Version, strings.Join(hs, ", "), true
		}
	}
	return "", "", "", false
}

var plistVersion = regexp.MustCompile(`<key>CFBundle(?:ShortVersionString|Version)</key>\s*<string>([^<]+)</string>`)

func bundleBinary(dir, ext string) string {
	var preferred, any string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ext) {
			return nil
		}
		lp := strings.ToLower(p)
		if preferred == "" && (strings.Contains(lp, "x86_64-win") || strings.Contains(lp, "win64")) {
			preferred = p
		}
		if any == "" {
			any = p
		}
		return nil
	})
	if preferred != "" {
		return preferred
	}
	return any
}

func dirSize(dir string) (int64, time.Time) {
	var size int64
	var newest time.Time
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				size += fi.Size()
				if fi.ModTime().After(newest) {
					newest = fi.ModTime()
				}
			}
		}
		return nil
	})
	return size, newest
}

var builtInVendors = []string{"adobe", "blackmagic design"}

func isBuiltIn(vendor, path string, loc Location) bool {
	v := strings.ToLower(vendor)
	for _, b := range builtInVendors {
		if strings.Contains(v, b) {
			return true
		}
	}
	// Resolve's own bundled LUTs live in a "Blackmagic Design" folder inside the LUT root
	if loc.Kind == "luts" {
		if rel, err := filepath.Rel(loc.Path, path); err == nil {
			first := strings.ToLower(strings.SplitN(filepath.ToSlash(rel), "/", 2)[0])
			return first == "blackmagic design" || first == "blackmagic"
		}
	}
	return false
}

// RunScan scans all enabled, existing locations and saves the results.
func (m *Manager) RunScan(ctx context.Context, includeBuiltIn bool, progress func(int, string)) (*Scan, error) {
	locs := m.Locations()
	scan := &Scan{StartedAt: store.Now()}
	var items []Plugin
	count := 0
	for _, loc := range locs {
		if !loc.Enabled || !loc.Exists {
			continue
		}
		scan.Locations = append(scan.Locations, loc.Path)
		root := loc.Path
		baseDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			depth := strings.Count(p, string(filepath.Separator)) - baseDepth
			lower := strings.ToLower(d.Name())
			if d.IsDir() {
				if p == root {
					return nil
				}
				if depth > loc.MaxDepth {
					return filepath.SkipDir
				}
				// bundles are single plug-ins
				if strings.HasSuffix(lower, ".ofx.bundle") || strings.HasSuffix(lower, ".vst3") || strings.HasSuffix(lower, ".clap") {
					kind, format := classify(d.Name(), loc)
					it := Plugin{Name: strings.TrimSuffix(strings.TrimSuffix(d.Name(), ".bundle"), filepath.Ext(strings.TrimSuffix(d.Name(), ".bundle"))),
						Host: loc.Host, Kind: kind, Format: format, Path: p, Location: root, Status: "detected"}
					size, mod := dirSize(p)
					it.Size, it.Modified = size, store.FormatTime(mod)
					if plist, err := os.ReadFile(filepath.Join(p, "Contents", "Info.plist")); err == nil {
						if mm := plistVersion.FindSubmatch(plist); mm != nil {
							it.Version = strings.TrimSpace(string(mm[1]))
						}
					}
					bin := ""
					if strings.HasSuffix(lower, ".ofx.bundle") {
						bin = bundleBinary(p, ".ofx")
					} else {
						bin = bundleBinary(p, filepath.Ext(lower))
					}
					if bin != "" && m.VersionOf != nil {
						vi := m.VersionOf(bin)
						if it.Version == "" {
							it.Version = firstNonEmpty(vi.ProductVersion, vi.FileVersion)
						}
						it.Vendor = vi.CompanyName
					}
					it.BuiltIn = isBuiltIn(it.Vendor, p, loc)
					items = append(items, it)
					count++
					return filepath.SkipDir
				}
				if loc.Kind == "extensions" && depth == 1 {
					if name, ver, hosts, ok := readExtension(p); ok {
						size, mod := dirSize(p)
						host := loc.Host
						if hosts != "" {
							host = hosts
						}
						it := Plugin{Name: name, Host: host, Kind: "extension", Format: strings.TrimPrefix(loc.Host, "Adobe "), Version: ver, Path: p,
							Location: root, Size: size, Modified: store.FormatTime(mod), Status: "detected"}
						if strings.Contains(strings.ToLower(name), "adobe") || strings.HasPrefix(strings.ToLower(d.Name()), "com.adobe.") {
							it.BuiltIn = true
						}
						items = append(items, it)
						count++
						return filepath.SkipDir
					}
				}
				return nil
			}
			kind, format := classify(d.Name(), loc)
			if kind == "" {
				return nil
			}
			if kind == "dependency" && loc.Kind == "extensions" {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				items = append(items, Plugin{Name: d.Name(), Host: loc.Host, Kind: kind, Format: format, Path: p, Location: root, Status: "unreadable"})
				return nil
			}
			it := Plugin{Name: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())), Host: loc.Host, Kind: kind, Format: format, Path: p,
				Location: root, Size: fi.Size(), Modified: store.FormatTime(fi.ModTime()), Status: "detected"}
			if (kind == "plugin" || kind == "dependency") && m.VersionOf != nil {
				vi := m.VersionOf(p)
				it.Version = firstNonEmpty(vi.ProductVersion, vi.FileVersion)
				it.Vendor = vi.CompanyName
				if vi.ProductName != "" && kind == "plugin" && len(vi.ProductName) < 60 && !strings.EqualFold(vi.ProductName, it.Vendor) {
					it.Name = vi.ProductName
				}
			}
			it.BuiltIn = isBuiltIn(it.Vendor, p, loc)
			items = append(items, it)
			count++
			if progress != nil && count%50 == 0 {
				progress(count, p)
			}
			return nil
		})
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if !includeBuiltIn {
		kept := items[:0]
		for _, it := range items {
			if !it.BuiltIn {
				kept = append(kept, it)
			}
		}
		items = kept
	}
	scan.Duplicates = markDuplicates(items)
	hosts := map[string]bool{}
	for _, it := range items {
		hosts[it.Host] = true
	}
	for h := range hosts {
		scan.Hosts = append(scan.Hosts, h)
	}
	sort.Strings(scan.Hosts)
	scan.Total = len(items)
	scan.FinishedAt = store.Now()
	err := m.DB.Tx(func(tx *sql.Tx) error {
		locs, _ := json.Marshal(scan.Locations)
		hs, _ := json.Marshal(scan.Hosts)
		r, err := tx.Exec(`INSERT INTO plugin_scans(started_at,finished_at,locations,total,duplicates,hosts) VALUES(?,?,?,?,?,?)`,
			scan.StartedAt, scan.FinishedAt, string(locs), scan.Total, scan.Duplicates, string(hs))
		if err != nil {
			return err
		}
		scan.ID, _ = r.LastInsertId()
		st, err := tx.Prepare(`INSERT INTO plugins(scan_id,name,host,kind,format,version,vendor,path,location,size,modified_at,status,dup_group,built_in) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, it := range items {
			if _, err := st.Exec(scan.ID, it.Name, it.Host, it.Kind, it.Format, it.Version, it.Vendor, it.Path, it.Location, it.Size, it.Modified, it.Status, it.DupGroup, store.BoolInt(it.BuiltIn)); err != nil {
				return err
			}
		}
		// keep the last 20 scans
		tx.Exec(`DELETE FROM plugin_scans WHERE id NOT IN (SELECT id FROM plugin_scans ORDER BY id DESC LIMIT 20)`)
		return nil
	})
	return scan, err
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" && s != "0.0.0.0" {
			return s
		}
	}
	return ""
}

var verStrip = regexp.MustCompile(`[\s_\-]*(v?\d+(\.\d+)*|x64|64|win64|\(64-bit\))$`)

func dupKey(it Plugin) string {
	n := strings.ToLower(it.Name)
	for i := 0; i < 3; i++ {
		n = verStrip.ReplaceAllString(n, "")
	}
	return it.Kind + "|" + it.Format + "|" + strings.TrimSpace(n)
}

// markDuplicates flags the same plug-in installed in more than one place.
func markDuplicates(items []Plugin) int {
	groups := map[string][]int{}
	for i, it := range items {
		if it.Kind == "dependency" || it.Kind == "font" || it.Kind == "lut" {
			continue
		}
		groups[dupKey(it)] = append(groups[dupKey(it)], i)
	}
	n := 0
	for k, idx := range groups {
		if len(idx) < 2 {
			continue
		}
		dirs := map[string]bool{}
		for _, i := range idx {
			dirs[strings.ToLower(filepath.Dir(items[i].Path))] = true
		}
		if len(dirs) < 2 {
			continue
		}
		for _, i := range idx {
			items[i].Status = "duplicate"
			items[i].DupGroup = fmt.Sprintf("%x", hashStr(k))[:8]
			n++
		}
	}
	return n
}

func hashStr(s string) uint64 {
	var h uint64 = 1469598103934665603
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// Latest returns the most recent scan and its items.
func (m *Manager) Latest() (*Scan, []Plugin, error) {
	var id int64
	err := m.DB.QueryRow(`SELECT id FROM plugin_scans ORDER BY id DESC LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, []Plugin{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return m.ScanByID(id)
}

// ScanByID returns a saved scan.
func (m *Manager) ScanByID(id int64) (*Scan, []Plugin, error) {
	s := &Scan{}
	var locs, hosts string
	err := m.DB.QueryRow(`SELECT id,started_at,COALESCE(finished_at,''),locations,total,duplicates,hosts FROM plugin_scans WHERE id=?`, id).
		Scan(&s.ID, &s.StartedAt, &s.FinishedAt, &locs, &s.Total, &s.Duplicates, &hosts)
	if err != nil {
		return nil, nil, err
	}
	json.Unmarshal([]byte(locs), &s.Locations)
	json.Unmarshal([]byte(hosts), &s.Hosts)
	rows, err := m.DB.Query(`SELECT id,name,host,kind,format,version,vendor,path,location,size,modified_at,status,dup_group,built_in FROM plugins WHERE scan_id=? ORDER BY host, kind, name COLLATE NOCASE`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Plugin{}
	for rows.Next() {
		var p Plugin
		var b int
		rows.Scan(&p.ID, &p.Name, &p.Host, &p.Kind, &p.Format, &p.Version, &p.Vendor, &p.Path, &p.Location, &p.Size, &p.Modified, &p.Status, &p.DupGroup, &b)
		p.BuiltIn = b == 1
		out = append(out, p)
	}
	return s, out, rows.Err()
}

// History lists past scans.
func (m *Manager) History() ([]Scan, error) {
	rows, err := m.DB.Query(`SELECT id,started_at,COALESCE(finished_at,''),total,duplicates,hosts FROM plugin_scans ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Scan{}
	for rows.Next() {
		var s Scan
		var hosts string
		rows.Scan(&s.ID, &s.StartedAt, &s.FinishedAt, &s.Total, &s.Duplicates, &hosts)
		json.Unmarshal([]byte(hosts), &s.Hosts)
		out = append(out, s)
	}
	return out, rows.Err()
}

// ExportCSV writes items to a CSV file (UTF-8 with BOM so Excel opens it correctly).
func ExportCSV(path string, items []Plugin) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	f.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(f)
	w.Write([]string{"Name", "Host application", "Type", "Format", "Version", "Vendor", "Size (bytes)", "Modified", "Status", "Built-in", "Location", "Path"})
	for _, p := range items {
		bi := "No"
		if p.BuiltIn {
			bi = "Yes"
		}
		w.Write([]string{p.Name, p.Host, p.Kind, p.Format, p.Version, p.Vendor, fmt.Sprint(p.Size), p.Modified, p.Status, bi, p.Location, p.Path})
	}
	w.Flush()
	return w.Error()
}

// Discover searches program folders for plug-in binaries outside the known
// locations and returns their folders as suggestions.
func (m *Manager) Discover(ctx context.Context, progress func(string)) ([]Location, error) {
	known := map[string]bool{}
	for _, l := range m.Locations() {
		known[strings.ToLower(filepath.Clean(l.Path))] = true
	}
	isKnown := func(p string) bool {
		lp := strings.ToLower(p)
		for k := range known {
			if lp == k || strings.HasPrefix(lp, k+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	found := map[string]int{}
	roots := []string{m.Sys.ProgramFiles, m.Sys.ProgramFilesX86, m.Sys.ProgramData}
	exts := map[string]bool{".aex": true, ".prm": true, ".8bf": true, ".ofx": true, ".vst3": true, ".clap": true}
	for _, r := range roots {
		if r == "" {
			continue
		}
		base := strings.Count(filepath.Clean(r), string(filepath.Separator))
		filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				name := strings.ToLower(d.Name())
				if name == "windowsapps" || name == "microsoft" || name == "windows defender" || name == "package cache" || d.Type()&fs.ModeSymlink != 0 {
					return filepath.SkipDir
				}
				if strings.Count(p, string(filepath.Separator))-base > 6 {
					return filepath.SkipDir
				}
				if progress != nil {
					progress(p)
				}
				return nil
			}
			if exts[strings.ToLower(filepath.Ext(p))] && !isKnown(p) {
				dir := filepath.Dir(p)
				if strings.HasSuffix(strings.ToLower(dir), "win64") {
					dir = filepath.Dir(filepath.Dir(filepath.Dir(dir)))
				}
				found[dir]++
			}
			return nil
		})
	}
	out := []Location{}
	for d, n := range found {
		out = append(out, Location{Path: d, Host: fmt.Sprintf("%d plug-in file(s) found", n), Exists: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, ctx.Err()
}
