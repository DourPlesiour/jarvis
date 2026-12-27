// Package renamer computes and applies batch renames. The preview shows the
// exact final name of every file; conflicts, invalid Windows names and
// protected files block execution; swaps and chains are performed safely in
// two phases; and every batch is journaled for undo.
package renamer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"jarvis/internal/fsops"
	"jarvis/internal/safety"
	"jarvis/internal/winx"
)

// Numbering options.
type Numbering struct {
	Enabled   bool   `json:"enabled"`
	Position  string `json:"position"` // prefix | suffix | replace
	Start     int    `json:"start"`
	Step      int    `json:"step"`
	Pad       int    `json:"pad"`
	Separator string `json:"separator"`
}

// DateStamp options.
type DateStamp struct {
	Enabled   bool   `json:"enabled"`
	Source    string `json:"source"` // modified | created | today
	Format    string `json:"format"` // e.g. yyyy-MM-dd
	Position  string `json:"position"`
	Separator string `json:"separator"`
}

// Options is the full rename pipeline, applied in the order listed.
type Options struct {
	Find            string    `json:"find"`
	Replace         string    `json:"replace"`
	UseRegex        bool      `json:"useRegex"`
	CaseSensitive   bool      `json:"caseSensitive"`
	FirstOnly       bool      `json:"firstOnly"`
	RemoveChars     string    `json:"removeChars"`
	RemoveDigits    bool      `json:"removeDigits"`
	RemoveSymbols   bool      `json:"removeSymbols"`
	RemoveNonASCII  bool      `json:"removeNonAscii"`
	RemoveBracketed bool      `json:"removeBracketed"`
	SpacesTo        string    `json:"spacesTo"` // "", "_", "-", "."
	CollapseSpaces  bool      `json:"collapseSpaces"`
	Case            string    `json:"case"` // none | lower | upper | title | sentence
	Prefix          string    `json:"prefix"`
	Suffix          string    `json:"suffix"`
	Date            DateStamp `json:"date"`
	Numbering       Numbering `json:"numbering"`
	Extension       string    `json:"extension"` // keep | lower | upper | remove | replace
	NewExtension    string    `json:"newExtension"`
	IncludeExt      bool      `json:"includeExt"` // apply text steps to the extension too
	SortBy          string    `json:"sortBy"`     // name | modified | size | none
}

// Request lists the files to rename.
type Request struct {
	Paths     []string `json:"paths"`
	Folder    string   `json:"folder"`
	Filter    string   `json:"filter"` // e.g. *.mp4;*.mov
	Recursive bool     `json:"recursive"`
	Folders   bool     `json:"includeFolders"`
	Options   Options  `json:"options"`
	AckLevel2 bool     `json:"ackLevel2"`
	AckLevel4 bool     `json:"ackLevel4"`
}

// Item is one row of the preview.
type Item struct {
	Src     string `json:"src"`
	Dir     string `json:"dir"`
	OldName string `json:"oldName"`
	NewName string `json:"newName"`
	Dst     string `json:"dst"`
	Status  string `json:"status"` // ok | unchanged | conflict | invalid | blocked
	Note    string `json:"note"`
	Level   int    `json:"level"`
	Size    int64  `json:"size"`
}

// Preview is the full computed result.
type Preview struct {
	Items     []Item `json:"items"`
	Ok        int    `json:"ok"`
	Unchanged int    `json:"unchanged"`
	Conflicts int    `json:"conflicts"`
	Invalid   int    `json:"invalid"`
	Blocked   int    `json:"blocked"`
	Needs     string `json:"needs"`
	CanApply  bool   `json:"canApply"`
}

// Renamer computes and applies previews.
type Renamer struct {
	Guard *safety.Guard
	Exec  *fsops.Executor
}

type entry struct {
	path string
	fi   os.FileInfo
}

const maxFiles = 20000

func matchFilter(name, filter string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" || filter == "*" || filter == "*.*" {
		return true
	}
	for _, f := range strings.FieldsFunc(filter, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		if ok, _ := filepath.Match(strings.ToLower(f), strings.ToLower(name)); ok {
			return true
		}
	}
	return false
}

