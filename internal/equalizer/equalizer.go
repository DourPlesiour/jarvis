// Package equalizer turns bass, treble and ten bands into settings for
// Equalizer APO, the free program that applies them to everything you hear.
// Windows has no equalizer of its own that other apps may set.
package equalizer

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Freqs are the centres of the ten bands, in Hz.
var Freqs = [10]float64{31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}

// Profile is the sound of one device.
type Profile struct {
	On     bool        `json:"on"`
	Name   string      `json:"name"` // device name, for the settings file
	Preset string      `json:"preset"`
	Bass   float64     `json:"bass"`   // dB, -12…12
	Treble float64     `json:"treble"` // dB, -12…12
	Bands  [10]float64 `json:"bands"`  // dB, -12…12
}

// Preset is a ready-made sound.
type Preset struct {
	ID    string      `json:"id"`
	Label string      `json:"label"`
	Bands [10]float64 `json:"bands"`
}

// Presets to start from.
var Presets = []Preset{
	{"flat", "Flat", [10]float64{}},
	{"bass", "More bass", [10]float64{6, 5, 4, 2, 0, 0, 0, 0, 0, 0}},
	{"voice", "Clear voice", [10]float64{-4, -3, -1, 0, 2, 4, 4, 3, 1, 0}},
	{"music", "Music", [10]float64{4, 3, 1, 0, -1, 0, 1, 2, 3, 3}},
	{"film", "Films", [10]float64{5, 4, 2, 0, 0, 1, 2, 3, 2, 1}},
	{"game", "Games", [10]float64{2, 2, 0, -1, 0, 1, 3, 5, 4, 2}},
	{"night", "Night", [10]float64{-6, -5, -3, 0, 1, 2, 2, 0, -2, -3}},
}

const (
	limit    = 12.0
	bandQ    = 1.41
	shelfQ   = 0.71
	bassHz   = 105.0
	trebleHz = 8000.0
	rate     = 48000.0
)

func clampDB(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(max(-limit, min(limit, v))*10) / 10
}

// Clean keeps every value in range.
func (p Profile) Clean() Profile {
	p.Bass, p.Treble = clampDB(p.Bass), clampDB(p.Treble)
	for i := range p.Bands {
		p.Bands[i] = clampDB(p.Bands[i])
	}
	return p
}

type filter struct {
	kind     string // PK | LSC | HSC
	hz, gain float64
	q        float64
}

func (p Profile) filters() []filter {
	var out []filter
	if p.Bass != 0 {
		out = append(out, filter{"LSC", bassHz, p.Bass, shelfQ})
	}
	if p.Treble != 0 {
		out = append(out, filter{"HSC", trebleHz, p.Treble, shelfQ})
	}
	for i, g := range p.Bands {
		if g != 0 {
			out = append(out, filter{"PK", Freqs[i], g, bandQ})
		}
	}
	return out
}

// response is the filter's gain in dB at a frequency (RBJ cookbook).
func (f filter) response(hz float64) float64 {
	a := math.Pow(10, f.gain/40)
	w0 := 2 * math.Pi * f.hz / rate
	cw, alpha := math.Cos(w0), math.Sin(w0)/(2*f.q)
	var b0, b1, b2, a0, a1, a2 float64
	s := 2 * math.Sqrt(a) * alpha
	switch f.kind {
	case "PK":
		b0, b1, b2 = 1+alpha*a, -2*cw, 1-alpha*a
		a0, a1, a2 = 1+alpha/a, -2*cw, 1-alpha/a
	case "LSC":
		b0, b1, b2 = a*((a+1)-(a-1)*cw+s), 2*a*((a-1)-(a+1)*cw), a*((a+1)-(a-1)*cw-s)
		a0, a1, a2 = (a+1)+(a-1)*cw+s, -2*((a-1)+(a+1)*cw), (a+1)+(a-1)*cw-s
	default:
		b0, b1, b2 = a*((a+1)+(a-1)*cw+s), -2*a*((a-1)+(a+1)*cw), a*((a+1)+(a-1)*cw-s)
		a0, a1, a2 = (a+1)-(a-1)*cw+s, 2*((a-1)-(a+1)*cw), (a+1)-(a-1)*cw-s
	}
	w := 2 * math.Pi * hz / rate
	mag := func(c0, c1, c2 float64) float64 {
		re := c0 + c1*math.Cos(w) + c2*math.Cos(2*w)
		im := c1*math.Sin(w) + c2*math.Sin(2*w)
		return re*re + im*im
	}
	return 10 * math.Log10(mag(b0, b1, b2)/mag(a0, a1, a2))
}

