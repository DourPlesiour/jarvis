package app

import (
	"context"
	"sync"
	"time"

	"jarvis/internal/store"
	"jarvis/internal/wellbeing"
	"jarvis/internal/winx"
)

// Note is a notification kept for the bell in the interface (until Jarvis closes).
type Note struct {
	ID    int64  `json:"id"`
	At    string `json:"at"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type noteList struct {
	mu   sync.Mutex
	next int64
	list []Note
}

// Notify remembers a message and shows it as a Windows notification.
func (a *App) Notify(title, msg string) {
	a.notes.mu.Lock()
	a.notes.next++
	a.notes.list = append(a.notes.list, Note{ID: a.notes.next, At: store.Now(), Title: title, Text: msg})
	if n := len(a.notes.list); n > 50 {
		a.notes.list = append([]Note(nil), a.notes.list[n-50:]...)
	}
	a.notes.mu.Unlock()
	if h := a.HostNotify; h != nil {
		h(title, msg)
	}
}

// Notes returns recent notifications, newest first.
func (a *App) Notes() []Note {
	a.notes.mu.Lock()
	defer a.notes.mu.Unlock()
	out := make([]Note, 0, len(a.notes.list))
	for i := len(a.notes.list) - 1; i >= 0; i-- {
		out = append(out, a.notes.list[i])
	}
	return out
}

// ClearNotes empties the list.
func (a *App) ClearNotes() {
	a.notes.mu.Lock()
	a.notes.list = nil
	a.notes.mu.Unlock()
}

// Chime plays a short sound if sounds are on.
func (a *App) Chime(kind string) {
	if s := a.Settings.Get().Alerts; s.Sounds {
		if b := wellbeing.Chime(kind, s.Volume); b != nil {
			winx.PlayWAV(b)
		}
	}
}

// busyReason explains why a break should wait.
func busyReason(calls bool) string {
	if winx.FullScreenApp() {
		return "a full-screen app is open"
	}
	if calls {
		if app := winx.DeviceInUse(); app != "" {
			return app + " is using the camera or microphone"
		}
	}
	return ""
}

func (a *App) runBreaks(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						a.Log.Printf("breaks: %v", r)
					}
				}()
				a.Breaks.Step(now)
			}()
		}
	}
}
