// Package storage analyses drive usage: capacity, folder sizes, largest
// files, file-type breakdown and usage history. It only reads.
package storage

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"jarvis/internal/catalog"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Analyzer is the module.
type Analyzer struct {
	DB    *store.DB
	Guard *safety.Guard
}

// Point is a usage history sample.
type Point struct {
	TakenAt string `json:"takenAt"`
	Total   uint64 `json:"total"`
	Free    uint64 `json:"free"`
}

// DriveInfo is a drive with its recent history.
type DriveInfo struct {
	winx.Drive
	Used     uint64   `json:"used"`
	Percent  float64  `json:"percent"`
	History  []Point  `json:"history"`
	Forecast Forecast `json:"forecast"`
}

// Drives returns drives with history and records a snapshot if due.
func (a *Analyzer) Drives(snapshotEveryHours int) []DriveInfo {
	drives := winx.Drives()
	out := []DriveInfo{}
	for _, d := range drives {
		di := DriveInfo{Drive: d, History: []Point{}}
		if d.Ready && d.Total > 0 {
			di.Used = d.Total - d.Free
			di.Percent = float64(di.Used) * 100 / float64(d.Total)
			a.maybeSnapshot(d, snapshotEveryHours)
			di.History = a.history(d.Root, 90)
			di.Forecast = Predict(di.History, time.Now())
		}
		out = append(out, di)
	}
	return out
}

func (a *Analyzer) maybeSnapshot(d winx.Drive, hours int) {
	if hours <= 0 {
		hours = 24
	}
	var last string
	a.DB.QueryRow(`SELECT COALESCE(MAX(taken_at),'') FROM storage_history WHERE drive=?`, d.Root).Scan(&last)
	if last != "" && time.Since(store.ParseTime(last)) < time.Duration(hours)*time.Hour {
		return
	}
	a.DB.Exec(`INSERT INTO storage_history(taken_at,drive,label,total,free) VALUES(?,?,?,?,?)`, store.Now(), d.Root, d.Label, d.Total, d.Free)
}

func (a *Analyzer) history(root string, days int) []Point {
	cut := store.FormatTime(time.Now().AddDate(0, 0, -days))
	rows, err := a.DB.Query(`SELECT taken_at,total,free FROM storage_history WHERE drive=? AND taken_at>=? ORDER BY taken_at`, root, cut)
	if err != nil {
		return []Point{}
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		rows.Scan(&p.TakenAt, &p.Total, &p.Free)
		out = append(out, p)
	}
	return out
}

// Entry is a child folder or file with its total size.
type Entry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Files     int64  `json:"files"`
	IsDir     bool   `json:"isDir"`
	Protected bool   `json:"protected"`
	Level     int    `json:"level"`
}

// FileEntry is a large file.
type FileEntry struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Category string `json:"category"`
}

// TypeStat aggregates by category or extension.
type TypeStat struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Count int64  `json:"count"`
}

// Analysis is the result of scanning a folder.
type Analysis struct {
	Root        string      `json:"root"`
	TotalSize   int64       `json:"totalSize"`
	Files       int64       `json:"files"`
	Folders     int64       `json:"folders"`
	Children    []Entry     `json:"children"`
	Largest     []FileEntry `json:"largest"`
	ByCategory  []TypeStat  `json:"byCategory"`
	ByExtension []TypeStat  `json:"byExtension"`
	Denied      int64       `json:"denied"`
	Skipped     []string    `json:"skipped"`
	DurationMs  int64       `json:"durationMs"`
	FinishedAt  string      `json:"finishedAt"`
}

// Analyze walks a folder (read-only). Links and junctions are not followed.
func (a *Analyzer) Analyze(ctx context.Context, root string, topN int, progress func(files int64, cur string)) (*Analysis, error) {
	start := time.Now()
	root = filepath.Clean(root)
	if _, err := os.Stat(root); err != nil {
		return nil, err
	}
	if topN <= 0 {
		topN = 100
	}
	res := &Analysis{Root: root, Skipped: []string{}}
	children := map[string]*Entry{}
	cats := map[string]*TypeStat{}
	exts := map[string]*TypeStat{}
	var largest []FileEntry
	minLarge := int64(0)
	var count int64
	lastReport := time.Now()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			atomic.AddInt64(&res.Denied, 1)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if p == root {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || d.Type()&fs.ModeIrregular != 0 && d.IsDir() {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		first := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		ch := children[first]
		if ch == nil {
			ch = &Entry{Name: first, Path: filepath.Join(root, first), IsDir: d.IsDir() || strings.Contains(rel, string(filepath.Separator))}
			if a.Guard != nil {
				v := a.Guard.Classify(ch.Path)
				ch.Level, ch.Protected = int(v.Level), v.Level <= safety.Program
			}
			children[first] = ch
		}
		if d.IsDir() {
			res.Folders++
			if a.Guard != nil && a.Guard.IsExcluded(p) {
				res.Skipped = append(res.Skipped, p)
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		sz := info.Size()
		res.Files++
		res.TotalSize += sz
		ch.Size += sz
		ch.Files++
		cat := catalog.Category(d.Name())
		if cats[cat] == nil {
			cats[cat] = &TypeStat{Name: cat}
		}
		cats[cat].Size += sz
		cats[cat].Count++
		ext := catalog.Ext(d.Name())
		if ext == "" {
			ext = "(none)"
		}
		if exts[ext] == nil {
			exts[ext] = &TypeStat{Name: ext}
		}
		exts[ext].Size += sz
		exts[ext].Count++
		if len(largest) < topN || sz > minLarge {
			largest = append(largest, FileEntry{Path: p, Name: d.Name(), Size: sz, Modified: store.FormatTime(info.ModTime()), Category: cat})
			if len(largest) > topN*2 {
				sort.Slice(largest, func(i, j int) bool { return largest[i].Size > largest[j].Size })
				largest = largest[:topN]
				minLarge = largest[len(largest)-1].Size
			}
		}
		count++
		if progress != nil && time.Since(lastReport) > 300*time.Millisecond {
			progress(count, filepath.Dir(p))
			lastReport = time.Now()
		}
		return nil
	})
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	sort.Slice(largest, func(i, j int) bool { return largest[i].Size > largest[j].Size })
	if len(largest) > topN {
		largest = largest[:topN]
	}
	res.Largest = largest
	for _, c := range children {
		res.Children = append(res.Children, *c)
	}
	sort.Slice(res.Children, func(i, j int) bool { return res.Children[i].Size > res.Children[j].Size })
	for _, c := range cats {
		res.ByCategory = append(res.ByCategory, *c)
	}
	sort.Slice(res.ByCategory, func(i, j int) bool { return res.ByCategory[i].Size > res.ByCategory[j].Size })
	for _, e := range exts {
		res.ByExtension = append(res.ByExtension, *e)
	}
	sort.Slice(res.ByExtension, func(i, j int) bool { return res.ByExtension[i].Size > res.ByExtension[j].Size })
	if len(res.ByExtension) > 25 {
		res.ByExtension = res.ByExtension[:25]
	}
	res.DurationMs = time.Since(start).Milliseconds()
	res.FinishedAt = store.Now()
	return res, nil
}