func (r *Renamer) gather(req Request) ([]entry, error) {
	var out []entry
	if len(req.Paths) > 0 {
		for _, p := range req.Paths {
			fi, err := os.Lstat(p)
			if err != nil {
				continue
			}
			out = append(out, entry{p, fi})
		}
		return out, nil
	}
	if req.Folder == "" {
		return nil, errors.New("choose a folder or files to rename")
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range ents {
			full := filepath.Join(dir, e.Name())
			fi, err := e.Info()
			if err != nil {
				continue
			}
			if e.IsDir() {
				if req.Folders && matchFilter(e.Name(), req.Filter) {
					out = append(out, entry{full, fi})
				}
				if req.Recursive && fi.Mode()&os.ModeSymlink == 0 {
					if ok, _ := r.Guard.CanScanInto(full); ok {
						walk(full)
					}
				}
				continue
			}
			if fi.Mode().IsRegular() && matchFilter(e.Name(), req.Filter) {
				out = append(out, entry{full, fi})
			}
			if len(out) > maxFiles {
				return fmt.Errorf("more than %d files selected; narrow the filter", maxFiles)
			}
		}
		return nil
	}
	return out, walk(req.Folder)
}

// dateLayout converts yyyy-MM-dd style formats to Go layouts.
func dateLayout(f string) string {
	if f == "" {
		f = "yyyy-MM-dd"
	}
	r := strings.NewReplacer("yyyy", "2006", "yy", "06", "MMMM", "January", "MMM", "Jan", "MM", "01", "dd", "02", "HH", "15", "mm", "04", "ss", "05")
	return r.Replace(f)
}

var bracketRe = regexp.MustCompile(`\s*[\(\[\{][^\)\]\}]*[\)\]\}]`)
var spaceRe = regexp.MustCompile(`\s+`)

func titleCase(s string) string {
	prev := ' '
	return strings.Map(func(r rune) rune {
		defer func() { prev = r }()
		if unicode.IsSpace(prev) || prev == '_' || prev == '-' || prev == '.' || prev == '(' || prev == '[' {
			return unicode.ToUpper(r)
		}
		return unicode.ToLower(r)
	}, s)
}

func sentenceCase(s string) string {
	s = strings.ToLower(s)
	for i, r := range s {
		if unicode.IsLetter(r) {
			return s[:i] + string(unicode.ToUpper(r)) + s[i+len(string(r)):]
		}
	}
	return s
}

func fmtNumber(n, pad int) string {
	s := strconv.Itoa(n)
	if pad > len(s) {
		s = strings.Repeat("0", pad-len(s)) + s
	}
	return s
}

// transform applies the pipeline to one name.
func transform(name, parent string, isDir bool, idx int, fi os.FileInfo, o Options, findRe *regexp.Regexp) string {
	stem, ext := name, ""
	if !isDir && !o.IncludeExt {
		if e := filepath.Ext(name); e != "" && e != name {
			stem, ext = strings.TrimSuffix(name, e), e
		}
	}
	// 1. find & replace
	if o.Find != "" {
		if findRe != nil {
			if o.FirstOnly {
				done := false
				stem = findRe.ReplaceAllStringFunc(stem, func(m string) string {
					if done {
						return m
					}
					done = true
					return findRe.ReplaceAllString(m, o.Replace)
				})
			} else {
				stem = findRe.ReplaceAllString(stem, o.Replace)
			}
		}
	}
	// 2. remove characters
	if o.RemoveBracketed {
		stem = bracketRe.ReplaceAllString(stem, "")
	}
	if o.RemoveChars != "" || o.RemoveDigits || o.RemoveSymbols || o.RemoveNonASCII {
		stem = strings.Map(func(r rune) rune {
			switch {
			case o.RemoveChars != "" && strings.ContainsRune(o.RemoveChars, r):
				return -1
			case o.RemoveDigits && unicode.IsDigit(r):
				return -1
			case o.RemoveSymbols && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsSpace(r) && r != '-' && r != '_' && r != '.':
				return -1
			case o.RemoveNonASCII && r > 127:
				return -1
			}
			return r
		}, stem)
	}
	if o.SpacesTo != "" {
		stem = spaceRe.ReplaceAllString(strings.TrimSpace(stem), o.SpacesTo)
	}
	if o.CollapseSpaces {
		stem = strings.TrimSpace(spaceRe.ReplaceAllString(stem, " "))
	}
	// 3. case
	switch o.Case {
	case "lower":
		stem = strings.ToLower(stem)
	case "upper":
		stem = strings.ToUpper(stem)
	case "title":
		stem = titleCase(stem)
	case "sentence":
		stem = sentenceCase(stem)
	}
	// 4. prefix / suffix (tokens: {parent} {ext})
	tok := strings.NewReplacer("{parent}", parent, "{ext}", strings.TrimPrefix(ext, "."))
	stem = tok.Replace(o.Prefix) + stem + tok.Replace(o.Suffix)
	// 5. date stamp
	if o.Date.Enabled {
		t := fi.ModTime()
		switch o.Date.Source {
		case "today":
			t = time.Now()
		case "created":
			t = createdTime(fi)
		}
		d := t.Format(dateLayout(o.Date.Format))
		sep := o.Date.Separator
		if o.Date.Position == "suffix" {
			stem = stem + sep + d
		} else {
			stem = d + sep + stem
		}
	}
	// 6. numbering
	if o.Numbering.Enabled {
		step := o.Numbering.Step
		if step == 0 {
			step = 1
		}
		n := fmtNumber(o.Numbering.Start+idx*step, o.Numbering.Pad)
		sep := o.Numbering.Separator
		switch o.Numbering.Position {
		case "replace":
			stem = n
		case "prefix":
			stem = n + sep + stem
		default:
			stem = stem + sep + n
		}
	}
	// 7. extension
	if !isDir {
		switch o.Extension {
		case "lower":
			ext = strings.ToLower(ext)
		case "upper":
			ext = strings.ToUpper(ext)
		case "remove":
			ext = ""
		case "replace":
			ne := strings.TrimSpace(strings.TrimPrefix(o.NewExtension, "."))
			if ne == "" {
				ext = ""
			} else {
				ext = "." + ne
			}
		}
	}
	return stem + ext
}

