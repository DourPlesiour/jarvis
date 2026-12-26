// Package library keeps the texts you reuse: prompts, skills (SKILL.md files),
// snippets, notes and links. Everything stays in Jarvis's own database.
package library

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"jarvis/internal/store"
)

// Kinds are the item types, in the order they are shown.
var Kinds = []string{"prompt", "skill", "snippet", "note", "link"}

const maxBody = 1 << 20 // 1 MB of text is far beyond any prompt or skill

// Item is one saved text.
type Item struct {
	ID        int64    `json:"id"`
	Kind      string   `json:"kind"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Tags      []string `json:"tags"`
	Favourite bool     `json:"favourite"`
	Uses      int      `json:"uses"`
	LastUsed  string   `json:"lastUsed,omitempty"`
	DeletedAt string   `json:"deletedAt,omitempty"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
	Size      int      `json:"size"`
}

// Service is the module.
type Service struct{ DB *store.DB }

// Error is a problem the user can fix (shown as a 400).
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func bad(f string, a ...any) error { return &Error{fmt.Sprintf(f, a...)} }

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func cleanTags(in []string) string {
	seen := map[string]bool{}
	var out []string
	for _, t := range in {
		t = strings.TrimLeft(strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(t, ",", " ")), "-")), "#")
		if t == "" || seen[t] || len([]rune(t)) > 40 || len(out) >= 20 {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return strings.Join(out, ",")
}

const cols = `id,kind,title,body,tags,favourite,uses,COALESCE(last_used_at,''),COALESCE(deleted_at,''),created_at,updated_at,length(body)`

func scan(sc interface{ Scan(...any) error }) (*Item, error) {
	var it Item
	var tags string
	var fav int
	if err := sc.Scan(&it.ID, &it.Kind, &it.Title, &it.Body, &tags, &fav, &it.Uses, &it.LastUsed, &it.DeletedAt, &it.CreatedAt, &it.UpdatedAt, &it.Size); err != nil {
		return nil, err
	}
	it.Favourite = fav == 1
	it.Tags = []string{}
	if tags != "" {
		it.Tags = strings.Split(tags, ",")
	}
	return &it, nil
}

