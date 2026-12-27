// Package organizer plans and applies folder organisation by category, date,
// extension or custom rules. Plans are always previewed with exact
// destinations before anything moves, and applied through the journaled
// executor so every run can be undone.
package organizer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/catalog"
	"jarvis/internal/fsops"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Conditions decide whether a rule matches a file. Empty fields are ignored;
// all set fields must match.
type Conditions struct {
	Extensions    []string `json:"extensions"`
	Categories    []string `json:"categories"`
	NameContains  string   `json:"nameContains"`
	NameRegex     string   `json:"nameRegex"`
	OlderThanDays int      `json:"olderThanDays"`
	LargerThanMB  float64  `json:"largerThanMB"`
	SmallerThanMB float64  `json:"smallerThanMB"`
}

// Rule is a user-defined organisation rule.
type Rule struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Enabled     bool       `json:"enabled"`
	Priority    int        `json:"priority"`
	Conditions  Conditions `json:"conditions"`
	Destination string     `json:"destination"`
}

// Request asks for a plan.
type Request struct {
	Folder        string `json:"folder"`
	Mode          string `json:"mode"` // rules | category | date | extension
	Recursive     bool   `json:"recursive"`
	IncludeHidden bool   `json:"includeHidden"`
	SkipUnknown   bool   `json:"skipUnknown"`
	AckLevel4     bool   `json:"ackLevel4"`
	Automatic     bool   `json:"-"`
}

