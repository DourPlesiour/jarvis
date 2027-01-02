// Package power turns the computer off, restarts it, puts it to sleep and
// wakes it up, now or on a schedule. Everything that closes your work starts
// with a countdown you can cancel, and a missed time is skipped: the computer
// never shuts down just because it was off when it should have.
package power

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Labels of the actions, as used in messages.
var Labels = map[string]string{"shutdown": "Shut down", "restart": "Restart", "sleep": "Sleep", "hibernate": "Hibernate", "lock": "Lock",
	"signout": "Sign out", "screenoff": "Turn off the screen", "wake": "Wake up", "bios": "Restart into BIOS"}

// counted actions interrupt your work, so they are announced first.
var counted = map[string]bool{"shutdown": true, "restart": true, "sleep": true, "hibernate": true, "signout": true}

// Warn is how long the countdown lasts.
const Warn = 60 * time.Second

// Schedule is one planned action.
type Schedule struct {
	ID      int64  `json:"id"`
	Action  string `json:"action"`
	Repeat  string `json:"repeat"` // once | weekly
	At      string `json:"at"`     // once: RFC 3339
	Time    string `json:"time"`   // weekly: 23:30
	Days    []int  `json:"days"`   // weekly: 0 = Sunday
	Enabled bool   `json:"enabled"`
	Force   bool   `json:"force"` // close apps even with unsaved work
	Result  string `json:"result,omitempty"`
	Next    string `json:"next,omitempty"`
}

// Pending is a countdown on screen.
type Pending struct {
	ID          int64  `json:"id"`
	Action      string `json:"action"`
	Label       string `json:"label"`
	SecondsLeft int    `json:"secondsLeft"`
	Force       bool   `json:"force"`
	at          time.Time
}

// Service keeps the schedules.
type Service struct {
	Load   func() []Schedule
	Save   func([]Schedule) error
	Do     func(action string, force bool) error
	Wake   func(time.Time) error
	Awake  func()
	Notify func(title, msg string)
	Show   func() // bring the countdown to the front
	Logf   func(string, ...any)

	mu      sync.Mutex
	list    []Schedule
	last    time.Time
	handled map[int64]time.Time // the occurrence already announced, done or cancelled
	pending *Pending
	armed   time.Time
	wakeErr string
}

// Reload reads the saved schedules (at start and after a restore).
func (s *Service) Reload() {
	l := s.Load()
	s.mu.Lock()
	s.list, s.pending, s.handled, s.last = l, nil, map[int64]time.Time{}, time.Time{}
	s.mu.Unlock()
}

// next is the first occurrence at or after t.
func next(x Schedule, t time.Time) (time.Time, bool) {
	if x.Repeat == "once" {
		at, err := time.Parse(time.RFC3339, x.At)
		return at, err == nil && !at.Before(t)
	}
	hm, err := time.Parse("15:04", x.Time)
	if err != nil {
		return time.Time{}, false
	}
	for i := 0; i <= 7; i++ {
		d := t.AddDate(0, 0, i)
		at := time.Date(d.Year(), d.Month(), d.Day(), hm.Hour(), hm.Minute(), 0, 0, t.Location())
		if at.Before(t) {
			continue
		}
		for _, w := range x.Days {
			if int(at.Weekday()) == w {
				return at, true
			}
		}
	}
	return time.Time{}, false
}

func check(x *Schedule, now time.Time) error {
	if Labels[x.Action] == "" || x.Action == "bios" {
		return errors.New("choose what should happen")
	}
	switch x.Repeat {
	case "once":
		at, err := time.Parse(time.RFC3339, x.At)
		if err != nil {
			return errors.New("choose a day and time")
		}
		if x.Enabled && at.Before(now.Add(10*time.Second)) {
			return errors.New("that time has passed. Choose a later one")
		}
		x.Time, x.Days = "", nil
	case "weekly":
		if _, err := time.Parse("15:04", x.Time); err != nil {
			return errors.New("choose a time")
		}
		if len(x.Days) == 0 {
			return errors.New("choose at least one day")
		}
		for _, d := range x.Days {
			if d < 0 || d > 6 {
				return errors.New("choose the days again")
			}
		}
		x.At = ""
	default:
		return errors.New("choose once or every week")
	}
	return nil
}

// Put adds or changes a schedule.
func (s *Service) Put(x Schedule) error {
	now := time.Now()
	if err := check(&x, now); err != nil {
		return err
	}
	x.Result, x.Next = "", ""
	s.mu.Lock()
	defer s.mu.Unlock()
	l := append([]Schedule(nil), s.list...)
	found := x.ID == 0
	if found {
		if len(l) >= 50 {
			return errors.New("50 schedules is the limit. Delete one first")
		}
		for _, y := range l {
			x.ID = max(x.ID, y.ID)
		}
		x.ID++
		l = append(l, x)
	} else {
		for i := range l {
			if l[i].ID == x.ID {
				l[i], found = x, true
			}
		}
	}
	if !found {
		return errors.New("that schedule was deleted")
	}
	if err := s.Save(l); err != nil {
		return err
	}
	s.list = l
	delete(s.handled, x.ID)
	if s.pending != nil && s.pending.ID == x.ID {
		s.pending = nil
	}
	s.arm(now)
	return nil
}

// Delete removes a schedule.
func (s *Service) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l []Schedule
	for _, y := range s.list {
		if y.ID != id {
			l = append(l, y)
		}
	}
	if err := s.Save(l); err != nil {
		return err
	}
	s.list = l
	if s.pending != nil && s.pending.ID == id {
		s.pending = nil
	}
	s.arm(time.Now())
	return nil
}

