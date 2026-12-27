package cleanup

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"jarvis/internal/catalog"
	"jarvis/internal/safety"
	"jarvis/internal/winx"
)

// CatDriveJunk is known junk on any drive: only items matching a fixed rule
// are reported, never files judged by size or age alone.
const CatDriveJunk = "drivejunk"

// neverOpen are folder names the drive scan never enters, wherever they are.
var neverOpen = map[string]bool{
	"windows": true, "windows.old": true, "program files": true, "program files (x86)": true, "programdata": true,
	"appdata": true, "$recycle.bin": true, "system volume information": true, "recovery": true, "$winreagent": true,
	"config.msi": true, "msocache": true, "perflogs": true, "windowsapps": true, "wpsystem": true, "deliveryoptimization": true,
	"steam": true, "steamapps": true, "steamlibrary": true, "epic games": true, "xboxgames": true, "gog games": true, "riot games": true,
	"ea games": true, "origin games": true, "ubisoft game launcher": true, "battle.net": true,
	".git": true, ".svn": true, ".hg": true, "node_modules": true, ".venv": true, "site-packages": true,
}

// mediaCacheDirs are Adobe cache folders and the file types Adobe puts there.
var mediaCacheDirs = map[string]bool{"media cache files": true, "media cache": true, "peak files": true}
var mediaCacheExt = map[string]bool{"cfa": true, "pek": true, "ims": true, "mcdb": true, "prmdc": true, "prmdc2": true, "mpgindex": true, "pkf": true, "mxi": true, "mcdb-shm": true, "mcdb-wal": true}

// onlyMediaCache verifies that a folder holds nothing but Adobe cache files.
func onlyMediaCache(ctx context.Context, dir string) bool {
	files, ok := 0, true
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil || d.Type()&fs.ModeSymlink != 0 {
			ok = false
			return filepath.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		if !mediaCacheExt[catalog.Ext(d.Name())] {
			ok = false
			return filepath.SkipAll
		}
		files++
		return nil
	})
	return ok && files > 0
}

func (c *Cleaner) junk(res *Result, group, p string, fi os.FileInfo, reason string, selected bool) *Finding {
	f := c.finding(CatDriveJunk, p, fi, reason, "recycle", selected)
	if f.Level == int(safety.Critical) || f.Level == int(safety.Program) {
		return nil // never offered from here
	}
	// These drives aren't Jarvis-managed folders (Level 4). Matching a junk
	// rule is what makes ticking it reasonable; applying still needs the ack.
	f.Selected, f.Group = selected, group
	res.Findings = append(res.Findings, f)
	return &res.Findings[len(res.Findings)-1]
}

// scanDrives looks for known junk on the chosen drives.
func (c *Cleaner) scanDrives(ctx context.Context, req Request, res *Result, progress func(string)) error {
	want := map[string]bool{}
	for _, r := range req.Drives {
		want[strings.ToUpper(r)] = true
	}
	for _, d := range winx.Drives() {
		if !d.Ready || !want[strings.ToUpper(d.Root)] || (d.Type != "fixed" && d.Type != "removable") {
			continue
		}
		group := strings.TrimSuffix(d.Root, `\`)
		roots := []string{d.Root}
		if d.System {
			roots = c.systemDriveRoots()
		}
		if progress != nil {
			progress("Checking " + group + " for known junk")
		}
		for _, r := range roots {
			c.scanJunkRoot(ctx, r, group, res)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res.DrivesScanned = append(res.DrivesScanned, group)
	}
	return nil
}

// systemDriveRoots limits the Windows drive to the user's own folders.
func (c *Cleaner) systemDriveRoots() []string {
	ents, err := os.ReadDir(c.Sys.UserProfile)
	if c.Sys.UserProfile == "" || err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && e.Type()&fs.ModeSymlink == 0 && !strings.HasPrefix(e.Name(), ".") && !neverOpen[strings.ToLower(e.Name())] && !(c.Sys.Mac && e.Name() == "Library") {
			out = append(out, filepath.Join(c.Sys.UserProfile, e.Name()))
		}
	}
	return out
}

func (c *Cleaner) scanJunkRoot(ctx context.Context, root, group string, res *Result) {
	now := time.Now()
	older := func(fi os.FileInfo, days int) bool { return fi.ModTime().Before(now.AddDate(0, 0, -days)) }
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if ctx.Err() != nil || depth > 40 {
			return
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := make(map[string]bool, len(ents))
		for _, e := range ents {
			low := strings.ToLower(e.Name())
			names[low] = true
			if !e.IsDir() && (low == "unins000.exe" || low == "uninstall.exe" || low == "uninst.exe") {
				return // an installed app lives here
			}
		}
		for _, e := range ents {
			if ctx.Err() != nil {
				return
			}
			low, full := strings.ToLower(e.Name()), filepath.Join(dir, e.Name())
			if e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				continue // links and junctions
			}
			if e.IsDir() {
				if neverOpen[low] || (c.Sys.Mac && safety.IsMacPackage(low)) || c.Guard.IsExcluded(full) {
					continue
				}
				if ok, _ := c.Guard.CanScanInto(full); !ok {
					continue
				}
				fi, err := e.Info()
				if err != nil {
					continue
				}
				folder := func(reason, app string, selected bool) {
					size, newest := newestInside(ctx, full)
					if size == 0 {
						return
					}
					if f := c.junk(res, group, full, fi, reason, selected); f != nil {
						f.Size, f.App, f.Modified = size, app, newest.UTC().Format(time.RFC3339)
						if app != "" {
							f.Note = "Close " + app + " before cleaning"
						}
					}
				}
				switch {
				case mediaCacheDirs[low] && onlyMediaCache(ctx, full):
					folder("Adobe media cache — contains only cache files, rebuilt automatically", "Premiere Pro / After Effects", true)
				case low == "adobe premiere pro video previews" || low == "adobe premiere pro audio previews" || strings.HasSuffix(low, ".prv"):
					folder("Premiere preview renders — can be rendered again", "Premiere Pro", false)
				case low == "cacheclip":
					folder("DaVinci Resolve render cache — can be rendered again", "DaVinci Resolve", false)
				case depth == 0 && strings.HasPrefix(low, "found.") && len(low) == 9:
					folder("Fragments recovered by Check Disk — review before removing", "", false)
				default:
					walk(full, depth+1)
				}
				continue
			}
			fi, err := e.Info()
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			ext := catalog.Ext(low)
			switch {
			case low == "thumbs.db" || low == "ehthumbs.db":
				c.junk(res, group, full, fi, "Windows thumbnail cache — recreated when needed", true)
			case low == ".ds_store" && len(names) > 1 && !c.Sys.Mac:
				c.junk(res, group, full, fi, "macOS folder settings — not used by Windows", true)
			case !c.Sys.Mac && strings.HasPrefix(low, "._") && len(low) > 2 && names[low[2:]] && fi.Size() < 1<<20:
				c.junk(res, group, full, fi, "macOS companion file — the real file is next to it", true)
			case strings.HasPrefix(low, "~$") && fi.Size() <= 1024 && older(fi, 1):
				c.junk(res, group, full, fi, "Office lock file left behind", true)
			case partialExt[ext] && older(fi, 7):
				c.junk(res, group, full, fi, "Download never finished (over a week old)", true)
			case ext == "tmp" && older(fi, 30):
				c.junk(res, group, full, fi, "Temporary file untouched for 30+ days", true)
			case (ext == "dmp" || ext == "mdmp") && older(fi, 1):
				c.junk(res, group, full, fi, "Crash dump", true)
			}
		}
	}
	walk(root, 0)
}