// Item is one planned move.
type Item struct {
	Src      string `json:"src"`
	Dst      string `json:"dst"`
	Name     string `json:"name"`
	RelDst   string `json:"relDst"`
	Rule     string `json:"rule"`
	Category string `json:"category"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Status   string `json:"status"` // move | renamed | blocked | unchanged | skipped
	Note     string `json:"note"`
}

// Plan is the full preview.
type Plan struct {
	Folder      string         `json:"folder"`
	Verdict     safety.Verdict `json:"verdict"`
	Needs       string         `json:"needs"`
	Items       []Item         `json:"items"`
	Moves       int            `json:"moves"`
	Renamed     int            `json:"renamed"`
	Blocked     int            `json:"blocked"`
	Skipped     int            `json:"skipped"`
	Unchanged   int            `json:"unchanged"`
	Bytes       int64          `json:"bytes"`
	ByCategory  map[string]int `json:"byCategory"`
	Scanned     int            `json:"scanned"`
	GeneratedAt string         `json:"generatedAt"`
	Request     Request        `json:"request"`
}

// Organizer ties rules, the safety guard and the executor together.
type Organizer struct {
	DB    *store.DB
	Guard *safety.Guard
	Exec  *fsops.Executor
}

// partial-download and lock files that must never be moved mid-write
var transient = map[string]bool{"crdownload": true, "part": true, "partial": true, "download": true, "tmp": true,
	"temp": true, "!ut": true, "opdownload": true, "dtapart": true, "lock": true, "~lock": true, "aria2": true}

// ---------------------------------------------------------------- rules

// ListRules returns rules ordered by priority.
func (o *Organizer) ListRules() ([]Rule, error) {
	rows, err := o.DB.Query(`SELECT id,name,enabled,priority,conditions,destination FROM organizer_rules ORDER BY priority, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var r Rule
		var en int
		var cond string
		if err := rows.Scan(&r.ID, &r.Name, &en, &r.Priority, &cond, &r.Destination); err != nil {
			return nil, err
		}
		r.Enabled = en == 1
		json.Unmarshal([]byte(cond), &r.Conditions)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveRule creates or updates a rule after validation.
func (o *Organizer) SaveRule(r Rule) (Rule, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.Destination = strings.TrimSpace(r.Destination)
	if r.Name == "" {
		return r, errors.New("give the rule a name")
	}
	if r.Destination == "" {
		return r, errors.New("choose a destination folder or pattern")
	}
	if r.Conditions.NameRegex != "" {
		if _, err := regexp.Compile("(?i)" + r.Conditions.NameRegex); err != nil {
			return r, fmt.Errorf("the name pattern isn't a valid regular expression: %v", err)
		}
	}
	for i, e := range r.Conditions.Extensions {
		r.Conditions.Extensions[i] = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e), "."))
	}
	if err := validateTemplate(r.Destination); err != nil {
		return r, err
	}
	cond, _ := json.Marshal(r.Conditions)
	now := store.Now()
	if r.ID == 0 {
		res, err := o.DB.Exec(`INSERT INTO organizer_rules(name,enabled,priority,conditions,destination,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			r.Name, store.BoolInt(r.Enabled), r.Priority, string(cond), r.Destination, now, now)
		if err != nil {
			return r, err
		}
		r.ID, _ = res.LastInsertId()
		return r, nil
	}
	_, err := o.DB.Exec(`UPDATE organizer_rules SET name=?,enabled=?,priority=?,conditions=?,destination=?,updated_at=? WHERE id=?`,
		r.Name, store.BoolInt(r.Enabled), r.Priority, string(cond), r.Destination, now, r.ID)
	return r, err
}

// DeleteRule removes a rule.
func (o *Organizer) DeleteRule(id int64) error {
	_, err := o.DB.Exec(`DELETE FROM organizer_rules WHERE id=?`, id)
	return err
}

var tokenRe = regexp.MustCompile(`\{[a-zA-Z]+\}`)
var knownTokens = map[string]bool{"{category}": true, "{ext}": true, "{EXT}": true, "{year}": true, "{month}": true,
	"{monthname}": true, "{day}": true, "{date}": true}

func validateTemplate(t string) error {
	for _, tok := range tokenRe.FindAllString(t, -1) {
		if !knownTokens[tok] {
			return fmt.Errorf("unknown token %s (use {category}, {ext}, {year}, {month}, {monthname}, {day} or {date})", tok)
		}
	}
	for _, part := range strings.FieldsFunc(t, func(r rune) bool { return r == '\\' || r == '/' }) {
		if part == ".." {
			return errors.New("the destination can't contain '..'")
		}
	}
	return nil
}

func (c Conditions) matches(name string, cat string, size int64, mod time.Time, re *regexp.Regexp) bool {
	ext := catalog.Ext(name)
	if len(c.Extensions) > 0 {
		ok := false
		for _, e := range c.Extensions {
			if e == ext {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(c.Categories) > 0 {
		ok := false
		for _, cc := range c.Categories {
			if strings.EqualFold(cc, cat) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if c.NameContains != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(c.NameContains)) {
		return false
	}
	if re != nil && !re.MatchString(name) {
		return false
	}
	if c.OlderThanDays > 0 && time.Since(mod) < time.Duration(c.OlderThanDays)*24*time.Hour {
		return false
	}
	if c.LargerThanMB > 0 && float64(size) < c.LargerThanMB*1024*1024 {
		return false
	}
	if c.SmallerThanMB > 0 && float64(size) > c.SmallerThanMB*1024*1024 {
		return false
	}
	return true
}

// ExpandTemplate fills a destination template for a file.
func ExpandTemplate(t, name, cat string, mod time.Time) string {
	ext := catalog.Ext(name)
	if ext == "" {
		ext = "no extension"
	}
	if cat == "Unknown" {
		cat = "Other"
	}
	r := strings.NewReplacer("{category}", cat, "{ext}", ext, "{EXT}", strings.ToUpper(ext),
		"{year}", mod.Format("2006"), "{month}", mod.Format("01"), "{monthname}", mod.Format("01 January"),
		"{day}", mod.Format("02"), "{date}", mod.Format("2006-01-02"))
	out := r.Replace(t)
	out = strings.NewReplacer(`\`, string(filepath.Separator), "/", string(filepath.Separator)).Replace(out)
	return out
}

// ---------------------------------------------------------------- planning

type candidate struct {
	path string
	fi   os.FileInfo
}

// BuildPlan scans the folder and computes exact destinations.
func (o *Organizer) BuildPlan(ctx context.Context, req Request, progress func(int)) (*Plan, error) {
	folder := filepath.Clean(strings.TrimSpace(req.Folder))
	if folder == "" || folder == "." {
		return nil, errors.New("choose a folder to organise")
	}
	st, err := os.Stat(folder)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("folder not found: %s", folder)
	}
	if req.Mode == "" {
		req.Mode = "rules"
	}
	plan := &Plan{Folder: folder, ByCategory: map[string]int{}, GeneratedAt: store.Now(), Request: req, Items: []Item{}}
	plan.Verdict = o.Guard.Classify(filepath.Join(folder, "_probe_"))
	fv := o.Guard.Classify(folder)
	if fv.Level == safety.Critical && plan.Verdict.Level != safety.Personal {
		plan.Verdict = fv
	}
	switch plan.Verdict.Level {
	case safety.Critical, safety.Program:
		return nil, fmt.Errorf("Jarvis won't organise this folder: %s (Level %d). The organizer only works in personal folders", plan.Verdict.Reason, plan.Verdict.Level)
	case safety.Unknown:
		plan.Needs = "level4"
		if req.Automatic {
			return nil, errors.New("scheduled organisation only runs in personal folders")
		}
	}
	if ok, why := o.Guard.CanScanInto(folder); !ok {
		return nil, fmt.Errorf("can't scan this folder: %s", why)
	}

	rules := []Rule{}
	if req.Mode == "rules" {
		all, err := o.ListRules()
		if err != nil {
			return nil, err
		}
		for _, r := range all {
			if r.Enabled {
				rules = append(rules, r)
			}
		}
	}
	regexes := map[int64]*regexp.Regexp{}
	for _, r := range rules {
		if r.Conditions.NameRegex != "" {
			regexes[r.ID], _ = regexp.Compile("(?i)" + r.Conditions.NameRegex)
		}
	}

	var cands []candidate
	err = o.collect(ctx, folder, req, &cands, plan, progress)
	if err != nil {
		return nil, err
	}
	reserved := map[string]bool{}
	for _, c := range cands {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		name := c.fi.Name()
		cat := catalog.Category(name)
		it := Item{Src: c.path, Name: name, Category: cat, Size: c.fi.Size(), Modified: store.FormatTime(c.fi.ModTime())}
		tmpl, ruleName := "", ""
		for _, r := range rules {
			if r.Conditions.matches(name, cat, c.fi.Size(), c.fi.ModTime(), regexes[r.ID]) {
				tmpl, ruleName = r.Destination, r.Name
				break
			}
		}
		if tmpl == "" {
			switch req.Mode {
			case "date":
				tmpl, ruleName = "{year}"+string(filepath.Separator)+"{monthname}", "By date"
			case "extension":
				tmpl, ruleName = "{EXT}", "By extension"
			default:
				tmpl, ruleName = "{category}", "By category"
			}
			if req.SkipUnknown && cat == "Unknown" {
				it.Status, it.Note = "skipped", "Unrecognised file type (skipped by your choice)"
				plan.Skipped++
				plan.Items = append(plan.Items, it)
				continue
			}
		}
		it.Rule = ruleName
		rel := ExpandTemplate(tmpl, name, cat, c.fi.ModTime())
		var dstDir string
		if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
			dstDir = filepath.Clean(rel)
		} else {
			dstDir = filepath.Join(folder, rel)
		}
		dst := filepath.Join(dstDir, name)
		if strings.EqualFold(filepath.Clean(dst), filepath.Clean(c.path)) {
			it.Status, it.Dst, it.Note = "unchanged", dst, "Already in place"
			plan.Unchanged++
			plan.Items = append(plan.Items, it)
			continue
		}
		if d := o.Guard.Check(safety.ActWriteInto, dst, safety.Mode{Feature: "organizer", AckLevel4: true}); !d.Allowed {
			it.Status, it.Dst, it.Note = "blocked", dst, d.Message
			plan.Blocked++
			plan.Items = append(plan.Items, it)
			continue
		}
		final := uniqueSim(dst, reserved)
		reserved[strings.ToLower(final)] = true
		it.Dst = final
		it.RelDst = relOrAbs(folder, final)
		if final != dst {
			it.Status, it.Note = "renamed", "A file with this name already exists there, so it will be saved as "+filepath.Base(final)
			plan.Renamed++
		} else {
			it.Status = "move"
		}
		plan.Moves++
		plan.Bytes += it.Size
		plan.ByCategory[cat]++
		plan.Items = append(plan.Items, it)
	}
	sort.SliceStable(plan.Items, func(i, j int) bool { return statusRank(plan.Items[i].Status) < statusRank(plan.Items[j].Status) })
	return plan, nil
}

func statusRank(s string) int {
	switch s {
	case "move", "renamed":
		return 0
	case "blocked":
		return 1
	case "skipped":
		return 2
	}
	return 3
}

func relOrAbs(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

func uniqueSim(p string, reserved map[string]bool) string {
	taken := func(c string) bool {
		if reserved[strings.ToLower(c)] {
			return true
		}
		_, err := os.Lstat(c)
		return err == nil
	}
	if !taken(p) {
		return p
	}
	dir, base := filepath.Split(p)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; ; i++ {
		c := filepath.Join(dir, stem+" ("+strconv.Itoa(i)+")"+ext)
		if !taken(c) {
			return c
		}
	}
}

func (o *Organizer) collect(ctx context.Context, folder string, req Request, out *[]candidate, plan *Plan, progress func(int)) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	recent := time.Now().Add(-2 * time.Minute)
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		full := filepath.Join(folder, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if e.IsDir() {
			if !req.Recursive || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if ok, _ := o.Guard.CanScanInto(full); !ok {
				continue
			}
			if err := o.collect(ctx, full, req, out, plan, progress); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		plan.Scanned++
		if progress != nil && plan.Scanned%200 == 0 {
			progress(plan.Scanned)
		}
		skip := ""
		v := o.Guard.Classify(full)
		switch {
		case catalog.IsProtectedName(e.Name()):
			skip = winx.Local("Managed by Windows (") + e.Name() + ")"
		case transient[catalog.Ext(e.Name())]:
			skip = "Download or temporary file still in progress"
		case info.ModTime().After(recent):
			skip = "Modified in the last 2 minutes (may still be downloading)"
		case v.Level == safety.Critical || v.Level == safety.Program:
			skip = v.Reason
		case hasTag(v, "system-attribute"):
			skip = "Marked as a system file"
		case hasTag(v, "reparse"):
			skip = "Link or shortcut target (not moved)"
		case hasTag(v, "hidden") && !req.IncludeHidden:
			skip = "Hidden file"
		}
		if skip != "" {
			plan.Skipped++
			plan.Items = append(plan.Items, Item{Src: full, Name: e.Name(), Category: catalog.Category(e.Name()), Size: info.Size(),
				Modified: store.FormatTime(info.ModTime()), Status: "skipped", Note: skip})
			continue
		}
		*out = append(*out, candidate{path: full, fi: info})
	}
	return nil
}

func hasTag(v safety.Verdict, t string) bool {
	for _, x := range v.Tags {
		if x == t {
			return true
		}
	}
	return false
}

// Apply executes a plan's movable items. Destinations are re-checked by the
// executor at run time; any new conflict gets a unique name.
func (o *Organizer) Apply(ctx context.Context, plan *Plan, automatic bool, progress func(done, total int, cur string)) (*fsops.Result, error) {
	var acts []fsops.Action
	for _, it := range plan.Items {
		if it.Status == "move" || it.Status == "renamed" {
			acts = append(acts, fsops.Action{Kind: fsops.KindMove, Src: it.Src, Dst: it.Dst, Size: it.Size, AutoUnique: true})
		}
	}
	if len(acts) == 0 {
		return nil, errors.New("nothing to move — everything is already organised")
	}
	source := "manual"
	if automatic {
		source = "scheduled"
	}
	title := fmt.Sprintf("Organised %d file(s) in %s", len(acts), filepath.Base(plan.Folder))
	return o.Exec.Run(ctx, acts, fsops.RunOptions{
		OpKind: "organize", Title: title, Source: source,
		Mode:     safety.Mode{Feature: "organizer", Automatic: automatic, AckLevel4: plan.Request.AckLevel4 && !automatic},
		Details:  map[string]any{"folder": plan.Folder, "mode": plan.Request.Mode, "byCategory": plan.ByCategory},
		Progress: progress,
	})
}

// ---------------------------------------------------------------- schedules

// Schedule automatically organises a personal folder at an interval.
type Schedule struct {
	ID              int64  `json:"id"`
	Folder          string `json:"folder"`
	IntervalMinutes int    `json:"intervalMinutes"`
	Enabled         bool   `json:"enabled"`
	LastRunAt       string `json:"lastRunAt"`
	LastOperationID int64  `json:"lastOperationId"`
	LastResult      string `json:"lastResult"`
}

// ListSchedules returns all schedules.
func (o *Organizer) ListSchedules() ([]Schedule, error) {
	rows, err := o.DB.Query(`SELECT id,folder,interval_minutes,enabled,COALESCE(last_run_at,''),COALESCE(last_operation_id,0),last_result FROM organizer_schedules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		var s Schedule
		var en int
		rows.Scan(&s.ID, &s.Folder, &s.IntervalMinutes, &en, &s.LastRunAt, &s.LastOperationID, &s.LastResult)
		s.Enabled = en == 1
		out = append(out, s)
	}
	return out, rows.Err()
}

