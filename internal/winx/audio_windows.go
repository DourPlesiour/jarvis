//go:build windows

package winx

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows Core Audio through raw COM, like the file dialogs. Choosing the
// default device and turning one off use the same interface as the Sound
// control panel; Microsoft doesn't document it, but it hasn't changed since
// Windows 7.

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err)
	}
	return g
}

var (
	clsidMMDeviceEnumerator = guid("BCDE0395-E52F-467C-8E3D-C4579291692E")
	iidMMDeviceEnumerator   = guid("A95664D2-9614-4F35-A746-DE8DB63617E6")
	iidEndpointVolume       = guid("5CDF2C82-841E-4546-9722-0CF74078229A")
	iidSessionManager2      = guid("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F")
	iidSessionControl2      = guid("BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D")
	iidSimpleVolume         = guid("87CE5498-68D6-44E5-9215-6DA47EF883D8")
	iidDeviceTopology       = guid("2A07407E-6497-4A18-9787-32F79BD0D98F")
	iidKsControl            = guid("28F54685-06FD-11D2-B27A-00A0C9223196")
	clsidPolicyConfig       = guid("870AF99C-171D-4F9E-AF0D-E63DF40C2BC9")
	iidPolicyConfig         = guid("F8679F50-850A-41CF-9C72-430F290290C8")
	ksBtAudio               = guid("7FA06C40-B8F6-4C7E-8556-E8C33A12E54D")

	fmtDevice    = guid("A45C254E-DF1C-4EFD-8020-67D146A850E0")
	fmtInterface = guid("026E516E-B814-414B-83CD-856D6FEF4822")
	fmtEndpoint  = guid("1DA5D803-D492-4EDD-8C23-E0C0FFEE7F0E")

	procPropVariantClear = modOle32.NewProc("PropVariantClear")
)

const (
	clsctxAll      = 23
	stateActive    = 1
	stateDisabled  = 2
	stateUnplugged = 8
)

type propKey struct {
	Fmt windows.GUID
	PID uint32
}

type propVariant struct {
	VT  uint16
	_   [3]uint16
	Val uintptr
	_   uintptr
}

func hrErr(what string, hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return fmt.Errorf("Windows couldn't %s (0x%08X)", what, uint32(hr))
}

// runOnMTA runs fn on its own thread, ready for COM and WinRT.
func runOnMTA(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
			if e, ok := err.(syscall.Errno); !ok || e != 1 {
				done <- err
				return
			}
		}
		defer procCoUninitialize.Call()
		defer func() {
			if p := recover(); p != nil {
				done <- fmt.Errorf("unexpected answer from Windows: %v", p)
			}
		}()
		done <- fn()
	}()
	return <-done
}

func create(cls, iid *windows.GUID) (comObj, error) {
	var o comObj
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(cls)), 0, clsctxAll, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&o)))
	if err := hrErr("open its sound settings", hr); err != nil {
		return 0, err
	}
	return o, nil
}

func (o comObj) query(iid *windows.GUID) comObj {
	var out comObj
	if int32(o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))) < 0 {
		return 0
	}
	return out
}

// str calls a method that returns a string Windows allocated.
func (o comObj) str(index int) string {
	var p *uint16
	if int32(o.call(index, uintptr(unsafe.Pointer(&p)))) < 0 || p == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

func (o comObj) activate(iid *windows.GUID) comObj {
	var out comObj
	if int32(o.call(3, uintptr(unsafe.Pointer(iid)), clsctxAll, 0, uintptr(unsafe.Pointer(&out)))) < 0 {
		return 0
	}
	return out
}

func storeValue(store comObj, k propKey) (string, uint32) {
	var v propVariant
	if int32(store.call(5, uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&v)))) < 0 {
		return "", 0
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	switch v.VT {
	case 31: // VT_LPWSTR
		if v.Val != 0 {
			return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.Val))), 0
		}
	case 19: // VT_UI4
		return "", uint32(v.Val)
	}
	return "", 0
}

func f32(v float32) uintptr { return uintptr(math.Float32bits(v)) }

func percent(f float32) int { return int(math.Round(float64(f) * 100)) }

func clampPct(v int) float32 { return float32(max(0, min(100, v))) / 100 }

