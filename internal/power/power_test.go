package power

import (
	"testing"
	"time"
)

type rig struct {
	s     *Service
	done  []string
	wakes []time.Time
	saved []Schedule
}

func newRig(list ...Schedule) *rig {
	r := &rig{}
	r.s = &Service{Load: func() []Schedule { return list }, Save: func(l []Schedule) error { r.saved = append([]Schedule(nil), l...); return nil },
		Do:   func(a string, f bool) error { r.done = append(r.done, a); return nil },
		Wake: func(t time.Time) error { r.wakes = append(r.wakes, t); return nil }, Notify: func(a, b string) {}}
	r.s.Reload()
	return r
}

func (r *rig) play(from time.Time, secs int) time.Time {
	for i := 0; i <= secs; i++ {
		r.s.Step(from.Add(time.Duration(i) * time.Second))
	}
	return from.Add(time.Duration(secs) * time.Second)
}

var day = time.Date(2027, 1, 4, 23, 0, 0, 0, time.Local) // a Monday

func weekly(a string) Schedule {
	return Schedule{ID: 1, Action: a, Repeat: "weekly", Time: "23:00", Days: []int{1}, Enabled: true}
}

func TestCountdownThenShutdownOnce(t *testing.T) {
	r := newRig(weekly("shutdown"))
	at := r.play(day.Add(-2*time.Minute), 59)
	if r.s.Pending() != nil {
		t.Fatal("too early")
	}
	at = r.play(at.Add(time.Second), 5)
	if r.s.Pending() == nil || len(r.done) != 0 {
		t.Fatal("the countdown must show before anything happens")
	}
	r.play(at.Add(time.Second), 300)
	if len(r.done) != 1 || r.done[0] != "shutdown" {
		t.Fatalf("%v", r.done)
	}
}

func TestCancel(t *testing.T) {
	r := newRig(weekly("restart"))
	at := r.play(day.Add(-70*time.Second), 20)
	if !r.s.Cancel() {
		t.Fatal("nothing to cancel")
	}
	r.play(at.Add(time.Second), 300)
	if len(r.done) != 0 || r.saved[0].Result != "cancelled" || !r.saved[0].Enabled {
		t.Fatalf("%v %+v", r.done, r.saved)
	}
	r.play(day.AddDate(0, 0, 7).Add(-70*time.Second), 100)
	if len(r.done) != 1 {
		t.Fatal("next week it must run again")
	}
}

func TestNeverLate(t *testing.T) {
	// Jarvis starts just after the time
	r := newRig(weekly("shutdown"))
	r.play(day.Add(3*time.Second), 120)
	// the computer sleeps through the time, or through the countdown
	q := newRig(weekly("shutdown"))
	q.play(day.Add(-time.Hour), 5)
	q.play(day.Add(20*time.Second), 120)
	c := newRig(weekly("shutdown"))
	c.play(day.Add(-70*time.Second), 20)
	c.play(day.Add(time.Hour), 120)
	if len(r.done)+len(q.done)+len(c.done) != 0 {
		t.Fatalf("a missed shutdown must be skipped: %v %v %v", r.done, q.done, c.done)
	}
	once := newRig(Schedule{ID: 4, Action: "shutdown", Repeat: "once", At: day.Format(time.RFC3339), Enabled: true})
	once.play(day.Add(time.Hour), 5)
	if len(once.done) != 0 || once.saved[0].Enabled || once.saved[0].Result != "missed" {
		t.Fatalf("%+v", once.saved)
	}
}

func TestOnceEnds(t *testing.T) {
	r := newRig(Schedule{ID: 4, Action: "lock", Repeat: "once", At: day.Format(time.RFC3339), Enabled: true})
	r.play(day.Add(-5*time.Second), 60)
	if len(r.done) != 1 || r.saved[0].Enabled || r.saved[0].Result != "done" {
		t.Fatalf("%v %+v", r.done, r.saved)
	}
	c := newRig(Schedule{ID: 4, Action: "sleep", Repeat: "once", At: day.Format(time.RFC3339), Enabled: true})
	c.play(day.Add(-70*time.Second), 200)
	if len(c.done) != 1 || c.saved[0].Result != "done" {
		t.Fatalf("%v %+v", c.done, c.saved)
	}
}

func TestWake(t *testing.T) {
	r := newRig(weekly("wake"))
	r.play(day.Add(-8*time.Hour), 2)
	if len(r.wakes) != 1 || !r.wakes[0].Equal(day) {
		t.Fatalf("%v", r.wakes)
	}
	woke := false
	r.s.Awake = func() { woke = true }
	r.play(day.Add(4*time.Second), 3) // resumes from sleep a little after
	if !woke || len(r.wakes) != 2 || !r.wakes[1].Equal(day.AddDate(0, 0, 7)) {
		t.Fatalf("%v %v", woke, r.wakes)
	}
}

func TestChecks(t *testing.T) {
	r := newRig()
	for _, x := range []Schedule{{Action: "format", Repeat: "weekly", Time: "10:00", Days: []int{1}}, {Action: "sleep", Repeat: "weekly", Time: "25:00", Days: []int{1}},
		{Action: "sleep", Repeat: "weekly", Time: "10:00"}, {Action: "sleep", Repeat: "once", At: "2020-01-01T00:00:00Z", Enabled: true}} {
		if r.s.Put(x) == nil {
			t.Errorf("%+v must be refused", x)
		}
	}
	if err := r.s.Put(Schedule{Action: "sleep", Repeat: "weekly", Time: "10:00", Days: []int{1, 2}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if l := r.s.List(); len(l) != 1 || l[0].Next == "" {
		t.Fatalf("%+v", l)
	}
}