// Get loads one item.
func (s *Service) Get(id int64) (*Item, error) {
	it, err := scan(s.DB.QueryRow(`SELECT `+cols+` FROM library_items WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, bad("that item no longer exists")
	}
	return it, err
}

// Filter selects items.
type Filter struct {
	Kind, Tag, Query string
	Trash            bool
	Limit            int
}

// List returns items, favourites first, with bodies shortened to a preview.
func (s *Service) List(f Filter) ([]Item, error) {
	q := `SELECT ` + strings.Replace(cols, "title,body,", "title,substr(body,1,400),", 1) + ` FROM library_items WHERE deleted_at IS ` + map[bool]string{true: "NOT NULL", false: "NULL"}[f.Trash]
	var args []any
	if f.Kind != "" {
		q += ` AND kind=?`
		args = append(args, f.Kind)
	}
	if f.Tag != "" {
		q += ` AND instr(','||tags||',', ?)>0`
		args = append(args, ","+f.Tag+",")
	}
	for _, w := range strings.Fields(strings.ToLower(f.Query)) {
		q += ` AND (instr(lower(title),?)>0 OR instr(lower(tags),?)>0 OR instr(lower(body),?)>0)`
		args = append(args, w, w, w)
	}
	if f.Limit <= 0 || f.Limit > 2000 {
		f.Limit = 500
	}
	rows, err := s.DB.Query(q+` ORDER BY favourite DESC, COALESCE(last_used_at,updated_at) DESC, id DESC LIMIT ?`, append(args, f.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		it, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *it)
	}
	return out, rows.Err()
}

// Summary counts what is saved.
type Summary struct {
	Kinds map[string]int `json:"kinds"`
	Tags  []TagCount     `json:"tags"`
	Total int            `json:"total"`
	Trash int            `json:"trash"`
}

// TagCount is a tag and how often it is used.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Summary returns counts for the filters.
func (s *Service) Summary() (*Summary, error) {
	out := &Summary{Kinds: map[string]int{}, Tags: []TagCount{}}
	rows, err := s.DB.Query(`SELECT kind,tags,deleted_at IS NOT NULL FROM library_items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := map[string]int{}
	for rows.Next() {
		var k, t string
		var del bool
		rows.Scan(&k, &t, &del)
		if del {
			out.Trash++
			continue
		}
		out.Total++
		out.Kinds[k]++
		if t != "" {
			for _, x := range strings.Split(t, ",") {
				tags[x]++
			}
		}
	}
	for t, n := range tags {
		out.Tags = append(out.Tags, TagCount{t, n})
	}
	sort.Slice(out.Tags, func(i, j int) bool {
		if out.Tags[i].Count != out.Tags[j].Count {
			return out.Tags[i].Count > out.Tags[j].Count
		}
		return out.Tags[i].Tag < out.Tags[j].Tag
	})
	return out, rows.Err()
}

// Save creates or updates an item.
func (s *Service) Save(it Item) (*Item, error) {
	it.Title = strings.TrimSpace(it.Title)
	if r := []rune(it.Title); len(r) > 200 {
		it.Title = string(r[:200])
	}
	if !validKind(it.Kind) {
		return nil, bad("choose what kind of item this is")
	}
	if len(it.Body) > maxBody {
		return nil, bad("this text is too long (the limit is 1 MB)")
	}
	if strings.TrimSpace(it.Body) == "" {
		return nil, bad("there is no text to save")
	}
	if it.Kind == "link" {
		it.Body = strings.TrimSpace(it.Body)
		if !strings.HasPrefix(it.Body, "https://") && !strings.HasPrefix(it.Body, "http://") {
			return nil, bad("a link starts with https:// or http://")
		}
	}
	if it.Title == "" {
		it.Title = titleOf(it.Body)
	}
	now := store.Now()
	if it.ID == 0 {
		res, err := s.DB.Exec(`INSERT INTO library_items(kind,title,body,tags,favourite,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			it.Kind, it.Title, it.Body, cleanTags(it.Tags), store.BoolInt(it.Favourite), now, now)
		if err != nil {
			return nil, err
		}
		it.ID, _ = res.LastInsertId()
	} else {
		if _, err := s.Get(it.ID); err != nil {
			return nil, err
		}
		if _, err := s.DB.Exec(`UPDATE library_items SET kind=?,title=?,body=?,tags=?,favourite=?,updated_at=? WHERE id=?`,
			it.Kind, it.Title, it.Body, cleanTags(it.Tags), store.BoolInt(it.Favourite), now, it.ID); err != nil {
			return nil, err
		}
	}
	return s.Get(it.ID)
}

// SetFavourite pins or unpins an item.
func (s *Service) SetFavourite(id int64, on bool) error {
	_, err := s.DB.Exec(`UPDATE library_items SET favourite=? WHERE id=?`, store.BoolInt(on), id)
	return err
}

// Used counts a copy, so what you use most stays near the top.
func (s *Service) Used(id int64) error {
	_, err := s.DB.Exec(`UPDATE library_items SET uses=uses+1,last_used_at=? WHERE id=?`, store.Now(), id)
	return err
}

// Delete moves an item to Trash; from Trash it is removed for good.
func (s *Service) Delete(id int64) error {
	it, err := s.Get(id)
	if err != nil {
		return err
	}
	if it.DeletedAt != "" {
		_, err = s.DB.Exec(`DELETE FROM library_items WHERE id=?`, id)
		return err
	}
	_, err = s.DB.Exec(`UPDATE library_items SET deleted_at=? WHERE id=?`, store.Now(), id)
	return err
}

// Restore brings an item back from Trash.
func (s *Service) Restore(id int64) error {
	_, err := s.DB.Exec(`UPDATE library_items SET deleted_at=NULL WHERE id=?`, id)
	return err
}

// titleOf uses the first heading or line as a title.
func titleOf(body string) string {
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))
		if l != "" && l != "---" {
			if r := []rune(l); len(r) > 80 {
				l = strings.TrimSpace(string(r[:80])) + "…"
			}
			return l
		}
	}
	return "Untitled"
}

var frontName = regexp.MustCompile(`(?m)^name:[ \t]*(.+?)[ \t]*$`)

// frontMatterName reads "name:" from the --- block at the top of a skill file.
func frontMatterName(body string) string {
	b := strings.ReplaceAll(body, "\r\n", "\n")
	if !strings.HasPrefix(b, "---\n") {
		return ""
	}
	end := strings.Index(b[4:], "\n---")
	if end < 0 {
		return ""
	}
	if m := frontName.FindStringSubmatch(b[4 : 4+end]); m != nil {
		return strings.Trim(m[1], `"'`)
	}
	return ""
}

// ImportResult reports an import.
type ImportResult struct {
	Added   int      `json:"added"`
	Known   int      `json:"known"` // identical text is already saved
	Skipped []string `json:"skipped"`
}

var textExt = map[string]bool{".md": true, ".txt": true, ".markdown": true, ".prompt": true}

// Import reads text files, and SKILL.md files inside folders. The files are
// only read, never moved or changed.
func (s *Service) Import(paths []string, kind string) (*ImportResult, error) {
	res := &ImportResult{Skipped: []string{}}
	if kind != "" && !validKind(kind) {
		return nil, bad("choose what kind of items these are")
	}
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			res.Skipped = append(res.Skipped, filepath.Base(p)+": can't be opened")
			continue
		}
		if !fi.IsDir() {
			s.importFile(p, kind, res)
			continue
		}
		seen := 0
		filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if n := d.Name(); path != p && (n == "node_modules" || n == ".git") {
					return filepath.SkipDir
				}
				if seen++; seen > 5000 {
					return filepath.SkipAll
				}
				return nil
			}
			if d.Type().IsRegular() && strings.EqualFold(d.Name(), "SKILL.md") {
				s.importFile(path, "skill", res)
			}
			return nil
		})
	}
	return res, nil
}

