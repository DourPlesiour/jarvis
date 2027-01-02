package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/devices"
	"jarvis/internal/equalizer"
	"jarvis/internal/monitor"
	"jarvis/internal/power"
	"jarvis/internal/winx"
)

// controlRoutes registers sound, connected devices and power.
func (s *Server) controlRoutes(mux *http.ServeMux) {
	H := func(pattern string, fn ctxHandler) { mux.HandleFunc(pattern, s.h(fn)) }

	// ---- sound
	H("GET /api/audio", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.audio() })
	type audioReq struct {
		ID, Key string
		Value   int
		On      bool
	}
	A := func(name string, fn func(audioReq) error) {
		H("POST /api/audio/"+name, func(w http.ResponseWriter, r *http.Request) (any, error) {
			var b audioReq
			if err := decode(r, &b); err != nil {
				return nil, err
			}
			if err := fn(b); err != nil {
				return nil, bad("%v", err)
			}
			return s.audio()
		})
	}
	A("volume", func(b audioReq) error { return winx.SetAudioVolume(b.ID, max(0, min(100, b.Value))) })
	A("mute", func(b audioReq) error { return winx.SetAudioMute(b.ID, b.On) })
	A("balance", func(b audioReq) error { return winx.SetAudioBalance(b.ID, max(-100, min(100, b.Value))) })
	A("default", func(b audioReq) error { return winx.SetDefaultAudio(b.ID) })
	A("enabled", func(b audioReq) error { return winx.SetAudioEnabled(b.ID, b.On) })
	A("connect", func(b audioReq) error { return winx.ConnectBluetoothAudio(b.ID, b.On) })
	A("app/volume", func(b audioReq) error { return winx.SetSessionVolume(b.Key, max(0, min(100, b.Value))) })
	A("app/mute", func(b audioReq) error { return winx.SetSessionMute(b.Key, b.On) })
	H("PUT /api/audio/equalizer", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			GUID    string
			Profile equalizer.Profile
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		l, err := winx.AudioDevices()
		if err != nil {
			return nil, err
		}
		for _, d := range l {
			if d.GUID == b.GUID && d.Output {
				b.Profile.Name = d.Name
				if err := s.A.SetEqualizer(b.GUID, b.Profile); err != nil {
					return nil, bad("%v", err)
				}
				p := b.Profile.Clean()
				return map[string]any{"profile": p, "curve": p.Curve(120), "preamp": p.Preamp()}, nil
			}
		}
		return nil, bad("that speaker isn't known any more")
	})
	H("POST /api/audio/equalizer/setup", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := equalizerSetup()
		if p == "" {
			return nil, bad("Equalizer APO isn't installed")
		}
		return nil, winx.ShellOpen(p, "", "")
	})

	// ---- devices
	H("GET /api/devices", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.devices() })
	H("GET /api/devices/screens", func(w http.ResponseWriter, r *http.Request) (any, error) { return winx.Screens(), nil })
	H("GET /api/board", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return devices.ParseBoard(winx.FirmwareTable()), nil
	})
	type devReq struct {
		ID, Kind string
		On       bool
		Index    int
		Value    int
	}
	D := func(name string, fn func(devReq) error) {
		H("POST /api/devices/"+name, func(w http.ResponseWriter, r *http.Request) (any, error) {
			var b devReq
			if err := decode(r, &b); err != nil {
				return nil, err
			}
			if err := fn(b); err != nil {
				return nil, bad("%v", err)
			}
			return s.devices()
		})
	}
	// only devices in Jarvis' own list, and only what its rules allow
	find := func(id string) (devices.Device, error) {
		raw, err := winx.PnpDevices()
		if err != nil {
			return devices.Device{}, err
		}
		d, ok := devices.Find(devices.List(raw), id)
		if !ok {
			return d, bad("that device isn't connected any more")
		}
		return d, nil
	}
	D("toggle", func(b devReq) error {
		d, err := find(b.ID)
		if err != nil {
			return err
		}
		if !b.On && !d.CanToggle {
			return bad("%s can't be turned off here. %s.", d.Name, d.Why)
		}
		s.A.Log.Printf("devices: turn %s on=%v", d.Name, b.On)
		if err := winx.SetDeviceEnabled(d.ID, b.On); err != nil {
			return err
		}
		if d, err = find(b.ID); err == nil && (d.Status != "off") != b.On {
			return bad("Windows didn't change %s. Restart the computer and try again", d.Name)
		}
		return nil
	})
	D("restart", func(b devReq) error {
		d, err := find(b.ID)
		if err != nil {
			return err
		}
		if !d.CanToggle {
			return bad("%s can't be restarted here. %s.", d.Name, d.Why)
		}
		return winx.RestartDevice(d.ID)
	})
	D("eject", func(b devReq) error {
		d, err := find(b.ID)
		if err != nil {
			return err
		}
		if d.EjectID == "" {
			return bad("%s can't be ejected", d.Name)
		}
		return winx.EjectDevice(d.EjectID)
	})
	D("radio", func(b devReq) error { return winx.SetRadio(b.Kind, b.On) })
	D("unpair", func(b devReq) error { return winx.RemoveBluetoothDevice(b.ID) })
	D("brightness", func(b devReq) error { return winx.SetBrightness(b.Index, b.Value) })

	// ---- tray
	mon := &monitor.Monitor{WindowsDir: s.A.Sys.SystemRoot}
	tray := func() (any, error) {
		l, err := winx.TrayIcons()
		if err != nil {
			return nil, err
		}
		type icon struct {
			winx.TrayIcon
			Why string `json:"why"` // why it can't be closed
		}
		out := []icon{}
		for _, x := range l {
			out = append(out, icon{x, mon.Why(x.Path)})
		}
		return out, nil
	}
	H("GET /api/tray", func(w http.ResponseWriter, r *http.Request) (any, error) { return tray() })
	H("POST /api/tray/{what}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Key string
			On  bool
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		l, err := winx.TrayIcons()
		if err != nil {
			return nil, err
		}
		for _, x := range l {
			if x.Key != b.Key {
				continue
			}
			switch r.PathValue("what") {
			case "show":
				err = winx.SetTrayShown(x.Key, b.On)
			case "open":
				err = winx.OpenProgram(x.Path)
			case "close":
				s.A.Log.Printf("tray: closing %s at the user's request", x.Name)
				_, err = mon.End(x.Path)
			default:
				return nil, &httpError{404, "not found"}
			}
			if err != nil {
				return nil, bad("%v", err)
			}
			return tray()
		}
		return nil, bad("that program isn't in the tray any more")
	})

	// ---- wallpaper
	H("GET /api/wallpaper", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Wallpaper.Status(), nil })
	H("GET /api/wallpaper/items", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Wallpaper.Items(), nil })
	H("GET /api/wallpaper/preview", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p, err := s.A.Wallpaper.Preview(qs(r, "id"))
		if err != nil {
			return nil, &httpError{404, "no picture"}
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(w, r, p)
		return errWritten, nil
	})
	H("POST /api/wallpaper/{what}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			ID, Path, Command string
			Monitor           int
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		var err error
		switch wp := s.A.Wallpaper; r.PathValue("what") {
		case "use":
			err = wp.Use(b.ID, b.Monitor)
		case "picture":
			err = wp.Picture(b.Path)
		case "command":
			err = wp.Command(b.Command)
		case "reset":
			err = wp.Reset()
		default:
			return nil, &httpError{404, "not found"}
		}
		if err != nil {
			return nil, bad("%v", err)
		}
		return s.A.Wallpaper.Status(), nil
	})

	// ---- power
	P := func() *power.Service { return s.A.Power }
	status := func() (any, error) {
		set := s.A.Settings.Get()
		return map[string]any{"can": winx.GetPowerAbilities(), "schedules": P().List(), "pending": P().Pending(), "wakeError": P().WakeError(),
			"closeToTray": set.CloseToTray, "startWithWindows": winx.RunAtLoginEnabled("Jarvis")}, nil
	}
	H("GET /api/power", func(w http.ResponseWriter, r *http.Request) (any, error) { return status() })
	H("GET /api/power/pending", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"pending": P().Pending()}, nil
	})
	H("POST /api/power/now", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Action string
			Force  bool
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		if power.Labels[b.Action] == "" || b.Action == "wake" {
			return nil, bad("unknown power action")
		}
		go func() { // answer first: the computer may be gone in a moment
			time.Sleep(700 * time.Millisecond)
			if err := P().Now(b.Action, b.Force); err != nil {
				s.A.Notify(power.Labels[b.Action]+" didn't work", err.Error())
			}
		}()
		return nil, nil
	})
	H("POST /api/power/schedules", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var x power.Schedule
		if err := decode(r, &x); err != nil {
			return nil, err
		}
		if err := P().Put(x); err != nil {
			return nil, bad("%v", err)
		}
		return status()
	})
	H("DELETE /api/power/schedules/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := P().Delete(idParam(r)); err != nil {
			return nil, err
		}
		return status()
	})
	H("POST /api/power/cancel", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]bool{"cancelled": P().Cancel()}, nil
	})
	H("POST /api/power/snooze", func(w http.ResponseWriter, r *http.Request) (any, error) {
		m, _ := strconv.Atoi(qs(r, "minutes"))
		if !P().Snooze(time.Duration(max(5, min(240, m))) * time.Minute) {
			return nil, bad("there is nothing to put off")
		}
		return nil, nil
	})
	H("POST /api/power/allow-wake", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := winx.AllowWakeTimers(); err != nil {
			return nil, bad("%v", err)
		}
		return status()
	})
}

