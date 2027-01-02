// Package wallpaper changes the desktop picture, with Windows itself or with
// Wallpaper Engine when it is installed, and puts the old one back.
package wallpaper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"jarvis/internal/winx"
)

// Item is a wallpaper you can choose.
type Item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`   // scene | video | web | application | picture
	Engine  bool   `json:"engine"` // needs Wallpaper Engine
	file    string // what to open
	dir     string
	preview string
}

// Now is what one monitor shows.
type Now struct {
	Monitor int    `json:"monitor"`
	ID      string `json:"id"`
	Title   string `json:"title"`
}

// before is the desktop as it was when Jarvis first changed it.
type before struct {
	Engine  map[int]string    `json:"engine"`  // monitor → file
	Windows map[string]string `json:"windows"` // monitor → copy of the picture
}

// Service changes wallpapers.
type Service struct {
	Dir  string // where copies of old pictures are kept
	Root string // the Windows folder
	Get  func(any) bool
	Set  func(any) error

	mu sync.Mutex

	listMu sync.Mutex
	list   []Item
	listAt time.Time
}

// Running reports whether a program is running.
func Running(exe string) bool {
	l, _ := winx.Processes()
	for _, p := range l {
		if exe != "" && strings.EqualFold(p.Path, exe) {
			return true
		}
	}
	return false
}

// Scan reads Wallpaper Engine's library: what you subscribed to on Steam, your
// own projects and the ones it comes with.
func Scan(exe string) []Item {
	base := filepath.Dir(exe)
	var out []Item
	for _, root := range []string{filepath.Join(base, "..", "..", "workshop", "content", "431960"), filepath.Join(base, "projects", "myprojects"), filepath.Join(base, "projects", "defaultprojects")} {
		ents, _ := os.ReadDir(root)
		for _, e := range ents {
			dir := filepath.Join(filepath.Clean(root), e.Name())
			b, err := os.ReadFile(filepath.Join(dir, "project.json"))
			if err != nil {
				continue
			}
			var p struct{ Title, Type, File, Preview string }
			if json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &p) != nil || p.Type == "" {
				continue
			}
			it := Item{ID: "we-" + filepath.Base(root) + "-" + e.Name(), Title: strings.TrimSpace(p.Title), Kind: strings.ToLower(p.Type), Engine: true, dir: dir, file: filepath.Join(dir, "project.json")}
			if it.Title == "" {
				it.Title = e.Name()
			}
			if p.Preview != "" && filepath.IsLocal(p.Preview) {
				it.preview = filepath.Join(dir, p.Preview)
			}
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

func (s *Service) pictures() []Item {
	var out []Item
	root := filepath.Join(s.Root, "Web", "Wallpaper")
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".jpg") {
			rel, _ := filepath.Rel(root, p)
			out = append(out, Item{ID: "win-" + filepath.ToSlash(rel), Title: strings.TrimSuffix(d.Name(), filepath.Ext(p)), Kind: "picture", file: p, preview: p})
		}
		return nil
	})
	return out
}

// Items lists everything to choose from.
func (s *Service) Items() []Item {
	out := s.pictures()
	if exe := winx.WallpaperEngine(); exe != "" {
		out = append(Scan(exe), out...)
	}
	return out
}

func control(args ...string) (string, error) {
	exe := winx.WallpaperEngine()
	if exe == "" {
		return "", errors.New("Wallpaper Engine isn't installed")
	}
	if !Running(exe) {
		return "", errors.New("Wallpaper Engine isn't running. Start it first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, exe, append([]string{"-control"}, args...)...).Output()
	if ctx.Err() != nil {
		return "", errors.New("Wallpaper Engine is busy and didn't answer. Try again in a moment")
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) { // it also ends with other codes when all went well
		return "", fmt.Errorf("Wallpaper Engine didn't answer: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// Selected reads Wallpaper Engine's settings file: monitor → wallpaper. (Its
// getWallpaper command only answers in a console window.)
func Selected(exe, user string) map[int]string {
	out := map[int]string{}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "config.json"))
	if err != nil {
		return out
	}
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &all) != nil {
		return out
	}
	for name, raw := range all {
		if !strings.EqualFold(name, user) {
			continue
		}
		var c struct {
			General struct {
				Wallpaperconfig struct {
					Selectedwallpapers map[string]struct{ File string }
				}
			}
		}
		json.Unmarshal(raw, &c)
		for m, w := range c.General.Wallpaperconfig.Selectedwallpapers {
			if i, err := strconv.Atoi(strings.TrimPrefix(m, "Monitor")); err == nil && w.File != "" {
				out[i] = w.File
			}
		}
	}
	return out
}

func current() map[int]string { return Selected(winx.WallpaperEngine(), os.Getenv("USERNAME")) }

// Status describes the desktop now.
type Status struct {
	Installed bool  `json:"installed"`
	Running   bool  `json:"running"`
	Monitors  int   `json:"monitors"`
	Now       []Now `json:"now"`
	CanReset  bool  `json:"canReset"`
}

// Status reads what every monitor shows.
func (s *Service) Status() Status {
	exe := winx.WallpaperEngine()
	st := Status{Installed: exe != "", Running: Running(exe), Now: []Now{}}
	l, _ := winx.Desktops()
	st.Monitors = max(1, len(l))
	var b before
	st.CanReset = s.Get(&b) && (len(b.Engine) > 0 || len(b.Windows) > 0)
	if !st.Running {
		return st
	}
	items := Scan(exe)
	for i, f := range current() {
		n := Now{Monitor: i, Title: filepath.Base(f)}
		for _, x := range items {
			if strings.EqualFold(filepath.Dir(filepath.Clean(f)), x.dir) {
				n.ID, n.Title = x.ID, x.Title
			}
		}
		st.Now = append(st.Now, n)
	}
	sort.Slice(st.Now, func(i, j int) bool { return st.Now[i].Monitor < st.Now[j].Monitor })
	return st
}

// remember keeps the desktop as it is, once, before the first change.
func (s *Service) remember() error {
	var b before
	if s.Get(&b) && (len(b.Engine) > 0 || len(b.Windows) > 0) {
		return nil
	}
	l, err := winx.Desktops()
	if err != nil {
		return err
	}
	b = before{Engine: map[int]string{}, Windows: map[string]string{}}
	if Running(winx.WallpaperEngine()) {
		b.Engine = current()
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	for i, d := range l {
		if d.Picture == "" {
			continue
		}
		ext := filepath.Ext(d.Picture)
		if ext == "" {
			ext = ".jpg"
		}
		to := filepath.Join(s.Dir, fmt.Sprintf("before-%d%s", i+1, ext))
		if copyFile(d.Picture, to) == nil {
			b.Windows[d.Monitor] = to
		}
	}
	return s.Set(b)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Use shows an item. monitor is -1 for every monitor; pictures always go everywhere.
func (s *Service) Use(id string, monitor int) error {
	for _, x := range s.Items() {
		if x.ID != id {
			continue
		}
		if !x.Engine {
			return s.Picture(x.file)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.remember(); err != nil {
			return err
		}
		l, _ := winx.Desktops()
		var on []int
		for i := 0; i < max(1, len(l)); i++ {
			if monitor == -1 || monitor == i {
				on = append(on, i)
			}
		}
		return open(x, on)
	}
	return errors.New("that wallpaper isn't there any more")
}

// open shows a wallpaper and checks that Wallpaper Engine really took it.
func open(x Item, monitors []int) error {
	for try := 0; try < 2; try++ {
		for _, i := range monitors { // one by one: it drops a command that comes too soon
			if _, err := control("openWallpaper", "-file", x.file, "-monitor", strconv.Itoa(i)); err != nil {
				return err
			}
		}
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if monitors = missing(x.dir, monitors, current()); len(monitors) == 0 {
				return nil
			}
		}
	}
	return errors.New("Wallpaper Engine didn't change the wallpaper. Try it in Wallpaper Engine itself")
}

// missing lists the monitors that don't show a wallpaper from dir.
func missing(dir string, monitors []int, now map[int]string) []int {
	out := []int{}
	for _, i := range monitors {
		if f := strings.ToLower(filepath.Clean(now[i])); !strings.HasPrefix(f, strings.ToLower(filepath.Clean(dir))+string(filepath.Separator)) {
			out = append(out, i)
		}
	}
	return out
}

var kinds = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".bmp": true, ".webp": true, ".gif": true, ".tif": true, ".tiff": true, ".heic": true}

// Picture shows your own picture on every monitor.
func (s *Service) Picture(file string) error {
	if !filepath.IsAbs(file) || !kinds[strings.ToLower(filepath.Ext(file))] {
		return errors.New("choose a picture, such as a JPG or PNG file")
	}
	if _, err := os.Stat(file); err != nil {
		return errors.New("that picture isn't there any more")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.remember(); err != nil {
		return err
	}
	if err := winx.SetDesktop("", file); err != nil {
		return err
	}
	if Running(winx.WallpaperEngine()) { // it covers the Windows picture
		_, err := control("closeWallpaper")
		return err
	}
	return nil
}

// Reset puts back what was there before Jarvis' first change.
func (s *Service) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b before
	if !s.Get(&b) || len(b.Engine)+len(b.Windows) == 0 {
		return errors.New("there is nothing to put back")
	}
	if len(b.Engine) > 0 && !Running(winx.WallpaperEngine()) {
		return errors.New("Wallpaper Engine isn't running. Start it first")
	}
	l, err := winx.Desktops()
	if err != nil {
		return err
	}
	for _, d := range l {
		// leave a picture alone that Jarvis never changed
		if p := b.Windows[d.Monitor]; p != "" && !same(p, d.Picture) {
			if err := winx.SetDesktop(d.Monitor, p); err != nil {
				return err
			}
		}
	}
	if Running(winx.WallpaperEngine()) {
		for i := 0; i < len(l); i++ {
			args := []string{"closeWallpaper", "-monitor", strconv.Itoa(i)}
			if f := b.Engine[i]; f != "" {
				args = []string{"openWallpaper", "-file", filepath.FromSlash(f), "-monitor", strconv.Itoa(i)}
			}
			if _, err := control(args...); err != nil {
				return err
			}
		}
	}
	return s.Set(before{})
}

// same compares two files by content.
func same(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

var commands = map[string]bool{"pause": true, "play": true, "mute": true, "unmute": true, "nextWallpaper": true, "hideIcons": true, "showIcons": true}

// Command sends one of Wallpaper Engine's own commands.
func (s *Service) Command(c string) error {
	if c == "start" {
		if exe := winx.WallpaperEngine(); exe != "" {
			return winx.ShellOpen(exe, "", filepath.Dir(exe))
		}
		return errors.New("Wallpaper Engine isn't installed")
	}
	if !commands[c] {
		return errors.New("unknown command")
	}
	if c == "nextWallpaper" {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.remember(); err != nil {
			return err
		}
	}
	_, err := control(c)
	return err
}