// Curve is the sound change in dB at evenly spaced points from 20 Hz to 20 kHz.
func (p Profile) Curve(points int) []float64 {
	out, fs := make([]float64, points), p.Clean().filters()
	for i := range out {
		hz := 20 * math.Pow(1000, float64(i)/float64(points-1))
		for _, f := range fs {
			out[i] += f.response(hz)
		}
		out[i] = math.Round(out[i]*100) / 100
	}
	return out
}

// Preamp lowers everything just enough that boosted parts never distort.
func (p Profile) Preamp() float64 {
	top := 0.0
	for _, v := range p.Curve(200) {
		top = max(top, v)
	}
	return -math.Ceil(top*10) / 10
}

var guidR = regexp.MustCompile(`^\{[0-9a-fA-F-]{36}\}$`)

// Render writes the settings file for every device that has its sound changed.
func Render(profiles map[string]Profile) string {
	var b strings.Builder
	b.WriteString("# Written by Jarvis (Control > Sound). Changes made here are overwritten.\n")
	ids := make([]string, 0, len(profiles))
	for id := range profiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := profiles[id].Clean()
		fs := p.filters()
		if !p.On || len(fs) == 0 || !guidR.MatchString(id) {
			continue
		}
		fmt.Fprintf(&b, "\n# %s\nDevice: %s\n", strings.NewReplacer("\r", " ", "\n", " ").Replace(p.Name), id)
		if pre := p.Preamp(); pre != 0 {
			fmt.Fprintf(&b, "Preamp: %.1f dB\n", pre)
		}
		for _, f := range fs {
			fmt.Fprintf(&b, "Filter: ON %s Fc %.0f Hz Gain %.1f dB Q %.2f\n", f.kind, f.hz, f.gain, f.q)
		}
	}
	b.WriteString("\nDevice: all\n")
	return b.String()
}

const (
	ourFile = "jarvis.txt"
	include = "Include: jarvis.txt"
)

// Apply saves the settings where Equalizer APO reads them. It picks changes up
// by itself. config.txt only ever gains one line, and a copy is kept first.
func Apply(dir string, profiles map[string]Profile) error {
	if dir == "" {
		return errors.New("Equalizer APO isn't installed")
	}
	tmp := filepath.Join(dir, ourFile+".new")
	if err := os.WriteFile(tmp, []byte(Render(profiles)), 0o644); err != nil {
		return fmt.Errorf("couldn't write the equalizer settings: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, ourFile)); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("couldn't write the equalizer settings: %w", err)
	}
	main := filepath.Join(dir, "config.txt")
	old, err := os.ReadFile(main)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, l := range strings.Split(string(old), "\n") {
		if strings.EqualFold(strings.TrimSpace(l), include) {
			return nil
		}
	}
	if keep := filepath.Join(dir, "config.before-jarvis.txt"); len(old) > 0 {
		if _, err := os.Stat(keep); os.IsNotExist(err) {
			if err := os.WriteFile(keep, old, 0o644); err != nil {
				return err
			}
		}
	}
	text := strings.TrimRight(string(old), "\r\n")
	if text != "" {
		text += "\r\n"
	}
	return os.WriteFile(main, []byte(text+"Device: all\r\n"+include+"\r\n"), 0o644)
}
