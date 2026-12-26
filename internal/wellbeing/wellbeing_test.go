package wellbeing

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/store"
)

type rig struct {
	s             *Service
	b             config.Breaks
	now           time.Time
	idle          time.Duration
	busy          string
	shown, hidden int
	said          []string
	locked        int
}

func newRig(t *testing.T) *rig {
	db, err := store.Open(filepath.Join(t.TempDir(), "j.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &rig{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.Local), b: config.DefaultBreaks()}
	r.s = New(db, func() config.Breaks { return r.b }, nil)
	r.s.Idle = func() time.Duration { return r.idle }
	r.s.Busy = func(bool) string { return r.busy }
	r.s.Show = func(Break) { r.shown++ }
	r.s.Hide = func() { r.hidden++ }
	r.s.Lock = func() error { r.locked++; return nil }
	r.s.Notify = func(a, _ string) { r.said = append(r.said, a) }
	r.s.Step(r.now)
	return r
}

func (r *rig) run(d time.Duration) {
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(time.Second)
		r.s.Step(r.now)
	}
}

func TestBreakEveryTwentyMinutes(t *testing.T) {
	r := newRig(t)
	r.run(19*time.Minute + 45*time.Second)
	if r.shown != 0 || len(r.said) != 0 {
		t.Fatal("too early", r.shown, r.said)
	}
	r.run(16 * time.Second)
	if r.shown != 1 || len(r.said) != 1 {
		t.Fatal("no warning or break", r.shown, r.said)
	}
	r.run(28 * time.Second)
	if r.hidden != 0 {
		t.Fatal("ended early")
	}
	r.run(3 * time.Second)
	if r.hidden != 1 || r.s.Current() != nil {
		t.Fatal("the screen must come back by itself")
	}
	r.run(20*time.Minute + 5*time.Second)
	if r.shown != 2 {
		t.Fatal("next break", r.shown)
	}
	var taken int
	r.s.DB.QueryRow(`SELECT taken FROM break_log`).Scan(&taken)
	if taken != 1 {
		t.Fatal("taken", taken)
	}
}

func TestSkipOnlyWhenAllowed(t *testing.T) {
	r := newRig(t)
	r.b.AllowSkip = false
	r.run(20*time.Minute + time.Second)
	if r.s.Skip() || r.s.Current() == nil {
		t.Fatal("skipped although not allowed")
	}
	r.run(40 * time.Second)
	r.b.AllowSkip = true
	r.run(20*time.Minute + time.Second)
	if !r.s.Skip() || r.hidden != 2 {
		t.Fatal("skip")
	}
}

func TestAwayCallsPauseAndSleep(t *testing.T) {
	r := newRig(t)
	r.run(19 * time.Minute)
	r.idle = 3 * time.Minute
	r.run(time.Second)
	r.idle = 0
	r.run(19 * time.Minute)
	if r.shown != 0 {
		t.Fatal("being away counts as a break")
	}
	r.busy = "a full-screen app is open"
	r.run(10 * time.Minute)
	if r.shown != 0 || r.s.Status().Waiting == "" {
		t.Fatal("must wait while busy")
	}
	r.busy = ""
	r.run(5 * time.Second)
	if r.shown != 0 || len(r.said) != 1 {
		t.Fatal("a held-back break still warns first", r.shown, r.said)
	}
	r.run(8 * time.Second)
	if r.shown != 1 {
		t.Fatal("held-back break")
	}
	r.run(time.Minute)
	r.now = r.now.Add(8 * time.Hour) // sleep
	r.s.Step(r.now)
	r.run(10 * time.Minute)
	if r.shown != 1 {
		t.Fatal("after sleep the timer starts again")
	}
	r.b.Enabled = false
	r.run(time.Hour)
	if r.shown != 1 {
		t.Fatal("switched off")
	}
}

func TestStylesAndReminders(t *testing.T) {
	r := newRig(t)
	r.b.Style, r.b.WaterMin, r.b.WindDown = "lock", 30, "10:45"
	r.run(46 * time.Minute)
	if r.locked != 2 || r.shown != 0 {
		t.Fatal("lock", r.locked, r.shown)
	}
	all := strings.Join(r.said, "|")
	if strings.Count(all, "water") != 1 || strings.Count(all, "wind down") != 1 {
		t.Fatal(all)
	}
	r.b.Style = "notify"
	r.run(21 * time.Minute)
	if r.shown != 0 || !strings.Contains(strings.Join(r.said, "|"), "rest your eyes") {
		t.Fatal(r.said)
	}
}
