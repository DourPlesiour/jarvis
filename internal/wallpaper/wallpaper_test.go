package wallpaper

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScan(t *testing.T) {
	lib := t.TempDir()
	put := func(p, text string) {
		p = filepath.Join(lib, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	put("workshop/content/431960/11/project.json", "\ufeff"+`{"title":"Zebra","type":"Video","file":"a.mp4","preview":"preview.gif"}`)
	put("workshop/content/431960/12/project.json", `{"title":"Ant","type":"scene","preview":"../../secret.png"}`)
	put("workshop/content/431960/13/project.json", `broken`)
	put("workshop/content/431960/14/readme.txt", ``)
	put("common/wallpaper_engine/projects/defaultprojects/beach/project.json", `{"type":"scene","preview":"p.jpg"}`)
	l := Scan(filepath.Join(lib, "common", "wallpaper_engine", "wallpaper64.exe"))
	if len(l) != 3 || l[0].Title != "Ant" || l[1].Title != "beach" || l[2].Title != "Zebra" || l[2].Kind != "video" {
		t.Fatalf("%+v", l)
	}
	if l[0].preview != "" {
		t.Fatal("a preview outside the wallpaper's own folder must be ignored")
	}
	if l[2].preview != filepath.Join(lib, "workshop", "content", "431960", "11", "preview.gif") {
		t.Fatal(l[2].preview)
	}
}

func TestRefusals(t *testing.T) {
	s := &Service{Get: func(any) bool { return false }, Set: func(any) error { t.Error("nothing may be saved"); return nil }}
	exe := filepath.Join(t.TempDir(), "a.exe")
	os.WriteFile(exe, nil, 0o644)
	for _, p := range []string{exe, "x.jpg", filepath.Join(t.TempDir(), "gone.jpg")} {
		if s.Picture(p) == nil {
			t.Errorf("%s must be refused", p)
		}
	}
	if s.Command("closeWallpaper; x") == nil || s.Reset() == nil {
		t.Error("unknown commands and empty resets must be refused")
	}
}

func TestSelected(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"?installdirectory":"x","version":6,"Ann":{"general":{"wallpaperconfig":{"layout":null,"selectedwallpapers":{"Monitor0":{"file":"X:/a/scene.pkg"},"Monitor1":{"file":""}}}}},"bob":{"general":{}}}`), 0o644)
	if m := Selected(filepath.Join(dir, "w.exe"), "ann"); len(m) != 1 || m[0] != "X:/a/scene.pkg" {
		t.Fatal(m)
	}
	if len(Selected(filepath.Join(dir, "w.exe"), "bob")) != 0 || len(Selected(filepath.Join(dir, "none", "w.exe"), "ann")) != 0 {
		t.Fatal("nothing chosen must give nothing")
	}
}
