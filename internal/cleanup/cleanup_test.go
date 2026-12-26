package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/store"
	"jarvis/internal/testutil"
	"jarvis/internal/winx"
)

func TestScanAndApply(t *testing.T) {
	e := testutil.New(t)
	temp := filepath.Join(e.Home, "AppData", "Local", "Temp")
	c := &Cleaner{DB: e.DB, Guard: e.Guard, Exec: e.Exec, Sys: winx.SystemDirs{Temp: temp, LocalAppData: filepath.Join(e.Home, "AppData", "Local")}}
	c.Known.Downloads = e.Downloads
	testutil.Write(t, filepath.Join(temp, "old.tmp"), "old temp", 72*time.Hour)
	testutil.Write(t, filepath.Join(temp, "new.tmp"), "in use", time.Minute)
	testutil.Write(t, filepath.Join(e.Downloads, "Setup-App.exe"), "installer", 40*24*time.Hour)
	testutil.Write(t, filepath.Join(e.Downloads, "pack.zip"), "zip", 40*24*time.Hour)
	os.MkdirAll(filepath.Join(e.Downloads, "pack"), 0o755)
	testutil.Write(t, filepath.Join(e.Downloads, "pack", "inside.txt"), "x", time.Hour)
	testutil.Write(t, filepath.Join(e.Downloads, "movie.iso.crdownload"), "partial", 10*24*time.Hour)
	big := make([]byte, 4096)
	for i := range big {
		big[i] = byte(i % 251)
	}
	os.WriteFile(filepath.Join(e.Documents, "clip.mov"), big, 0o644)
	os.MkdirAll(filepath.Join(e.Videos, "Copies"), 0o755)
	os.WriteFile(filepath.Join(e.Videos, "Copies", "clip - Copy.mov"), big, 0o644)
	big2 := append([]byte{}, big...)
	big2[2000] ^= 1
	os.WriteFile(filepath.Join(e.Videos, "different.mov"), big2, 0o644)
	os.MkdirAll(filepath.Join(e.Documents, "Empty", "AlsoEmpty"), 0o755)

	res, err := c.Scan(context.Background(), Request{Categories: []string{CatTemp, CatDownloads, CatDuplicates, CatEmpty, CatLarge},
		Roots: []string{e.Documents, e.Videos, e.Downloads}, DupMode: "content", DupMinBytes: 1000, LargeMB: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]Finding{}
	for _, f := range res.Findings {
		got[f.Category] = append(got[f.Category], f)
	}
	if len(got[CatTemp]) != 1 || got[CatTemp][0].Name != "old.tmp" {
		t.Fatalf("temp: %+v", got[CatTemp])
	}
	if len(got[CatDownloads]) != 3 {
		t.Fatalf("downloads: %+v", got[CatDownloads])
	}
	dups := got[CatDuplicates]
	if len(dups) != 2 || !dups[0].Keep || dups[0].Name != "clip.mov" || dups[1].Keep || !dups[1].Selected || !dups[1].Verified {
		t.Fatalf("dups: %+v", dups)
	}
	if len(got[CatEmpty]) != 2 {
		t.Fatalf("empty: %+v", got[CatEmpty])
	}
	if len(got[CatLarge]) != 0 {
		t.Fatalf("large threshold wrong")
	}
	// apply: quarantine duplicate, remove empty dirs (deepest first as listed)
	var items []ApplyItem
	items = append(items, ApplyItem{Path: dups[1].Path, Action: "quarantine", Size: dups[1].Size})
	for _, f := range got[CatEmpty] {
		items = append(items, ApplyItem{Path: f.Path, Action: "rmdir"})
	}
	r, err := c.Apply(context.Background(), ApplyRequest{Items: items}, e.Quarantine, nil)
	if err != nil || r.Operation.Succeeded != 3 {
		t.Fatalf("apply: %v %+v", err, r.Items)
	}
	if testutil.Exists(dups[1].Path) || !testutil.Exists(dups[0].Path) {
		t.Fatal("wrong file removed")
	}
	q := ListQuarantine(e.Quarantine)
	if len(q) != 1 || q[0].Files != 1 {
		t.Fatalf("quarantine list: %+v", q)
	}
	if _, err := e.Exec.Undo(r.Operation.ID); err != nil || !testutil.Exists(dups[1].Path) {
		t.Fatalf("undo cleanup: %v", err)
	}
	// purge only touches the quarantine folder
	os.MkdirAll(filepath.Join(e.Quarantine, "op-000099"), 0o755)
	testutil.Write(t, filepath.Join(e.Quarantine, "op-000099", "x"), "x", 0)
	old := time.Now().AddDate(0, 0, -40)
	os.Chtimes(filepath.Join(e.Quarantine, "op-000099"), old, old)
	n, err := PurgeQuarantine(e.Quarantine, 30, "")
	if err != nil || n != 1 || testutil.Exists(filepath.Join(e.Quarantine, "op-000099")) {
		t.Fatalf("purge: %d %v", n, err)
	}
	_ = store.Now
}
