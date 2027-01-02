package equalizer

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const id = "{11111111-2222-3333-4444-555555555555}"

func TestResponseAndPreamp(t *testing.T) {
	p := Profile{On: true}
	p.Bands[5] = 6
	if v := p.filters()[0].response(1000); math.Abs(v-6) > 0.01 {
		t.Fatalf("a 6 dB band must give 6 dB at its centre, got %v", v)
	}
	if v := (filter{"LSC", 105, 8, 0.71}).response(20); math.Abs(v-8) > 0.3 {
		t.Fatalf("bass shelf at 20 Hz: %v", v)
	}
	if v := (filter{"HSC", 8000, 8, 0.71}).response(50); math.Abs(v) > 0.1 {
		t.Fatalf("treble must leave bass alone: %v", v)
	}
	p.Bass = 12
	top := 0.0
	for _, v := range p.Curve(500) {
		top = max(top, v)
	}
	if p.Preamp() > -top+0.05 {
		t.Fatalf("preamp %v doesn't cover a peak of %v", p.Preamp(), top)
	}
	if (Profile{Bass: -6}).Preamp() != 0 {
		t.Fatal("cuts need no preamp")
	}
}

func TestRender(t *testing.T) {
	out := Render(map[string]Profile{
		id:                                       {On: true, Name: "Head\nFilter: evil", Bass: 99},
		"{bad} Device":                           {On: true, Bass: 3},
		"{11111111-2222-3333-4444-666666666666}": {On: false, Bass: 3},
	})
	if !strings.Contains(out, "Device: "+id+"\n") || !strings.Contains(out, "Filter: ON LSC Fc 105 Hz Gain 12.0 dB Q 0.71") {
		t.Fatal(out)
	}
	if strings.Count(out, "Device:") != 2 || strings.Contains(out, "\nFilter: evil") {
		t.Fatalf("only valid, switched-on devices may appear:\n%s", out)
	}
}

func TestApplyKeepsTheUsersSettings(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "config.txt")
	os.WriteFile(main, []byte("Preamp: -3 dB\r\n"), 0o644)
	for i := 0; i < 2; i++ {
		if err := Apply(dir, map[string]Profile{id: {On: true, Bass: 4}}); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(main)
	if !strings.HasPrefix(string(b), "Preamp: -3 dB") || strings.Count(string(b), include) != 1 {
		t.Fatalf("%q", b)
	}
	if k, _ := os.ReadFile(filepath.Join(dir, "config.before-jarvis.txt")); string(k) != "Preamp: -3 dB\r\n" {
		t.Fatalf("%q", k)
	}
}