func (s *Service) importFile(path, kind string, res *ImportResult) {
	name := filepath.Base(path)
	skip := func(why string) { res.Skipped = append(res.Skipped, name+": "+why) }
	if !textExt[strings.ToLower(filepath.Ext(name))] {
		skip("only .md and .txt files can be saved here")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		skip("can't be opened")
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBody+1))
	if err != nil || len(b) > maxBody {
		skip("too large (the limit is 1 MB)")
		return
	}
	body := strings.TrimPrefix(string(b), "\ufeff")
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		skip("not a plain text file")
		return
	}
	if strings.TrimSpace(body) == "" {
		skip("empty")
		return
	}
	isSkill := strings.EqualFold(name, "SKILL.md")
	title := strings.TrimSuffix(name, filepath.Ext(name))
	if isSkill || kind == "skill" {
		if n := frontMatterName(body); n != "" {
			title = n
		} else if isSkill {
			title = filepath.Base(filepath.Dir(path))
		}
	}
	if isSkill {
		kind = "skill"
	} else if kind == "" {
		kind = "prompt"
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM library_items WHERE deleted_at IS NULL AND body=?`, body).Scan(&n)
	if n > 0 {
		res.Known++
		return
	}
	if _, err := s.Save(Item{Kind: kind, Title: title, Body: body}); err != nil {
		skip(err.Error())
		return
	}
	res.Added++
}

var unsafeName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// FileName turns a title into a safe file name.
func FileName(title string) string {
	n := strings.Trim(unsafeName.ReplaceAllString(title, " "), " .")
	n = strings.Join(strings.Fields(n), " ")
	if r := []rune(n); len(r) > 80 {
		n = strings.TrimSpace(string(r[:80]))
	}
	if n == "" {
		n = "Untitled"
	}
	return n
}

// Export writes everything as plain .md files in a zip.
func (s *Service) Export(w io.Writer) error {
	rows, err := s.DB.Query(`SELECT kind,title,body FROM library_items WHERE deleted_at IS NULL ORDER BY kind,title COLLATE NOCASE,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	z := zip.NewWriter(w)
	used := map[string]int{}
	for rows.Next() {
		var k, t, b string
		if err := rows.Scan(&k, &t, &b); err != nil {
			return err
		}
		name := k + "s/" + FileName(t)
		key := strings.ToLower(name)
		used[key]++
		if n := used[key]; n > 1 {
			name = fmt.Sprintf("%s (%d)", name, n)
		}
		if k == "skill" {
			name += "/SKILL.md"
		} else {
			name += ".md"
		}
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, b); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return z.Close()
}
