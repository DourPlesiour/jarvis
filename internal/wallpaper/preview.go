package wallpaper

import (
	"bufio"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	_ "image/gif" // Decode reads only the first frame, which is what a still needs
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const previewWidth = 360

// at most two pictures are made at a time, so the computer stays responsive
var making = make(chan struct{}, 2)

// Preview returns a small still picture of an item. Wallpaper Engine's own
// previews are animations of a megabyte each, too heavy to show by the dozen.
func (s *Service) Preview(id string) (string, error) {
	from := ""
	for _, x := range s.known() {
		if x.ID == id {
			from = x.preview
		}
	}
	if from == "" {
		return "", errors.New("no picture")
	}
	fi, err := os.Stat(from)
	if err != nil {
		return "", err
	}
	if fi.Size() < 400<<10 && !strings.EqualFold(filepath.Ext(from), ".gif") {
		return from, nil // small and still already
	}
	h := fnv.New64a()
	fmt.Fprint(h, from, fi.Size(), fi.ModTime().UnixNano())
	to := filepath.Join(s.Dir, "previews", fmt.Sprintf("%x.jpg", h.Sum64()))
	if _, err := os.Stat(to); err == nil {
		return to, nil
	}
	making <- struct{}{}
	defer func() { <-making }()
	if err := shrink(from, to); err != nil {
		return "", err
	}
	return to, nil
}

// known is the list of items, read again at most every half minute.
func (s *Service) known() []Item {
	s.listMu.Lock()
	defer s.listMu.Unlock()
	if s.list == nil || time.Since(s.listAt) > 30*time.Second {
		s.list, s.listAt = s.Items(), time.Now()
	}
	return s.list
}

func shrink(from, to string) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil {
		return err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > 100e6 {
		return errors.New("the picture is too large")
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = jpeg.Encode(tmp, smaller(img, previewWidth), &jpeg.Options{Quality: 82})
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), to)
}

// smaller averages up to 4 by 4 points for every new one.
func smaller(img image.Image, width int) image.Image {
	b := img.Bounds()
	w := min(width, b.Dx())
	h := max(1, b.Dy()*w/b.Dx())
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl uint32
			for i := 0; i < 16; i++ {
				cr, cg, cb, _ := img.At(b.Min.X+(x*4+i%4)*b.Dx()/(w*4), b.Min.Y+(y*4+i/4)*b.Dy()/(h*4)).RGBA()
				r, g, bl = r+cr, g+cg, bl+cb
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r >> 12), uint8(g >> 12), uint8(bl >> 12), 255})
		}
	}
	return out
}
