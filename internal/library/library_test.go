package library

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"jarvis/internal/store"
)

func open(t *testing.T) *Service {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "j.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Service{DB: db}
}

func TestSaveSearchTrash(t *testing.T) {
	s := open(t)
	a, err := s.Save(Item{Kind: "prompt", Body: "# Hook writer\nWrite 5 hooks about {{topic}}", Tags: []string{"Video", "#video", "Short Form"}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Title != "Hook writer" || len(a.Tags) != 2 || a.Tags[1] != "short-form" {
		t.Fatalf("%+v", a)
	}
	b, _ := s.Save(Item{Kind: "note", Title: "Zed", Body: "plain"})
	s.SetFavourite(b.ID, true)
	if l, _ := s.List(Filter{}); len(l) != 2 || l[0].ID != b.ID {
		t.Fatal("favourites come first")
	}
	if l, _ := s.List(Filter{Query: "HOOKS topic"}); len(l) != 1 || l[0].ID != a.ID {
		t.Fatal("search")
	}
	if l, _ := s.List(Filter{Tag: "video"}); len(l) != 1 {
		t.Fatal("tag")
	}
	if l, _ := s.List(Filter{Tag: "vid"}); len(l) != 0 {
		t.Fatal("a tag must match whole")
	}
	s.Delete(a.ID)
	if l, _ := s.List(Filter{}); len(l) != 1 {
		t.Fatal("trash")
	}
	s.Restore(a.ID)
	s.Delete(a.ID)
	s.Delete(a.ID)
	if _, err := s.Get(a.ID); err == nil {
		t.Fatal("deleting from trash removes it")
	}
	for _, x := range []Item{{Kind: "x", Body: "a"}, {Kind: "note"}, {Kind: "link", Body: "javascript:alert(1)"}} {
		if _, err := s.Save(x); err == nil {
			t.Errorf("accepted %+v", x)
		}
	}
}

func TestImportExport(t *testing.T) {
	s := open(t)
	dir := t.TempDir()
	write := func(p, b string) string {
		p = filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(b), 0o644)
		return p
	}
	write("skills/one/SKILL.md", "---\r\nname: \"My Skill\"\r\ndescription: x\r\n---\r\nBody")
	write("skills/two/SKILL.md", "no front matter")
	write("skills/two/other.md", "ignored inside folders")
	p := write("idea.txt", "an idea")
	bin := write("bad.txt", "a\x00b")
	exe := write("x.exe", "MZ")
	res, err := s.Import([]string{filepath.Join(dir, "skills"), p, bin, exe}, "")
	if err != nil || res.Added != 3 || len(res.Skipped) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if res, _ = s.Import([]string{p}, ""); res.Known != 1 || res.Added != 0 {
		t.Fatalf("same text twice: %+v", res)
	}
	l, _ := s.List(Filter{Kind: "skill"})
	names := map[string]bool{}
	for _, x := range l {
		names[x.Title] = true
	}
	if !names["My Skill"] || !names["two"] {
		t.Fatal(names)
	}
	s.Save(Item{Kind: "note", Title: `..\..\evil: a/b`, Body: "x"})
	var buf bytes.Buffer
	if err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(z.File) != 4 {
		t.Fatal(err, len(z.File))
	}
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) {
			t.Error("unsafe name", f.Name)
		}
	}
}