// BuildPreview computes the exact result of a rename without touching files.
func (r *Renamer) BuildPreview(req Request) (*Preview, error) {
	ents, err := r.gather(req)
	if err != nil {
		return nil, err
	}
	o := req.Options
	switch o.SortBy {
	case "modified":
		sort.SliceStable(ents, func(i, j int) bool { return ents[i].fi.ModTime().Before(ents[j].fi.ModTime()) })
	case "size":
		sort.SliceStable(ents, func(i, j int) bool { return ents[i].fi.Size() < ents[j].fi.Size() })
	case "none":
	default:
		sort.SliceStable(ents, func(i, j int) bool { return naturalLess(ents[i].path, ents[j].path) })
	}
	var findRe *regexp.Regexp
	if o.Find != "" {
		pat := o.Find
		if !o.UseRegex {
			pat = regexp.QuoteMeta(pat)
		}
		if !o.CaseSensitive {
			pat = "(?i)" + pat
		}
		findRe, err = regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("the find pattern isn't a valid regular expression: %v", err)
		}
	}
	p := &Preview{Items: make([]Item, 0, len(ents))}
	sources := map[string]int{}
	for i, e := range ents {
		sources[strings.ToLower(e.path)] = i
	}
	targets := map[string][]int{}
	for i, e := range ents {
		dir := filepath.Dir(e.path)
		newName := transform(e.fi.Name(), filepath.Base(dir), e.fi.IsDir(), i, e.fi, o, findRe)
		it := Item{Src: e.path, Dir: dir, OldName: e.fi.Name(), NewName: newName, Dst: filepath.Join(dir, newName), Size: e.fi.Size()}
		v := r.Guard.Classify(e.path)
		it.Level = int(v.Level)
		switch {
		case newName == e.fi.Name():
			it.Status, it.Note = "unchanged", "No change"
		case v.Level == safety.Critical:
			it.Status, it.Note = "blocked", winx.Local("Protected Windows file: ")+v.Reason
		case fsops.NameProblem(newName) != "":
			it.Status, it.Note = "invalid", fsops.NameProblem(newName)
		default:
			it.Status = "ok"
			if v.Level == safety.Program {
				it.Note = "Level 2 — belongs to " + nonEmpty(v.App, "installed software") + "; renaming may break it"
				if p.Needs == "" {
					p.Needs = "level2"
				}
			} else if v.Level == safety.Unknown {
				it.Note = "Level 4 — " + v.Reason
				if p.Needs != "level2" {
					p.Needs = "level4"
				}
			}
			targets[strings.ToLower(it.Dst)] = append(targets[strings.ToLower(it.Dst)], i)
		}
		p.Items = append(p.Items, it)
	}
	// duplicate targets inside the batch
	for _, idxs := range targets {
		if len(idxs) > 1 {
			for _, i := range idxs {
				p.Items[i].Status, p.Items[i].Note = "conflict", fmt.Sprintf("%d files would get the same name", len(idxs))
			}
		}
	}
	// targets that already exist on disk and aren't being renamed away
	for i := range p.Items {
		it := &p.Items[i]
		if it.Status != "ok" {
			continue
		}
		if strings.EqualFold(it.Src, it.Dst) {
			continue // case-only change
		}
		if _, err := os.Lstat(it.Dst); err == nil {
			if j, ok := sources[strings.ToLower(it.Dst)]; ok && p.Items[j].Status == "ok" && !strings.EqualFold(p.Items[j].Dst, p.Items[j].Src) {
				continue // that file is being renamed too (handled in two phases)
			}
			it.Status, it.Note = "conflict", "A file with this name already exists"
		}
	}
	for _, it := range p.Items {
		switch it.Status {
		case "ok":
			p.Ok++
		case "unchanged":
			p.Unchanged++
		case "conflict":
			p.Conflicts++
		case "invalid":
			p.Invalid++
		case "blocked":
			p.Blocked++
		}
	}
	p.CanApply = p.Ok > 0 && p.Conflicts == 0 && p.Invalid == 0
	return p, nil
}