// List returns the schedules with their next time.
func (s *Service) List() []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Schedule{}, s.list...)
	for i := range out {
		if at, ok := next(out[i], time.Now()); ok && out[i].Enabled {
			if h := s.handled[out[i].ID]; h.Equal(at) { // cancelled: the one after
				if at, ok = next(out[i], at.Add(time.Second)); !ok {
					continue
				}
			}
			out[i].Next = at.Format(time.RFC3339)
		}
	}
	return out
}

// WakeError says why the computer can't wake itself, if so.
func (s *Service) WakeError() string { s.mu.Lock(); defer s.mu.Unlock(); return s.wakeErr }

// arm sets the wake-up timer to the earliest wake time. The caller holds the lock.
func (s *Service) arm(now time.Time) {
	var first time.Time
	for _, x := range s.list {
		if x.Enabled && x.Action == "wake" {
			if at, ok := next(x, now); ok && (first.IsZero() || at.Before(first)) {
				first = at
			}
		}
	}
	if first.Equal(s.armed) || s.Wake == nil {
		return
	}
	s.armed, s.wakeErr = first, ""
	if err := s.Wake(first); err != nil {
		s.wakeErr = err.Error()
	}
}

// close marks a one-time schedule as finished. The caller holds the lock.
func (s *Service) close(i int, result string) {
	s.list[i].Result = result
	if s.list[i].Repeat == "once" {
		s.list[i].Enabled = false
	}
	s.Save(s.list)
}

// Step runs about once a second.
func (s *Service) Step(now time.Time) {
	var after []func()
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		for _, f := range after {
			f()
		}
	}()
	prev := s.last
	s.last = now
	if prev.IsZero() {
		prev = now
	}
	// the computer slept, or its clock was changed
	gap := now.Sub(prev) > 30*time.Second || now.Before(prev)
	if gap {
		s.pending = nil
	}
	if p := s.pending; p != nil && !now.Before(p.at) {
		s.pending = nil
		after = append(after, s.run(p.ID, p.Action, p.Force))
	}
	for i, x := range s.list {
		if !x.Enabled {
			continue
		}
		from := prev
		if gap && now.Before(prev) {
			from = now
		}
		if x.Action == "wake" {
			from = from.Add(time.Nanosecond) // (prev, now]
		}
		at, ok := next(x, from)
		if !ok {
			if x.Repeat == "once" && !s.handled[x.ID].Equal(mustTime(x.At)) {
				s.close(i, "missed")
			}
			continue
		}
		if s.handled[x.ID].Equal(at) {
			continue
		}
		left := at.Sub(now)
		if counted[x.Action] {
			if left <= 0 { // the countdown never ran: too late
				s.handled[x.ID] = at
				s.close(i, "missed")
				continue
			}
			if left > Warn || s.pending != nil {
				continue
			}
			s.handled[x.ID] = at
			s.close(i, "done")
			if left < 15*time.Second {
				at = now.Add(15 * time.Second)
			}
			s.announce(x.ID, x.Action, x.Force, at, now, &after)
			continue
		}
		if left > 0 {
			continue
		}
		s.handled[x.ID] = at
		if x.Action != "wake" && gap {
			s.close(i, "missed")
			continue
		}
		s.close(i, "done")
		if x.Action == "wake" {
			after = append(after, func() {
				if s.Awake != nil {
					s.Awake()
				}
				s.Notify("Good to see you", "Jarvis woke the computer as planned.")
			})
			continue
		}
		after = append(after, s.run(x.ID, x.Action, x.Force))
	}
	s.arm(now)
}

func mustTime(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }

func (s *Service) announce(id int64, action string, force bool, at, now time.Time, after *[]func()) {
	s.pending = &Pending{ID: id, Action: action, Label: Labels[action], Force: force, at: at}
	secs := int(at.Sub(now).Round(time.Second).Seconds())
	*after = append(*after, func() {
		s.Notify(fmt.Sprintf("%s in %d seconds", Labels[action], secs), "Save your work. To stop it, open Jarvis and press Cancel.")
		if s.Show != nil {
			s.Show()
		}
	})
}

func (s *Service) run(id int64, action string, force bool) func() {
	return func() {
		if s.Logf != nil {
			s.Logf("power: %s (schedule %d, force %v)", action, id, force)
		}
		if err := s.Do(action, force); err != nil {
			s.Notify(Labels[action]+" didn't work", err.Error())
		}
	}
}

// Now does something at once; the caller has already asked the user.
func (s *Service) Now(action string, force bool) error {
	if Labels[action] == "" || action == "wake" {
		return errors.New("unknown power action")
	}
	if s.Logf != nil {
		s.Logf("power: %s now (force %v)", action, force)
	}
	return s.Do(action, force)
}

// Pending returns the countdown, or nil.
func (s *Service) Pending() *Pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return nil
	}
	p := *s.pending
	p.SecondsLeft = max(0, int(time.Until(p.at).Round(time.Second).Seconds()))
	return &p
}

// Cancel stops the countdown. A weekly schedule runs again next time.
func (s *Service) Cancel() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return false
	}
	for i := range s.list {
		if s.list[i].ID == s.pending.ID {
			s.close(i, "cancelled")
		}
	}
	s.pending = nil
	return true
}

// Snooze moves the countdown to later.
func (s *Service) Snooze(d time.Duration) bool {
	p := s.Pending()
	if p == nil || !s.Cancel() {
		return false
	}
	return s.Put(Schedule{Action: p.Action, Force: p.Force, Repeat: "once", At: time.Now().Add(d).Format(time.RFC3339), Enabled: true}) == nil
}