// equalizerSetup is Equalizer APO's own window for choosing devices.
func equalizerSetup() string {
	dir, _ := winx.EqualizerEngine()
	for _, n := range []string{"DeviceSelector.exe", "Configurator.exe"} {
		if p := filepath.Join(dir, n); dir != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

func (s *Server) audio() (any, error) {
	l, err := winx.AudioDevices()
	if err != nil {
		return nil, err
	}
	apps, err := winx.AudioSessions()
	if err != nil {
		s.A.Log.Printf("volume mixer: %v", err)
	}
	main := ""
	for _, d := range l {
		if d.Output && d.Default {
			main = d.ID
		}
	}
	mixer := []winx.AudioSession{}
	for _, x := range apps {
		if !x.System || strings.HasPrefix(x.Key, main) { // Windows' own sounds exist once per speaker
			mixer = append(mixer, x)
		}
	}
	type sound struct {
		equalizer.Profile
		Curve    []float64 `json:"curve"`
		Attached bool      `json:"attached"`
	}
	saved, eq := s.A.Equalizer(), map[string]sound{}
	dir, _ := winx.EqualizerEngine()
	for _, d := range l {
		if d.Output {
			p := saved[d.GUID]
			eq[d.GUID] = sound{p, p.Curve(120), dir != "" && winx.EqualizerAttached(d.GUID)}
		}
	}
	return map[string]any{"devices": l, "apps": mixer, "equalizer": eq, "presets": equalizer.Presets, "freqs": equalizer.Freqs, "engine": dir != ""}, nil
}

func (s *Server) devices() (any, error) {
	raw, err := winx.PnpDevices()
	if err != nil {
		return nil, err
	}
	radios, err := winx.Radios()
	if err != nil {
		s.A.Log.Printf("radios: %v", err)
		radios = []winx.Radio{}
	}
	return map[string]any{"devices": devices.List(raw), "radios": radios, "bluetooth": winx.BluetoothDevices()}, nil
}