// Apply renames the files after rebuilding the preview (so what runs is
// exactly what was shown). Chains and swaps go through temporary names.
func (r *Renamer) Apply(ctx context.Context, req Request, progress func(int, int, string)) (*fsops.Result, error) {
	p, err := r.BuildPreview(req)
	if err != nil {
		return nil, err
	}
	if p.Conflicts > 0 || p.Invalid > 0 {
		return nil, errors.New("fix the conflicts and invalid names shown in the preview first")
	}
	if p.Needs == "level2" && !req.AckLevel2 {
		return nil, errors.New("some files belong to installed programs; confirm the Level 2 warning to continue")
	}
	if p.Needs == "level4" && !req.AckLevel4 {
		return nil, errors.New("some files are in unrecognised locations; confirm the Level 4 warning to continue")
	}
	var ok []Item
	srcSet := map[string]bool{}
	for _, it := range p.Items {
		if it.Status == "ok" {
			ok = append(ok, it)
			srcSet[strings.ToLower(it.Src)] = true
		}
	}
	if len(ok) == 0 {
		return nil, errors.New("nothing to rename")
	}
	twoPhase := false
	for _, it := range ok {
		if !strings.EqualFold(it.Src, it.Dst) && srcSet[strings.ToLower(it.Dst)] {
			twoPhase = true
			break
		}
	}
	var acts []fsops.Action
	if twoPhase {
		stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
		tmps := make([]string, len(ok))
		for i, it := range ok {
			tmps[i] = filepath.Join(it.Dir, fmt.Sprintf(".jarvis-rename-%s-%d", stamp, i))
			acts = append(acts, fsops.Action{Kind: fsops.KindRename, Src: it.Src, Dst: tmps[i], Size: it.Size})
		}
		for i, it := range ok {
			acts = append(acts, fsops.Action{Kind: fsops.KindRename, Src: tmps[i], Dst: it.Dst, Size: 0})
		}
	} else {
		for _, it := range ok {
			acts = append(acts, fsops.Action{Kind: fsops.KindRename, Src: it.Src, Dst: it.Dst, Size: it.Size})
		}
	}
	title := fmt.Sprintf("Renamed %d file(s)", len(ok))
	if len(ok) > 0 {
		title += " in " + filepath.Base(ok[0].Dir)
	}
	return r.Exec.Run(ctx, acts, fsops.RunOptions{OpKind: "rename", Title: title,
		Mode:     safety.Mode{Feature: "renamer", AckLevel2: req.AckLevel2, AckLevel4: req.AckLevel4},
		Details:  map[string]any{"count": len(ok), "twoPhase": twoPhase},
		Progress: progress})
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// naturalLess sorts "file2" before "file10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if isDigit(ca) && isDigit(cb) {
			ia, ib := 0, 0
			for ia < len(a) && isDigit(a[ia]) {
				ia++
			}
			for ib < len(b) && isDigit(b[ib]) {
				ib++
			}
			na, _ := strconv.ParseUint(strings.TrimLeft(a[:ia], "0")+"0", 10, 64)
			nb, _ := strconv.ParseUint(strings.TrimLeft(b[:ib], "0")+"0", 10, 64)
			if na != nb {
				return na < nb
			}
			a, b = a[ia:], b[ib:]
			continue
		}
		if ca != cb {
			return ca < cb
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