func withEnumerator(fn func(en comObj) error) error {
	return runOnMTA(func() error {
		en, err := create(&clsidMMDeviceEnumerator, &iidMMDeviceEnumerator)
		if err != nil {
			return err
		}
		defer en.release()
		return fn(en)
	})
}

func defaultID(en comObj, flow, role uintptr) string {
	var d comObj
	if int32(en.call(4, flow, role, uintptr(unsafe.Pointer(&d)))) < 0 || d == 0 {
		return ""
	}
	defer d.release()
	return d.str(5)
}

func endpointForm(f uint32, output bool) string {
	switch f {
	case 1:
		return "speakers"
	case 2:
		return "line"
	case 3:
		return "headphones"
	case 4:
		return "microphone"
	case 5, 6:
		return "headset"
	case 7, 8:
		return "digital"
	case 9:
		return "display"
	}
	if !output {
		return "microphone"
	}
	return "other"
}

func readVolume(dev comObj, d *AudioDevice) {
	v := dev.activate(&iidEndpointVolume)
	if v == 0 {
		return
	}
	defer v.release()
	var level float32
	var mute, n uint32
	v.call(9, uintptr(unsafe.Pointer(&level)))
	v.call(15, uintptr(unsafe.Pointer(&mute)))
	v.call(5, uintptr(unsafe.Pointer(&n)))
	d.Volume, d.Muted, d.Channels = percent(level), mute != 0, int(n)
	if n == 2 {
		var l, r float32
		v.call(13, 0, uintptr(unsafe.Pointer(&l)))
		v.call(13, 1, uintptr(unsafe.Pointer(&r)))
		if m := max(l, r); m > 0 {
			d.Balance = int(math.Round(float64((r - l) / m * 100)))
		}
	}
}

// AudioDevices lists speakers, headphones and microphones, also those that are
// turned off or unplugged.
func AudioDevices() ([]AudioDevice, error) {
	out := []AudioDevice{}
	err := withEnumerator(func(en comObj) error {
		for flow := uintptr(0); flow < 2; flow++ {
			def, calls := defaultID(en, flow, 0), defaultID(en, flow, 2)
			var coll comObj
			if err := hrErr("list the sound devices", en.call(3, flow, stateActive|stateDisabled|stateUnplugged, uintptr(unsafe.Pointer(&coll)))); err != nil {
				return err
			}
			var n uint32
			coll.call(3, uintptr(unsafe.Pointer(&n)))
			for i := uint32(0); i < n; i++ {
				var dev comObj
				if int32(coll.call(4, uintptr(i), uintptr(unsafe.Pointer(&dev)))) < 0 {
					continue
				}
				d := AudioDevice{ID: dev.str(5), Output: flow == 0, State: "unplugged"}
				if k := strings.LastIndex(d.ID, "{"); k >= 0 {
					d.GUID = d.ID[k:]
				}
				var st uint32
				dev.call(6, uintptr(unsafe.Pointer(&st)))
				switch st {
				case stateActive:
					d.State = "active"
				case stateDisabled:
					d.State = "disabled"
				}
				var store comObj
				if int32(dev.call(4, 0, uintptr(unsafe.Pointer(&store)))) >= 0 {
					d.Name, _ = storeValue(store, propKey{fmtDevice, 14})
					d.Adapter, _ = storeValue(store, propKey{fmtInterface, 2})
					enum, _ := storeValue(store, propKey{fmtDevice, 24})
					d.Bluetooth = strings.HasPrefix(strings.ToUpper(enum), "BTH")
					_, form := storeValue(store, propKey{fmtEndpoint, 0})
					d.Form = endpointForm(form, d.Output)
					store.release()
				}
				if d.State == "active" {
					d.Default, d.DefaultCm = d.ID == def, d.ID == calls
					readVolume(dev, &d)
				}
				dev.release()
				out = append(out, d)
			}
			coll.release()
		}
		return nil
	})
	return out, err
}

func withDevice(id string, fn func(en, dev comObj) error) error {
	p, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	return withEnumerator(func(en comObj) error {
		var dev comObj
		if int32(en.call(5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&dev)))) < 0 || dev == 0 {
			return errors.New("that sound device isn't there any more")
		}
		defer dev.release()
		return fn(en, dev)
	})
}

