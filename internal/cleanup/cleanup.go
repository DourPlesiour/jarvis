// Package cleanup finds files that can be cleaned up and applies the user's
// reviewed selection by moving items to the Recycle Bin or Jarvis quarantine.
// Nothing is deleted automatically, and every applied batch is journaled.
package cleanup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"jarvis/internal/catalog"
	"jarvis/internal/fsops"
	"jarvis/internal/inventory"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Categories.
const (
	CatTemp       = "temp"
	CatCache      = "cache"
	CatDuplicates = "duplicates"
	CatEmpty      = "empty"
	CatDownloads  = "downloads"
	CatLarge      = "large"
	CatOld        = "old"
	CatLeftovers  = "leftovers"
	CatRecycle    = "recyclebin"
)

// Finding is one item the user can review.
type Finding struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	IsDir     bool   `json:"isDir"`
	Size      int64  `json:"size"`
	Modified  string `json:"modified"`
	Reason    string `json:"reason"`
	Group     string `json:"group,omitempty"`
	Keep      bool   `json:"keep,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
	Level     int    `json:"level"`
	LevelName string `json:"levelName"`
	App       string `json:"app,omitempty"`
	Action    string `json:"action"` // recycle | quarantine | rmdir | review | empty
	Selected  bool   `json:"selected"`
	Note      string `json:"note,omitempty"`
}

// Request configures a scan.
type Request struct {
	Categories    []string `json:"categories"`
	Roots         []string `json:"roots"`
	DupMode       string   `json:"dupMode"` // content | name | size
	DupMinBytes   int64    `json:"dupMinBytes"`
	LargeMB       int64    `json:"largeMB"`
	OldDays       int      `json:"oldDays"`
	InstallerDays int      `json:"installerDays"`
	TempHours     int      `json:"tempHours"`
	Drives        []string `json:"drives"` // roots checked for known junk, e.g. "D:\\"
}

// Summary per category.
type Summary struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
	Bytes    int64  `json:"bytes"`
	Savings  int64  `json:"savings"`
}

// Result of a scan.
type Result struct {
	Findings      []Finding         `json:"findings"`
	Summaries     []Summary         `json:"summaries"`
	Recycle       *winx.RecycleInfo `json:"recycle,omitempty"`
	Warnings      []string          `json:"warnings"`
	FinishedAt    string            `json:"finishedAt"`
	Request       Request           `json:"request"`
	DrivesScanned []string          `json:"drivesScanned"`
}

// Cleaner is the module.
type Cleaner struct {
	DB        *store.DB
	Guard     *safety.Guard
	Exec      *fsops.Executor
	Inventory *inventory.Inventory
	Sys       winx.SystemDirs
	Known     struct{ Downloads, Desktop string }
}

// KnownCacheDirs returns application cache folders that apps rebuild
// automatically. Only folders that exist are returned.
func KnownCacheDirs(sys winx.SystemDirs) []CacheDir {
	var out []CacheDir
	add := func(app, p string) {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, CacheDir{App: app, Path: p})
		}
	}
	if sys.Mac {
		for _, c := range macCacheDirs(sys.UserProfile) {
			add(c.App, c.Path)
		}
		return out
	}
	la, ra := sys.LocalAppData, sys.AppData
	if la == "" {
		return out
	}
	browsers := []struct{ app, dir string }{
		{"Google Chrome", filepath.Join(la, "Google", "Chrome", "User Data")},
		{"Microsoft Edge", filepath.Join(la, "Microsoft", "Edge", "User Data")},
		{"Brave", filepath.Join(la, "BraveSoftware", "Brave-Browser", "User Data")},
		{"Vivaldi", filepath.Join(la, "Vivaldi", "User Data")},
	}
	for _, b := range browsers {
		profiles, _ := os.ReadDir(b.dir)
		for _, p := range profiles {
			if !p.IsDir() || !(p.Name() == "Default" || strings.HasPrefix(p.Name(), "Profile ")) {
				continue
			}
			for _, c := range []string{"Cache", "Code Cache", "GPUCache"} {
				add(b.app, filepath.Join(b.dir, p.Name(), c))
			}
		}
		add(b.app, filepath.Join(b.dir, "ShaderCache"))
		add(b.app, filepath.Join(b.dir, "GrShaderCache"))
	}
	if ffs, err := os.ReadDir(filepath.Join(la, "Mozilla", "Firefox", "Profiles")); err == nil {
		for _, p := range ffs {
			add("Mozilla Firefox", filepath.Join(la, "Mozilla", "Firefox", "Profiles", p.Name(), "cache2"))
		}
	}
	if ra != "" {
		add("Adobe Premiere Pro / After Effects", filepath.Join(ra, "Adobe", "Common", "Media Cache Files"))
		add("Adobe Premiere Pro / After Effects", filepath.Join(ra, "Adobe", "Common", "Media Cache"))
		add("Adobe Premiere Pro / Audition", filepath.Join(ra, "Adobe", "Common", "Peak Files"))
	}
	add("Adobe Premiere Pro / After Effects", filepath.Join(la, "Adobe", "Common", "Media Cache Files"))
	add("NVIDIA graphics driver", filepath.Join(la, "NVIDIA", "DXCache"))
	add("NVIDIA graphics driver", filepath.Join(la, "NVIDIA", "GLCache"))
	add("AMD graphics driver", filepath.Join(la, "AMD", "DxCache"))
	add("AMD graphics driver", filepath.Join(la, "AMD", "DxcCache"))
	add("DirectX shader cache", filepath.Join(la, "D3DSCache"))
	return out
}

// macCacheDirs are the caches of common apps on a Mac.
func macCacheDirs(home string) []CacheDir {
	caches := filepath.Join(home, "Library", "Caches")
	adobe := filepath.Join(home, "Library", "Application Support", "Adobe", "Common")
	return []CacheDir{
		{"Google Chrome", filepath.Join(caches, "Google", "Chrome")}, {"Microsoft Edge", filepath.Join(caches, "Microsoft Edge")},
		{"Brave", filepath.Join(caches, "BraveSoftware", "Brave-Browser")}, {"Mozilla Firefox", filepath.Join(caches, "Firefox")},
		{"Spotify", filepath.Join(caches, "com.spotify.client")}, {"Homebrew", filepath.Join(caches, "Homebrew")},
		{"Adobe Premiere Pro / After Effects", filepath.Join(adobe, "Media Cache Files")}, {"Adobe Premiere Pro / After Effects", filepath.Join(adobe, "Media Cache")},
		{"Adobe Premiere Pro / Audition", filepath.Join(adobe, "Peak Files")},
	}
}

// CacheDir is a known cache folder.
type CacheDir struct {
	App  string `json:"app"`
	Path string `json:"path"`
}

func id(cat, p string) string {
	h := sha256.Sum256([]byte(cat + "|" + strings.ToLower(p)))
	return hex.EncodeToString(h[:8])
}

func (c *Cleaner) finding(cat, p string, fi os.FileInfo, reason, action string, selected bool) Finding {
	v := c.Guard.Classify(p)
	f := Finding{ID: id(cat, p), Category: cat, Path: p, Name: filepath.Base(p), Reason: reason, Action: action, Selected: selected,
		Level: int(v.Level), LevelName: v.LevelName, App: v.App}
	if fi != nil {
		f.IsDir = fi.IsDir()
		f.Size = fi.Size()
		f.Modified = store.FormatTime(fi.ModTime())
	}
	if v.Level == safety.Critical {
		f.Action, f.Selected, f.Note = "review", false, "Protected: "+v.Reason
	}
	if v.Level == safety.Unknown || v.Level == safety.Program {
		f.Selected = false
	}
	return f
}

// Scan runs the requested scanners.
func (c *Cleaner) Scan(ctx context.Context, req Request, progress func(string)) (*Result, error) {
	if req.DupMinBytes <= 0 {
		req.DupMinBytes = 1024
	}
	if req.LargeMB <= 0 {
		req.LargeMB = 1024
	}
	if req.OldDays <= 0 {
		req.OldDays = 365
	}
	if req.InstallerDays <= 0 {
		req.InstallerDays = 30
	}
	if req.TempHours <= 0 {
		req.TempHours = 24
	}
	if req.DupMode == "" {
		req.DupMode = "content"
	}
	res := &Result{Findings: []Finding{}, Warnings: []string{}, DrivesScanned: []string{}, Request: req}
	want := map[string]bool{}
	for _, cat := range req.Categories {
		want[cat] = true
	}
	var roots []string
	for _, r := range req.Roots {
		if fi, err := os.Stat(r); err == nil && fi.IsDir() {
			if ok, why := c.Guard.CanScanInto(r); ok {
				roots = append(roots, r)
			} else {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Skipped %s: %s", r, why))
			}
		}
	}
	step := func(name string, fn func() error) {
		if ctx.Err() != nil {
			return
		}
		if progress != nil {
			progress(name)
		}
		if err := fn(); err != nil && ctx.Err() == nil {
			res.Warnings = append(res.Warnings, name+": "+err.Error())
		}
	}
	if want[CatTemp] {
		step("Temporary files", func() error { return c.scanTemp(ctx, req, res) })
	}
	if want[CatCache] {
		step("Application caches", func() error { return c.scanCaches(ctx, res) })
	}
	if want[CatDriveJunk] && len(req.Drives) > 0 {
		step("Junk on drives", func() error { return c.scanDrives(ctx, req, res, progress) })
	}
	if want[CatDownloads] {
		step("Downloads", func() error { return c.scanDownloads(ctx, req, res) })
	}
	var files []fileRec
	if want[CatLarge] || want[CatOld] || want[CatDuplicates] || want[CatEmpty] {
		step("Reading your folders", func() error {
			var err error
			files, err = c.walkRoots(ctx, roots, want[CatEmpty], res)
			return err
		})
	}
	if want[CatLarge] {
		limit := req.LargeMB * 1024 * 1024
		for _, f := range files {
			if f.fi.Size() >= limit {
				res.Findings = append(res.Findings, c.finding(CatLarge, f.path, f.fi,
					fmt.Sprintf("Larger than %d MB — review whether you still need it", req.LargeMB), "recycle", false))
			}
		}
	}
	if want[CatOld] {
		cut := time.Now().AddDate(0, 0, -req.OldDays)
		for _, f := range files {
			if f.fi.ModTime().Before(cut) && (under(f.path, c.Known.Downloads) || under(f.path, c.Known.Desktop)) {
				res.Findings = append(res.Findings, c.finding(CatOld, f.path, f.fi,
					fmt.Sprintf("Not changed for %d+ days (in Downloads/Desktop)", req.OldDays), "recycle", false))
			}
		}
	}
	if want[CatDuplicates] {
		step("Finding duplicates", func() error { return c.findDuplicates(ctx, files, req, res, progress) })
	}
	if want[CatLeftovers] && c.Inventory != nil {
		step("Software leftovers", func() error {
			lo, err := c.Inventory.FindLeftovers(ctx, c.Sys, nil)
			for _, l := range lo {
				fi, _ := os.Stat(l.Path)
				f := c.finding(CatLeftovers, l.Path, fi, l.Reason, "review", false)
				f.Size, f.IsDir = l.Size, true
				f.Note = "Confidence: " + l.Confidence + " (inferred)"
				if l.Truncated {
					f.Note += "; size is a partial count"
				}
				res.Findings = append(res.Findings, f)
			}
			return err
		})
	}
	if want[CatRecycle] {
		if info, err := winx.RecycleBinInfo(); err == nil {
			res.Recycle = &info
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	res.Summaries = summarise(res)
	res.FinishedAt = store.Now()
	return res, nil
}

func under(p, root string) bool {
	if root == "" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(p), strings.ToLower(filepath.Clean(root))+string(filepath.Separator))
}

func summarise(res *Result) []Summary {
	m := map[string]*Summary{}
	order := []string{CatTemp, CatCache, CatDriveJunk, CatDownloads, CatDuplicates, CatLarge, CatOld, CatEmpty, CatLeftovers}
	for _, o := range order {
		m[o] = &Summary{Category: o}
	}
	for _, f := range res.Findings {
		s := m[f.Category]
		if s == nil {
			continue
		}
		s.Count++
		s.Bytes += f.Size
		if !f.Keep {
			s.Savings += f.Size
		}
	}
	out := []Summary{}
	for _, o := range order {
		out = append(out, *m[o])
	}
	if res.Recycle != nil {
		out = append(out, Summary{Category: CatRecycle, Count: int(res.Recycle.Items), Bytes: res.Recycle.Bytes, Savings: res.Recycle.Bytes})
	}
	return out
}

// newestInside returns the total size and the newest file modification time
// inside a folder (folder timestamps are ignored; they change when listed).
func newestInside(ctx context.Context, p string) (int64, time.Time) {
	var size int64
	var newest time.Time
	n := 0
	filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil || n > 200000 {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			size += info.Size()
			n++
		}
		return nil
	})
	return size, newest
}

func (c *Cleaner) scanTemp(ctx context.Context, req Request, res *Result) error {
	dirs := []string{c.Sys.Temp}
	if c.Sys.LocalAppData != "" {
		dirs = append(dirs, filepath.Join(c.Sys.LocalAppData, "Temp"), filepath.Join(c.Sys.LocalAppData, "CrashDumps"))
	}
	cut := time.Now().Add(-time.Duration(req.TempHours) * time.Hour)
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || seen[strings.ToLower(filepath.Clean(d))] {
			continue
		}
		seen[strings.ToLower(filepath.Clean(d))] = true
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			full := filepath.Join(d, e.Name())
			fi, err := os.Lstat(full)
			if err != nil || fi.Mode()&os.ModeSymlink != 0 {
				continue
			}
			size, newest := fi.Size(), fi.ModTime()
			if fi.IsDir() {
				size, newest = newestInside(ctx, full)
				if newest.IsZero() {
					newest = fi.ModTime()
				}
			}
			if newest.After(cut) {
				continue // possibly in use
			}
			f := c.finding(CatTemp, full, fi, fmt.Sprintf("Temporary item not used for %d+ hours", req.TempHours), "recycle", true)
			f.Size = size
			f.Modified = store.FormatTime(newest)
			res.Findings = append(res.Findings, f)
		}
	}
	return nil
}

func (c *Cleaner) scanCaches(ctx context.Context, res *Result) error {
	for _, cd := range KnownCacheDirs(c.Sys) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fi, err := os.Stat(cd.Path)
		if err != nil {
			continue
		}
		size, newest := newestInside(ctx, cd.Path)
		if size == 0 {
			continue
		}
		f := c.finding(CatCache, cd.Path, fi, "Cache for "+cd.App+" — rebuilt automatically", "recycle", true)
		f.Size, f.IsDir, f.App = size, true, cd.App
		f.Modified = store.FormatTime(newest)
		f.Note = "Close " + cd.App + " before cleaning"
		res.Findings = append(res.Findings, f)
	}
	return nil
}

var partialExt = map[string]bool{"crdownload": true, "part": true, "partial": true, "download": true, "opdownload": true}

func (c *Cleaner) scanDownloads(ctx context.Context, req Request, res *Result) error {
	d := c.Known.Downloads
	if d == "" {
		return nil
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, e := range ents {
		if e.IsDir() {
			names[strings.ToLower(e.Name())] = true
		}
	}
	cutInst := time.Now().AddDate(0, 0, -req.InstallerDays)
	cutPartial := time.Now().AddDate(0, 0, -7)
	for _, e := range ents {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e.IsDir() {
			continue
		}
		full := filepath.Join(d, e.Name())
		fi, err := e.Info()
		if err != nil {
			continue
		}
		ext := catalog.Ext(e.Name())
		switch {
		case partialExt[ext] && fi.ModTime().Before(cutPartial):
			res.Findings = append(res.Findings, c.finding(CatDownloads, full, fi, "Incomplete download abandoned over a week ago", "recycle", true))
		case catalog.IsInstaller(e.Name()) && fi.ModTime().Before(cutInst):
			res.Findings = append(res.Findings, c.finding(CatDownloads, full, fi,
				fmt.Sprintf("Installer downloaded %d+ days ago — usually no longer needed once installed", req.InstallerDays), "recycle", true))
		case catalog.IsArchive(e.Name()) && fi.ModTime().Before(cutInst):
			stem := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			if names[stem] {
				res.Findings = append(res.Findings, c.finding(CatDownloads, full, fi, "Archive already extracted to the folder \""+stem+"\"", "recycle", true))
			}
		}
	}
	return nil
}

type fileRec struct {
	path string
	fi   os.FileInfo
}

func (c *Cleaner) walkRoots(ctx context.Context, roots []string, wantEmpty bool, res *Result) ([]fileRec, error) {
	var files []fileRec
	seen := map[string]bool{}
	for _, root := range roots {
		if seen[strings.ToLower(root)] {
			continue
		}
		seen[strings.ToLower(root)] = true
		var walk func(dir string, isRoot bool) (empty bool)
		walk = func(dir string, isRoot bool) bool {
			if ctx.Err() != nil {
				return false
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				return false
			}
			empty := true
			for _, e := range ents {
				full := filepath.Join(dir, e.Name())
				fi, err := os.Lstat(full)
				if err != nil {
					empty = false
					continue
				}
				if fi.Mode()&os.ModeSymlink != 0 {
					empty = false
					continue
				}
				if fi.IsDir() {
					if ok, _ := c.Guard.CanScanInto(full); !ok {
						empty = false
						continue
					}
					if !walk(full, false) {
						empty = false
					}
					continue
				}
				empty = false
				if fi.Mode().IsRegular() && !catalog.IsProtectedName(e.Name()) {
					files = append(files, fileRec{full, fi})
				}
			}
			if empty && !isRoot && wantEmpty {
				fi, _ := os.Lstat(dir)
				f := c.finding(CatEmpty, dir, fi, "Empty folder", "rmdir", true)
				f.Size = 0
				res.Findings = append(res.Findings, f)
			}
			return empty
		}
		walk(root, true)
	}
	return files, ctx.Err()
}

// HashFile returns the SHA-256 of a file.
func HashFile(ctx context.Context, p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func partialHash(p string, size int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	const chunk = 64 * 1024
	buf := make([]byte, chunk)
	n, _ := io.ReadFull(f, buf)
	h.Write(buf[:n])
	if size > 2*chunk {
		if _, err := f.Seek(-chunk, io.SeekEnd); err == nil {
			n, _ = io.ReadFull(f, buf)
			h.Write(buf[:n])
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func keepScore(f fileRec, downloads string) (int, int64, int) {
	inDownloads := 0
	if under(f.path, downloads) {
		inDownloads = 1
	}
	copyName := 0
	low := strings.ToLower(f.fi.Name())
	if strings.Contains(low, " (1)") || strings.Contains(low, " - copy") || strings.Contains(low, "copy of") || strings.Contains(low, "(copy)") {
		copyName = 1
	}
	return inDownloads + copyName, f.fi.ModTime().UnixNano(), len(f.path)
}

func (c *Cleaner) findDuplicates(ctx context.Context, files []fileRec, req Request, res *Result, progress func(string)) error {
	bySize := map[int64][]fileRec{}
	for _, f := range files {
		if f.fi.Size() >= req.DupMinBytes {
			bySize[f.fi.Size()] = append(bySize[f.fi.Size()], f)
		}
	}
	var groups [][]fileRec
	verified := req.DupMode == "content"
	for size, list := range bySize {
		if len(list) < 2 {
			continue
		}
		switch req.DupMode {
		case "size":
			groups = append(groups, list)
		case "name":
			byName := map[string][]fileRec{}
			for _, f := range list {
				byName[strings.ToLower(f.fi.Name())] = append(byName[strings.ToLower(f.fi.Name())], f)
			}
			for _, g := range byName {
				if len(g) > 1 {
					groups = append(groups, g)
				}
			}
		default:
			byPartial := map[string][]fileRec{}
			for _, f := range list {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				ph, err := partialHash(f.path, size)
				if err == nil {
					byPartial[ph] = append(byPartial[ph], f)
				}
			}
			for _, cand := range byPartial {
				if len(cand) < 2 {
					continue
				}
				byFull := map[string][]fileRec{}
				for _, f := range cand {
					if progress != nil {
						progress("Hashing " + f.fi.Name())
					}
					fh, err := HashFile(ctx, f.path)
					if err != nil {
						if ctx.Err() != nil {
							return ctx.Err()
						}
						continue
					}
					byFull[fh] = append(byFull[fh], f)
				}
				for _, g := range byFull {
					if len(g) > 1 {
						groups = append(groups, g)
					}
				}
			}
		}
	}
	for _, g := range groups {
		sort.Slice(g, func(i, j int) bool {
			a1, a2, a3 := keepScore(g[i], c.Known.Downloads)
			b1, b2, b3 := keepScore(g[j], c.Known.Downloads)
			if a1 != b1 {
				return a1 < b1
			}
			if a2 != b2 {
				return a2 < b2
			}
			return a3 < b3
		})
		gid := id("dup", g[0].path)[:10]
		for i, f := range g {
			reason := map[string]string{"content": "Identical content (SHA-256 match)", "name": "Same name and size (not content-checked)", "size": "Same size (not content-checked)"}[req.DupMode]
			fd := c.finding(CatDuplicates, f.path, f.fi, reason, "recycle", verified && i > 0)
			fd.Group, fd.Verified = gid, verified
			if i == 0 {
				fd.Keep, fd.Action, fd.Selected = true, "review", false
				fd.Note = "Suggested copy to keep"
			}
			res.Findings = append(res.Findings, fd)
		}
	}
	return nil
}

// ApplyItem is one selected finding with its chosen action.
type ApplyItem struct {
	Path   string `json:"path"`
	Action string `json:"action"` // recycle | quarantine | rmdir
	Size   int64  `json:"size"`
}

// ApplyRequest is the user's reviewed selection.
type ApplyRequest struct {
	Items     []ApplyItem `json:"items"`
	AckLevel2 bool        `json:"ackLevel2"`
	AckLevel4 bool        `json:"ackLevel4"`
}

// Apply runs the selection through the journaled executor.
func (c *Cleaner) Apply(ctx context.Context, req ApplyRequest, quarantineDir string, progress func(int, int, string)) (*fsops.Result, error) {
	var acts []fsops.Action
	for _, it := range req.Items {
		kind := ""
		switch it.Action {
		case "recycle":
			kind = fsops.KindRecycle
		case "quarantine":
			kind = fsops.KindQuarantine
		case "rmdir":
			kind = fsops.KindRemoveDir
		default:
			continue
		}
		acts = append(acts, fsops.Action{Kind: kind, Src: it.Path, Size: it.Size})
	}
	if len(acts) == 0 {
		return nil, errors.New("select at least one item to clean")
	}
	var total int64
	for _, a := range acts {
		total += a.Size
	}
	return c.Exec.Run(ctx, acts, fsops.RunOptions{OpKind: "cleanup", Title: fmt.Sprintf("Cleaned up %d item(s)", len(acts)),
		Mode:          safety.Mode{Feature: "cleanup", AckLevel2: req.AckLevel2, AckLevel4: req.AckLevel4},
		QuarantineDir: quarantineDir, Details: map[string]any{"selectedBytes": total}, Progress: progress})
}

// QuarantineEntry is one quarantined batch.
type QuarantineEntry struct {
	Folder      string `json:"folder"`
	OperationID int64  `json:"operationId"`
	Size        int64  `json:"size"`
	Files       int    `json:"files"`
	Created     string `json:"created"`
}

// ListQuarantine returns quarantined batches.
func ListQuarantine(dir string) []QuarantineEntry {
	ents, _ := os.ReadDir(dir)
	out := []QuarantineEntry{}
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "op-") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		var id int64
		fmt.Sscanf(strings.TrimPrefix(e.Name(), "op-"), "%d", &id)
		size, newest := newestInside(context.Background(), full)
		fi, _ := e.Info()
		q := QuarantineEntry{Folder: full, OperationID: id, Size: size, Created: store.FormatTime(fi.ModTime())}
		if !newest.IsZero() {
			q.Created = store.FormatTime(fi.ModTime())
		}
		filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				q.Files++
			}
			return nil
		})
		out = append(out, q)
	}
	return out
}

// PurgeQuarantine permanently deletes quarantined batches older than days
// (or a specific batch). Only folders inside the quarantine directory are touched.
func PurgeQuarantine(dir string, olderThanDays int, onlyFolder string) (int, error) {
	n := 0
	base := filepath.Clean(dir)
	for _, q := range ListQuarantine(dir) {
		if onlyFolder != "" && !strings.EqualFold(filepath.Clean(onlyFolder), filepath.Clean(q.Folder)) {
			continue
		}
		if onlyFolder == "" && time.Since(store.ParseTime(q.Created)) < time.Duration(olderThanDays)*24*time.Hour {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(filepath.Clean(q.Folder)), strings.ToLower(base)+string(filepath.Separator)) {
			continue
		}
		if err := os.RemoveAll(q.Folder); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
