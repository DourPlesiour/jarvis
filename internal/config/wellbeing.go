package config

import "time"

// Breaks are the eye break and small health reminders. EveryMin == 0 means the
// settings were saved by an older version, so the defaults apply.
type Breaks struct {
	Enabled      bool   `json:"enabled"`
	EveryMin     int    `json:"everyMin"`     // 5–180 minutes of screen time
	Seconds      int    `json:"seconds"`      // 10–600
	Style        string `json:"style"`        // screen (cover it) | lock (lock Windows) | notify
	AllowSkip    bool   `json:"allowSkip"`    // Esc ends the break early
	WarnSeconds  int    `json:"warnSeconds"`  // notice before the screen is covered
	PauseInCalls bool   `json:"pauseInCalls"` // wait while the camera or microphone is in use
	WaterMin     int    `json:"waterMin"`     // 0 = off
	StretchMin   int    `json:"stretchMin"`   // 0 = off
	WindDown     string `json:"windDown"`     // "23:00", empty = off
}

// Alerts are sounds in Jarvis. Volume == 0 means "saved by an older version".
type Alerts struct {
	Sounds bool `json:"sounds"`
	Volume int  `json:"volume"` // 1–100
}

// DefaultBreaks follow the 20-20-20 rule, a little longer.
func DefaultBreaks() Breaks {
	return Breaks{Enabled: true, EveryMin: 20, Seconds: 30, Style: "screen", AllowSkip: true, WarnSeconds: 10, PauseInCalls: true}
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func (b *Breaks) normalize() {
	if b.EveryMin == 0 {
		*b = DefaultBreaks()
		return
	}
	b.EveryMin = clamp(b.EveryMin, 5, 180)
	b.Seconds = clamp(b.Seconds, 10, 600)
	b.WarnSeconds = clamp(b.WarnSeconds, 0, 60)
	if b.Style != "lock" && b.Style != "notify" {
		b.Style = "screen"
	}
	every := func(v int) int {
		if v <= 0 {
			return 0
		}
		return clamp(v, 10, 480)
	}
	b.WaterMin, b.StretchMin = every(b.WaterMin), every(b.StretchMin)
	if _, err := time.Parse("15:04", b.WindDown); err != nil {
		b.WindDown = ""
	}
}

func (a *Alerts) normalize() {
	if a.Volume <= 0 {
		*a = Alerts{Sounds: true, Volume: 50}
	}
	a.Volume = clamp(a.Volume, 1, 100)
}
