package app

import (
	"context"
	"path/filepath"
	"time"

	"jarvis/internal/equalizer"
	"jarvis/internal/power"
	"jarvis/internal/wallpaper"
	"jarvis/internal/winx"
)

const (
	keySchedules = "power.schedules"
	keyEqualizer = "sound.equalizer"
)

func (a *App) buildPower() {
	if a.Power != nil { // data was restored: keep the service, read its schedules again
		a.Power.Reload()
		return
	}
	a.Power = &power.Service{
		Load: func() []power.Schedule {
			l := []power.Schedule{}
			if _, err := a.DB.GetSetting(keySchedules, &l); err != nil {
				a.Log.Printf("power schedules: %v", err)
			}
			return l
		},
		Save: func(l []power.Schedule) error { return a.DB.SetSetting(keySchedules, l) },
		Do:   winx.PowerAction, Wake: winx.SetWake, Awake: winx.StayAwake, Notify: a.Notify, Logf: a.Log.Printf,
		Show: func() {
			if h := a.ShowPage; h != nil {
				h("power")
			}
		},
	}
	a.Power.Reload()
}

func (a *App) runPower(ctx context.Context) {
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
						a.Log.Printf("power: %v", r)
					}
				}()
				a.Power.Step(now.Round(0)) // the clock on the wall, which also runs while the computer sleeps
			}()
		}
	}
}

func (a *App) buildWallpaper() {
	const key = "wallpaper.before"
	a.Wallpaper = &wallpaper.Service{Dir: filepath.Join(a.Paths.DataDir, "Wallpaper"), Root: a.Sys.SystemRoot,
		Get: func(v any) bool { ok, err := a.DB.GetSetting(key, v); return ok && err == nil },
		Set: func(v any) error { return a.DB.SetSetting(key, v) }}
}

// Equalizer returns the saved sound of every device.
func (a *App) Equalizer() map[string]equalizer.Profile {
	m := map[string]equalizer.Profile{}
	if _, err := a.DB.GetSetting(keyEqualizer, &m); err != nil {
		a.Log.Printf("equalizer: %v", err)
	}
	return m
}

// SetEqualizer saves a device's sound and, when Equalizer APO is installed,
// makes it audible at once.
func (a *App) SetEqualizer(id string, p equalizer.Profile) error {
	a.eqMu.Lock()
	defer a.eqMu.Unlock()
	m := a.Equalizer()
	m[id] = p.Clean()
	if err := a.DB.SetSetting(keyEqualizer, m); err != nil {
		return err
	}
	if _, dir := winx.EqualizerEngine(); dir != "" {
		return equalizer.Apply(dir, m)
	}
	return nil
}
