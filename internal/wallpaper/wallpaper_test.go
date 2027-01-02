package wallpaper

import (
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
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

func TestShrink(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.gif"), filepath.Join(dir, "p", "a.jpg")
	frame := func(c color.Color) *image.Paletted {
		p := image.NewPaletted(image.Rect(0, 0, 800, 400), color.Palette{c})
		return p
	}
	f, _ := os.Create(from)
	gif.EncodeAll(f, &gif.GIF{Image: []*image.Paletted{frame(color.RGBA{200, 0, 0, 255}), frame(color.RGBA{0, 0, 200, 255})}, Delay: []int{5, 5}})
	f.Close()
	if err := shrink(from, to); err != nil {
		t.Fatal(err)
	}
	r, _ := os.Open(to)
	defer r.Close()
	img, err := jpeg.Decode(r)
	if err != nil || img.Bounds().Dx() != 360 || img.Bounds().Dy() != 180 {
		t.Fatal(err, img.Bounds())
	}
	if r, _, b, _ := img.At(100, 100).RGBA(); r < 0xb000 || b > 0x2000 {
		t.Fatal("the still must be the first frame")
	}
	os.WriteFile(from, []byte("no picture"), 0o644)
	if shrink(from, to) == nil {
		t.Fatal("a broken picture must be refused")
	}
}

func TestMissing(t *testing.T) {
	dir := filepath.Join("X", "lib", "11")
	now := map[int]string{0: "X/lib/11/scene.pkg", 1: "X/lib/112/scene.pkg"}
	if m := missing(dir, []int{0, 1, 2}, now); len(m) != 2 || m[0] != 1 || m[1] != 2 {
		t.Fatal(m)
	}
}