func withVolume(id string, fn func(v comObj) error) error {
	return withDevice(id, func(_, dev comObj) error {
		v := dev.activate(&iidEndpointVolume)
		if v == 0 {
			return errors.New("that sound device is turned off or unplugged")
		}
		defer v.release()
		return fn(v)
	})
}

// SetAudioVolume sets a device's volume, 0–100.
func SetAudioVolume(id string, v int) error {
	return withVolume(id, func(o comObj) error { return hrErr("change the volume", o.call(7, f32(clampPct(v)), 0)) })
}

// SetAudioMute mutes a device.
func SetAudioMute(id string, m bool) error {
	return withVolume(id, func(o comObj) error { return hrErr("mute this device", o.call(14, boolArg(m), 0)) })
}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// SetAudioBalance moves the sound left (-100) or right (100), keeping the volume.
func SetAudioBalance(id string, b int) error {
	return withVolume(id, func(o comObj) error {
		var n uint32
		var level float32
		o.call(5, uintptr(unsafe.Pointer(&n)))
		o.call(9, uintptr(unsafe.Pointer(&level)))
		if n != 2 {
			return errors.New("balance needs a stereo device")
		}
		b = max(-100, min(100, b))
		l, r := level, level
		if b > 0 {
			l = level * float32(100-b) / 100
		} else {
			r = level * float32(100+b) / 100
		}
		if err := hrErr("change the balance", o.call(11, 0, f32(l), 0)); err != nil {
			return err
		}
		return hrErr("change the balance", o.call(11, 1, f32(r), 0))
	})
}

func policy(fn func(p comObj) error) error {
	return runOnMTA(func() error {
		p, err := create(&clsidPolicyConfig, &iidPolicyConfig)
		if err != nil {
			return err
		}
		defer p.release()
		return fn(p)
	})
}

