// Package wellbeing runs the eye break (every 20 minutes, look away for 30
// seconds) and small reminders: water, stretching and winding down.
package wellbeing

import (
	"fmt"
	"sync"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/store"
)

// Break is a break on screen now.
type Break struct {
	Kind    string    `json:"kind"`
	Seconds int       `json:"seconds"`
	Started time.Time `json:"started"`
	Until   time.Time `json:"until"`
	CanSkip bool      `json:"canSkip"`
}

// Status is shown in the interface.
type Status struct {
	Enabled     bool   `json:"enabled"`
	NextIn      int    `json:"nextIn"` // seconds of screen time left; 0 = now
	EveryMin    int    `json:"everyMin"`
	Active      *Break `json:"active,omitempty"`
	SecondsLeft int    `json:"secondsLeft"`
	PausedUntil string `json:"pausedUntil,omitempty"`
	Waiting     string `json:"waiting,omitempty"` // why a due break is held back
	Native      bool   `json:"native"`            // the window host covers the screens
	TakenToday  int    `json:"takenToday"`
	SkipToday   int    `json:"skippedToday"`
	Week        []Day  `json:"week"`
}

// Day counts eye breaks on a date.
type Day struct {
	Day     string `json:"day"`
	Taken   int    `json:"taken"`
	Skipped int    `json:"skipped"`
}

// Service decides when a break is due. It never touches the screen itself:
// the window host supplies Show, Hide and Lock.
type Service struct {
	DB       *store.DB
	Settings func() config.Breaks
	Notify   func(title, msg string)
	Chime    func(kind string) // warn | start | end
	Idle     func() time.Duration
	Busy     func(calls bool) string // reason not to interrupt, "" = free
	Show     func(Break)
	inPage   bool // the Jarvis page shows the break
	Hide     func()
	Lock     func() error

	mu      sync.Mutex
	last    time.Time
	worked  time.Duration
	warned  bool
	waiting string
	paused  time.Time
	current *Break
	remind  map[string]time.Duration
	windDay string
	logf    func(string, ...any)
}

// New creates the service.
func New(db *store.DB, settings func() config.Breaks, logf func(string, ...any)) *Service {
	return &Service{DB: db, Settings: settings, remind: map[string]time.Duration{}, logf: logf}
}

// SetDB switches to another database after a restore.
func (s *Service) SetDB(db *store.DB) {
	s.mu.Lock()
	s.DB = db
	s.mu.Unlock()
}

// idleReset is how long you must be away for it to count as a break.
func idleReset(b config.Breaks) time.Duration {
	d := time.Duration(b.Seconds) * time.Second
	if d < 2*time.Minute {
		d = 2 * time.Minute
	}
	return d
}

// Step advances the clock. It is called about once a second.
func (s *Service) Step(now time.Time) {
	var after []func() // host calls run without the lock
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		for _, f := range after {
			f()
		}
	}()
	b := s.Settings()
	dt := now.Sub(s.last)
	first := s.last.IsZero()
	s.last = now
	if c := s.current; c != nil {
		if !now.Before(c.Until) {
			after = append(after, s.finish(now, true)...)
		}
		return
	}
	if first {
		return
	}
	if dt < 0 || dt > time.Minute {
		// the PC slept or the clock changed: a fresh start for your eyes
		s.reset()
		return
	}
	var idle time.Duration
	if s.Idle != nil {
		idle = s.Idle()
	}
	if idle >= idleReset(b) {
		s.reset()
		return
	}
	if now.Before(s.paused) {
		return
	}
	s.paused = time.Time{}
	after = append(after, s.reminders(b, now, dt)...)
	if !b.Enabled {
		s.worked, s.warned, s.waiting = 0, false, ""
		return
	}
	s.worked += dt
	left := time.Duration(b.EveryMin)*time.Minute - s.worked
	if left > time.Duration(b.WarnSeconds)*time.Second {
		s.warned, s.waiting = false, ""
		return
	}
	why := ""
	if s.Busy != nil {
		why = s.Busy(b.PauseInCalls)
	}
	s.waiting = why
	if why != "" {
		s.warned = false
		return
	}
	if !s.warned && b.WarnSeconds > 0 {
		s.warned = true
		if left <= 0 { // it was held back: still give the full warning
			s.worked = time.Duration(b.EveryMin)*time.Minute - time.Duration(b.WarnSeconds)*time.Second
			left = time.Duration(b.WarnSeconds) * time.Second
		}
		if b.Style != "notify" {
			after = append(after, s.say("Eye break in "+fmt.Sprint(b.WarnSeconds)+" seconds", "Finish your sentence, then look at something far away."), s.sound("warn"))
		}
		return
	}
	if left <= 0 {
		after = append(after, s.start(now, b)...)
	}
}

func (s *Service) reset() { s.worked, s.warned, s.waiting = 0, false, "" }

func (s *Service) say(title, msg string) func() {
	return func() {
		if s.Notify != nil {
			s.Notify(title, msg)
		}
	}
}

func (s *Service) sound(kind string) func() {
	return func() {
		if s.Chime != nil {
			s.Chime(kind)
		}
	}
}