// SaveSchedule validates that the folder is personal (Level 3) and stores it.
func (o *Organizer) SaveSchedule(s Schedule) (Schedule, error) {
	s.Folder = filepath.Clean(strings.TrimSpace(s.Folder))
	if fi, err := os.Stat(s.Folder); err != nil || !fi.IsDir() {
		return s, errors.New("folder not found")
	}
	if v := o.Guard.Classify(filepath.Join(s.Folder, "_probe_")); v.Level != safety.Personal {
		return s, fmt.Errorf("automatic organisation is only allowed in personal folders (this is Level %d: %s). Mark it as personal in Settings > Safety first", v.Level, v.Reason)
	}
	if s.IntervalMinutes < 15 {
		s.IntervalMinutes = 15
	}
	if s.ID == 0 {
		res, err := o.DB.Exec(`INSERT INTO organizer_schedules(folder,interval_minutes,enabled,created_at) VALUES(?,?,?,?)`, s.Folder, s.IntervalMinutes, store.BoolInt(s.Enabled), store.Now())
		if err != nil {
			return s, err
		}
		s.ID, _ = res.LastInsertId()
		return s, nil
	}
	_, err := o.DB.Exec(`UPDATE organizer_schedules SET folder=?, interval_minutes=?, enabled=? WHERE id=?`, s.Folder, s.IntervalMinutes, store.BoolInt(s.Enabled), s.ID)
	return s, err
}

