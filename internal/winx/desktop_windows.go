//go:build windows

package winx

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	clsidDesktopWallpaper = guid("C2CF3110-460E-4FC1-B9D0-8A1C0C9CC4BD")
	iidDesktopWallpaper   = guid("B92B56A9-8B55-4E14-9A89-0199BBB6F93B")
)

func desktop(fn func(o comObj) error) error {
	return runOnMTA(func() error {
		o, err := create(&clsidDesktopWallpaper, &iidDesktopWallpaper)
		if err != nil {
			return errors.New("Windows didn't open its desktop settings")
		}
		defer o.release()
		return fn(o)
	})
}

func takeString(p *uint16) string {
	if p == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

// Desktops returns the Windows picture of every monitor.
func Desktops() ([]Desktop, error) {
	out := []Desktop{}
	err := desktop(func(o comObj) error {
		var n uint32
		o.call(6, uintptr(unsafe.Pointer(&n)))
		for i := uint32(0); i < n && i < 32; i++ {
			var id, pic *uint16
			if int32(o.call(5, uintptr(i), uintptr(unsafe.Pointer(&id)))) < 0 || id == nil || *id == 0 {
				continue
			}
			var rc [4]int32
			if o.call(7, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&rc))) == 0 { // skips unplugged monitors
				o.call(4, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&pic)))
				out = append(out, Desktop{Monitor: windows.UTF16PtrToString(id), Picture: takeString(pic)})
			}
			takeString(id)
		}
		return nil
	})
	return out, err
}

// SetDesktop shows a picture on one monitor, or on all when monitor is "".
func SetDesktop(monitor, picture string) error {
	p, err := windows.UTF16PtrFromString(picture)
	if err != nil {
		return err
	}
	var m *uint16
	if monitor != "" {
		if m, err = windows.UTF16PtrFromString(monitor); err != nil {
			return err
		}
	}
	return desktop(func(o comObj) error {
		if hr := o.call(3, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(p))); int32(hr) < 0 {
			return errors.New("Windows couldn't use this picture")
		}
		return nil
	})
}

// WallpaperEngine returns the program's path, or "".
func WallpaperEngine() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\WallpaperEngine`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	p, _, _ := k.GetStringValue("installPath")
	return p
}
