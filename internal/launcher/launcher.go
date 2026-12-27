// Package launcher keeps favourite apps, folders, project files and links
// for one-click access, and suggests items from the Start menu.
package launcher

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Item is a launcher entry.
type Item struct {
	ID           int64  `json:"id"`
	Kind         string `json:"kind"` // app | folder | file | project | url
	Name         string `json:"name"`
	Target       string `json:"target"`
	Args         string `json:"args"`
	OpenWith     string `json:"openWith"`
	Group        string `json:"group"`
	Pinned       bool   `json:"pinned"`
	SortOrder    int    `json:"sortOrder"`
	LaunchCount  int    `json:"launchCount"`
	LastLaunched string `json:"lastLaunched"`
	Exists       bool   `json:"exists"`
}

// Launcher is the module.
type Launcher struct {
	DB *store.DB
}

// List returns items in the order you dragged them into, then new ones by pin and use.
func (l *Launcher) List() ([]Item, error) {
	rows, err := l.DB.Query(`SELECT id,kind,name,target,args,open_with,group_name,pinned,sort_order,launch_count,COALESCE(last_launched_at,'') FROM launcher_items ORDER BY sort_order=0, sort_order, pinned DESC, launch_count DESC, name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var p int
		rows.Scan(&it.ID, &it.Kind, &it.Name, &it.Target, &it.Args, &it.OpenWith, &it.Group, &p, &it.SortOrder, &it.LaunchCount, &it.LastLaunched)
		it.Pinned = p == 1
		it.Exists = it.Kind == "url" || exists(it.Target)
		out = append(out, it)
	}
	return out, rows.Err()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Save creates or updates an item.
func (l *Launcher) Save(it Item) (Item, error) {
	it.Name, it.Target = strings.TrimSpace(it.Name), strings.TrimSpace(it.Target)
	if it.Target == "" {
		return it, errors.New("choose what to open")
	}
	if it.Kind == "" {
		it.Kind = guessKind(it.Target)
	}
	if it.Kind == "url" {
		low := strings.ToLower(it.Target)
		if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
			return it, errors.New("links must start with https:// or http://")
		}
	}
	if it.Name == "" {
		base := filepath.Base(it.Target)
		it.Name = strings.TrimSuffix(base, filepath.Ext(base))
		if it.Kind == "url" {
			it.Name = it.Target
		}
	}
	if it.ID == 0 {
		r, err := l.DB.Exec(`INSERT INTO launcher_items(kind,name,target,args,open_with,group_name,pinned,sort_order,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			it.Kind, it.Name, it.Target, it.Args, it.OpenWith, it.Group, store.BoolInt(it.Pinned), it.SortOrder, store.Now())
		if err != nil {
			return it, err
		}
		it.ID, _ = r.LastInsertId()
		return it, nil
	}
	_, err := l.DB.Exec(`UPDATE launcher_items SET kind=?,name=?,target=?,args=?,open_with=?,group_name=?,pinned=?,sort_order=? WHERE id=?`,
		it.Kind, it.Name, it.Target, it.Args, it.OpenWith, it.Group, store.BoolInt(it.Pinned), it.SortOrder, it.ID)
	return it, err
}

// Reorder stores the order chosen by dragging.
func (l *Launcher) Reorder(ids []int64) error {
	for i, id := range ids {
		if _, err := l.DB.Exec(`UPDATE launcher_items SET sort_order=? WHERE id=?`, i+1, id); err != nil {
			return err
		}
	}
	return nil
}

func guessKind(t string) string {
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return "url"
	}
	if strings.HasSuffix(strings.TrimRight(low, "/"), ".app") {
		return "app"
	}
	if fi, err := os.Stat(t); err == nil && fi.IsDir() {
		return "folder"
	}
	switch strings.ToLower(filepath.Ext(t)) {
	case ".exe", ".lnk", ".appref-ms", ".bat", ".cmd":
		return "app"
	case ".prproj", ".aep", ".drp", ".psd", ".blend", ".veg", ".fcpxml", ".sesx":
		return "project"
	}
	return "file"
}

// Delete removes an item (never the target itself).
func (l *Launcher) Delete(id int64) error {
	_, err := l.DB.Exec(`DELETE FROM launcher_items WHERE id=?`, id)
	return err
}

// Launch opens an item and records usage.
func (l *Launcher) Launch(id int64) error {
	var it Item
	err := l.DB.QueryRow(`SELECT id,kind,target,args,open_with FROM launcher_items WHERE id=?`, id).Scan(&it.ID, &it.Kind, &it.Target, &it.Args, &it.OpenWith)
	if err != nil {
		return errors.New("item not found")
	}
	if it.Kind != "url" && !exists(it.Target) {
		return errors.New("this item no longer exists at " + it.Target)
	}
	if it.OpenWith != "" {
		err = winx.ShellOpen(it.OpenWith, quote(it.Target)+" "+it.Args, "")
	} else {
		dir := ""
		if it.Kind == "app" {
			dir = filepath.Dir(it.Target)
		}
		err = winx.ShellOpen(it.Target, it.Args, dir)
	}
	if err != nil {
		return err
	}
	l.DB.Exec(`UPDATE launcher_items SET launch_count=launch_count+1, last_launched_at=? WHERE id=?`, store.Now(), id)
	return nil
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// Suggestion is a candidate item from the Start menu or known folders.
type Suggestion struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Target string `json:"target"`
	Source string `json:"source"`
}

// Suggestions lists Start-menu shortcuts and personal folders not yet added.
func (l *Launcher) Suggestions(sys winx.SystemDirs, folders []string) []Suggestion {
	have := map[string]bool{}
	items, _ := l.List()
	for _, it := range items {
		have[strings.ToLower(it.Target)] = true
	}
	out := []Suggestion{}
	seen := map[string]bool{}
	for _, root := range []string{sys.StartMenuUser, sys.StartMenuCommon} {
		if root == "" {
			continue
		}
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".lnk") {
				return nil
			}
			name := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			low := strings.ToLower(name)
			if strings.Contains(low, "uninstall") || strings.Contains(low, "readme") || strings.Contains(low, "help") || strings.Contains(low, "website") || seen[low] || have[strings.ToLower(p)] {
				return nil
			}
			seen[low] = true
			out = append(out, Suggestion{Kind: "app", Name: name, Target: p, Source: "Start menu"})
			return nil
		})
	}
	if sys.Mac {
		for _, p := range winx.AppFolders() {
			if !have[strings.ToLower(p)] {
				out = append(out, Suggestion{Kind: "app", Name: strings.TrimSuffix(filepath.Base(p), ".app"), Target: p, Source: "Applications"})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	fs := []Suggestion{}
	for _, f := range folders {
		if f != "" && exists(f) && !have[strings.ToLower(f)] {
			fs = append(fs, Suggestion{Kind: "folder", Name: filepath.Base(f), Target: f, Source: "Your folders"})
		}
	}
	return append(fs, out...)
}