// start begins a break. The caller holds the lock.
func (s *Service) start(now time.Time, b config.Breaks) []func() {
	s.reset()
	switch b.Style {
	case "notify":
		s.count(now, true)
		return []func(){s.say("Time to rest your eyes", fmt.Sprintf("Look at something 6 metres away for %d seconds.", b.Seconds)), s.sound("start")}
	case "lock":
		s.count(now, true)
		return []func(){func() {
			if s.Lock == nil {
				return
			}
			if err := s.Lock(); err != nil && s.logf != nil {
				s.logf("eye break: couldn't lock Windows: %v", err)
			}
		}}
	}
	c := Break{Kind: "eyes", Seconds: b.Seconds, Started: now, Until: now.Add(time.Duration(b.Seconds) * time.Second), CanSkip: b.AllowSkip}
	s.current = &c
	return []func(){func() {
		if s.Show != nil {
			s.Show(c)
		}
	}, s.sound("start")}
}

// finish ends the break on screen. The caller holds the lock.
func (s *Service) finish(now time.Time, taken bool) []func() {
	s.current = nil
	s.reset()
	s.count(now, taken)
	out := []func(){func() {
		if s.Hide != nil {
			s.Hide()
		}
	}}
	if taken {
		out = append(out, s.sound("end"))
	}
	return out
}

func (s *Service) count(now time.Time, taken bool) {
	col := "skipped"
	if taken {
		col = "taken"
	}
	s.DB.Exec(`INSERT INTO break_log(day,kind,`+col+`) VALUES(?,'eyes',1) ON CONFLICT(day,kind) DO UPDATE SET `+col+`=`+col+`+1`, now.Format("2006-01-02"))
}

func (s *Service) reminders(b config.Breaks, now time.Time, dt time.Duration) []func() {
	var out []func()
	each := func(key string, every int, title, msg string) {
		if every <= 0 {
			delete(s.remind, key)
			return
		}
		s.remind[key] += dt
		if s.remind[key] >= time.Duration(every)*time.Minute {
			if s.Busy != nil && s.Busy(b.PauseInCalls) != "" {
				return // said as soon as you are free
			}
			s.remind[key] = 0
			out = append(out, s.say(title, msg), s.sound("warn"))
		}
	}
	each("water", b.WaterMin, "Drink some water", "A few sips now keeps the headache away later.")
	each("stretch", b.StretchMin, "Stand up and stretch", "Roll your shoulders, straighten your back, walk a few steps.")
	if t, err := time.Parse("15:04", b.WindDown); err == nil {
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if d := now.Sub(at); d >= 0 && d < 15*time.Minute && s.windDay != now.Format("2006-01-02") {
			s.windDay = now.Format("2006-01-02")
			out = append(out, s.say("Time to wind down", "It's "+b.WindDown+". Save your work and give your eyes the night off."), s.sound("warn"))
		}
	}
	return out
}

// TakeNow starts a break straight away.
func (s *Service) TakeNow() {
	s.mu.Lock()
	var after []func()
	if s.current == nil {
		b := s.Settings()
		if b.Style != "lock" {
			b.Style = "screen"
		}
		after = s.start(time.Now(), b)
	}
	s.mu.Unlock()
	for _, f := range after {
		f()
	}
}

// Skip ends the break on screen early, if that is allowed.
func (s *Service) Skip() bool {
	s.mu.Lock()
	if s.current == nil || !s.current.CanSkip {
		s.mu.Unlock()
		return false
	}
	after := s.finish(time.Now(), false)
	s.mu.Unlock()
	for _, f := range after {
		f()
	}
	return true
}

// Pause holds every reminder for a while; 0 resumes.
func (s *Service) Pause(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = time.Time{}
	if d > 0 {
		s.paused = time.Now().Add(d)
	}
	s.reset()
}

// Current returns the break on screen, or nil.
func (s *Service) Current() *Break {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return nil
	}
	c := *s.current
	return &c
}

// Status reports the timer and this week's breaks.
func (s *Service) Status() Status {
	b := s.Settings()
	now := time.Now()
	s.mu.Lock()
	st := Status{Enabled: b.Enabled, EveryMin: b.EveryMin, Waiting: s.waiting, Native: s.Show != nil && !s.inPage}
	if left := time.Duration(b.EveryMin)*time.Minute - s.worked; left > 0 {
		st.NextIn = int(left.Seconds())
	}
	if s.current != nil {
		c := *s.current
		st.Active = &c
		if d := time.Until(c.Until); d > 0 {
			st.SecondsLeft = int(d.Seconds()) + 1
		}
	}
	if now.Before(s.paused) {
		st.PausedUntil = store.FormatTime(s.paused)
	}
	s.mu.Unlock()
	from := now.AddDate(0, 0, -6)
	days := map[string]Day{}
	if rows, err := s.DB.Query(`SELECT day,taken,skipped FROM break_log WHERE kind='eyes' AND day>=?`, from.Format("2006-01-02")); err == nil {
		for rows.Next() {
			var d Day
			rows.Scan(&d.Day, &d.Taken, &d.Skipped)
			days[d.Day] = d
		}
		rows.Close()
	}
	for i := 0; i < 7; i++ {
		k := from.AddDate(0, 0, i).Format("2006-01-02")
		d := days[k]
		d.Day = k
		st.Week = append(st.Week, d)
	}
	st.TakenToday, st.SkipToday = st.Week[6].Taken, st.Week[6].Skipped
	return st
}

// ShowInPage is used where Jarvis can't cover the screen (Mac): you get a
// notification, and the Jarvis window shows the break if it is open.
func (s *Service) ShowInPage() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inPage = true
	s.Show = func(b Break) {
		if s.Notify != nil {
			s.Notify("Time to rest your eyes", fmt.Sprintf("Look at something 6 metres away for %d seconds.", b.Seconds))
		}
	}
}
