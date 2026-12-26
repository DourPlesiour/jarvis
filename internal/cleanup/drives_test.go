package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/testutil"
)

func TestDriveJunkOnlyMatchesKnownJunk(t *testing.T) {
	e := testutil.New(t)
	c := &Cleaner{DB: e.DB, Guard: e.Guard, Exec: e.Exec}
	d, day := e.Other, 24*time.Hour
	w := func(p string, age time.Duration) {
		testutil.Write(t, filepath.Join(d, filepath.FromSlash(p)), "x", age)
	}
	junk := []string{"Photos/Thumbs.db", "Photos/._pic.jpg", "Photos/.DS_Store", "Docs/~$Report.docx", "Dl/film.mkv.crdownload", "Work/old.tmp", "Work/app.dmp"}
	for _, p := range junk {
		w(p, 60*day)
	}
	w("Photos/pic.jpg", 60*day)
	w("Cache/Media Cache Files/a.cfa", day)
	w("Proj/Adobe Premiere Pro Video Previews/r.mp4", day)
	// must never be reported
	for _, p := range []string{"Docs/Report.docx", "Dl/new.crdownload", "Work/new.tmp", "Mac/._lonely", "Mine/Media Cache/holiday.jpg",
		"Windows/Thumbs.db", "SteamLibrary/x.tmp", "code/node_modules/a.tmp", "Tool/uninstall.exe", "Tool/x.tmp"} {
		age := 60 * day
		if p == "Dl/new.crdownload" || p == "Work/new.tmp" {
			age = time.Hour
		}
		w(p, age)
	}
	res := &Result{}
	c.scanJunkRoot(context.Background(), d, "X:", res)
	got := map[string]bool{}
	for _, f := range res.Findings {
		rel, _ := filepath.Rel(d, f.Path)
		got[filepath.ToSlash(rel)] = f.Selected
	}
	want := map[string]bool{"Cache/Media Cache Files": true, "Proj/Adobe Premiere Pro Video Previews": false}
	for _, p := range junk {
		want[p] = true
	}
	for p, sel := range want {
		if s, ok := got[p]; !ok || s != sel {
			t.Errorf("%s: found=%v selected=%v, want selected=%v", p, ok, s, sel)
		}
		delete(got, p)
	}
	for p := range got {
		t.Errorf("not junk but reported: %s", p)
	}
	if _, err := os.Stat(filepath.Join(d, "Photos", "Thumbs.db")); err != nil {
		t.Error("scanning must not change anything")
	}
}