// DeleteSchedule removes a schedule.
func (o *Organizer) DeleteSchedule(id int64) error {
	_, err := o.DB.Exec(`DELETE FROM organizer_schedules WHERE id=?`, id)
	return err
}

// RunDueSchedules organises folders whose interval has elapsed. Only Level 3
// files move; everything else is skipped by the Safety Guard. Returns a short
// description of each run for notifications.
func (o *Organizer) RunDueSchedules(ctx context.Context, force int64) []string {
	list, err := o.ListSchedules()
	if err != nil {
		return nil
	}
	var notes []string
	for _, s := range list {
		if force == 0 && !s.Enabled {
			continue
		}
		if force != 0 && s.ID != force {
			continue
		}
		if force == 0 && s.LastRunAt != "" && time.Since(store.ParseTime(s.LastRunAt)) < time.Duration(s.IntervalMinutes)*time.Minute {
			continue
		}
		result := ""
		var opID int64
		plan, err := o.BuildPlan(ctx, Request{Folder: s.Folder, Mode: "rules", Automatic: true}, nil)
		switch {
		case err != nil:
			result = "Skipped: " + err.Error()
		case plan.Moves == 0:
			result = "Nothing to organise"
		default:
			res, err := o.Apply(ctx, plan, true, nil)
			if err != nil {
				result = "Failed: " + err.Error()
			} else {
				opID = res.Operation.ID
				result = fmt.Sprintf("Moved %d file(s)", res.Operation.Succeeded)
				notes = append(notes, fmt.Sprintf("%s: %s", filepath.Base(s.Folder), result))
			}
		}
		o.DB.Exec(`UPDATE organizer_schedules SET last_run_at=?, last_operation_id=?, last_result=? WHERE id=?`, store.Now(), sql.NullInt64{Int64: opID, Valid: opID != 0}, result, s.ID)
	}
	return notes
}