// SetDefaultAudio makes a device the default for everything, calls included.
func SetDefaultAudio(id string) error {
	w, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	return policy(func(p comObj) error {
		for role := uintptr(0); role < 3; role++ {
			if err := hrErr("switch to this device", p.call(13, uintptr(unsafe.Pointer(w)), role)); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetAudioEnabled turns a sound device on or off, as in the Sound control panel.
func SetAudioEnabled(id string, on bool) error {
	w, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	return policy(func(p comObj) error {
		return hrErr("turn this device on or off", p.call(14, uintptr(unsafe.Pointer(w)), boolArg(on)))
	})
}

// ConnectBluetoothAudio connects or disconnects a paired headset or speaker.
func ConnectBluetoothAudio(id string, on bool) error {
	return withDevice(id, func(en, dev comObj) error {
		fail := errors.New("this Bluetooth device didn't answer. Check that it is on and near")
		top := dev.activate(&iidDeviceTopology)
		if top == 0 {
			return fail
		}
		defer top.release()
		var con comObj
		if int32(top.call(4, 0, uintptr(unsafe.Pointer(&con)))) < 0 || con == 0 {
			return fail
		}
		defer con.release()
		p, err := windows.UTF16PtrFromString(con.str(10))
		if err != nil {
			return err
		}
		var filter comObj
		if int32(en.call(5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&filter)))) < 0 || filter == 0 {
			return fail
		}
		defer filter.release()
		ks := filter.activate(&iidKsControl)
		if ks == 0 {
			return fail
		}
		defer ks.release()
		prop := struct {
			Set       windows.GUID
			ID, Flags uint32
		}{ksBtAudio, 1, 1} // one-shot disconnect, "get"
		if on {
			prop.ID = 0
		}
		var got uint32
		if int32(ks.call(3, uintptr(unsafe.Pointer(&prop)), unsafe.Sizeof(prop), 0, 0, uintptr(unsafe.Pointer(&got)))) < 0 {
			return fail
		}
		return nil
	})
}

// eachSession visits the apps playing through every active output.
func eachSession(fn func(ctl comObj, key string) error) error {
	return withEnumerator(func(en comObj) error {
		var coll comObj
		if err := hrErr("list the sound devices", en.call(3, 0, stateActive, uintptr(unsafe.Pointer(&coll)))); err != nil {
			return err
		}
		defer coll.release()
		var n uint32
		coll.call(3, uintptr(unsafe.Pointer(&n)))
		for i := uint32(0); i < n; i++ {
			if err := deviceSessions(coll, i, fn); err != nil {
				return err
			}
		}
		return nil
	})
}

func deviceSessions(coll comObj, i uint32, fn func(ctl comObj, key string) error) error {
	var dev, list comObj
	if int32(coll.call(4, uintptr(i), uintptr(unsafe.Pointer(&dev)))) < 0 {
		return nil
	}
	defer dev.release()
	mgr := dev.activate(&iidSessionManager2)
	if mgr == 0 {
		return nil
	}
	defer mgr.release()
	if int32(mgr.call(5, uintptr(unsafe.Pointer(&list)))) < 0 {
		return nil
	}
	defer list.release()
	var n int32
	list.call(3, uintptr(unsafe.Pointer(&n)))
	for k := int32(0); k < n; k++ {
		var base comObj
		if int32(list.call(4, uintptr(k), uintptr(unsafe.Pointer(&base)))) < 0 {
			continue
		}
		ctl := base.query(&iidSessionControl2)
		base.release()
		if ctl == 0 {
			continue
		}
		err := fn(ctl, ctl.str(13))
		ctl.release()
		if err != nil {
			return err
		}
	}
	return nil
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// AudioSessions lists the apps in the volume mixer.
func AudioSessions() ([]AudioSession, error) {
	out := []AudioSession{}
	err := eachSession(func(ctl comObj, key string) error {
		var state uint32
		s := AudioSession{Key: key, System: ctl.call(15) == 0}
		ctl.call(3, uintptr(unsafe.Pointer(&state)))
		ctl.call(14, uintptr(unsafe.Pointer(&s.PID)))
		if state == 2 || key == "" { // the app has closed
			return nil
		}
		s.Active = state == 1
		if s.System {
			s.Name = "Windows sounds"
		} else {
			s.Path = processPath(s.PID)
			if s.Name = FileVersion(s.Path).Description; s.Name == "" {
				s.Name = strings.TrimSuffix(filepath.Base(s.Path), filepath.Ext(s.Path))
			}
			if s.Path == "" {
				s.Name = "Another program"
			}
		}
		if v := ctl.query(&iidSimpleVolume); v != 0 {
			var level float32
			var mute uint32
			v.call(4, uintptr(unsafe.Pointer(&level)))
			v.call(6, uintptr(unsafe.Pointer(&mute)))
			s.Volume, s.Muted = percent(level), mute != 0
			v.release()
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

func withSession(key string, fn func(v comObj) error) error {
	found := false
	err := eachSession(func(ctl comObj, k string) error {
		if k != key || found {
			return nil
		}
		found = true
		v := ctl.query(&iidSimpleVolume)
		if v == 0 {
			return errors.New("this app doesn't let its volume be changed")
		}
		defer v.release()
		return fn(v)
	})
	if err == nil && !found {
		return errors.New("that app has stopped using sound")
	}
	return err
}

// SetSessionVolume sets one app's volume, 0–100.
func SetSessionVolume(key string, v int) error {
	return withSession(key, func(o comObj) error { return hrErr("change this app's volume", o.call(3, f32(clampPct(v)), 0)) })
}

// SetSessionMute mutes one app.
func SetSessionMute(key string, m bool) error {
	return withSession(key, func(o comObj) error { return hrErr("mute this app", o.call(5, boolArg(m), 0)) })
}

// EqualizerEngine finds Equalizer APO: its program and settings folders.
func EqualizerEngine() (install, config string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\EqualizerAPO`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", ""
	}
	defer k.Close()
	install, _, _ = k.GetStringValue("InstallPath")
	config, _, _ = k.GetStringValue("ConfigPath")
	return install, config
}

// EqualizerAttached reports whether Equalizer APO processes this output.
func EqualizerAttached(id string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\MMDevices\Audio\Render\`+id+`\FxProperties`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	for _, n := range names {
		vals := []string{}
		if s, _, err := k.GetStringValue(n); err == nil {
			vals = append(vals, s)
		} else if m, _, err := k.GetStringsValue(n); err == nil {
			vals = m
		}
		for _, v := range vals {
			if v = strings.ToUpper(v); v == "{EACD2258-FCAC-4FF4-B36D-419E924A6D79}" || v == "{EC1CC9CE-FAED-4822-828A-82A81A6F018F}" {
				return true
			}
		}
	}
	return false
}
