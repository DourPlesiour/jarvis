//go:build windows

package winx

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	pmUser32           = windows.NewLazySystemDLL("user32.dll")
	pmKernel32         = windows.NewLazySystemDLL("kernel32.dll")
	pmShell32          = windows.NewLazySystemDLL("shell32.dll")
	pmWinmm            = windows.NewLazySystemDLL("winmm.dll")
	pGetLastInputInfo  = pmUser32.NewProc("GetLastInputInfo")
	pLockWorkStation   = pmUser32.NewProc("LockWorkStation")
	pGetTickCount      = pmKernel32.NewProc("GetTickCount")
	pQueryNotification = pmShell32.NewProc("SHQueryUserNotificationState")
	pPlaySoundW        = pmWinmm.NewProc("PlaySoundW")
)

// IdleTime is how long the mouse and keyboard have been still.
func IdleTime() time.Duration {
	var li struct{ Size, Time uint32 }
	li.Size = uint32(unsafe.Sizeof(li))
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	now, _, _ := pGetTickCount.Call()
	return time.Duration(uint32(now)-li.Time) * time.Millisecond
}

// FullScreenApp reports a game, film or presentation filling the screen.
func FullScreenApp() bool {
	var st uint32
	if r, _, _ := pQueryNotification.Call(uintptr(unsafe.Pointer(&st))); r != 0 {
		return false
	}
	return st == 2 || st == 3 || st == 4 // busy (full screen), Direct3D full screen, presentation
}

// LockWorkStation locks Windows, like Win+L.
func LockWorkStation() error {
	if r, _, err := pLockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}

// DeviceInUse names an app that is using the camera or microphone right now
// ("" = none). Windows keeps this list for its own privacy indicator.
func DeviceInUse() string {
	for _, dev := range []string{"webcam", "microphone"} {
		base := `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\` + dev
		for _, sub := range []string{base, base + `\NonPackaged`} {
			k, err := registry.OpenKey(registry.CURRENT_USER, sub, registry.READ)
			if err != nil {
				continue
			}
			names, _ := k.ReadSubKeyNames(-1)
			k.Close()
			for _, n := range names {
				a, err := registry.OpenKey(registry.CURRENT_USER, sub+`\`+n, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				start, _, e1 := a.GetIntegerValue("LastUsedTimeStart")
				stop, _, e2 := a.GetIntegerValue("LastUsedTimeStop")
				a.Close()
				if e1 == nil && e2 == nil && start > 0 && stop == 0 {
					n = filepath.Base(strings.ReplaceAll(n, "#", `\`))
					if i := strings.IndexByte(n, '_'); i > 0 {
						n = n[:i]
					}
					return strings.TrimSuffix(n, ".exe")
				}
			}
		}
	}
	return ""
}

var (
	soundMu  sync.Mutex
	soundBuf []byte // must stay alive while Windows plays it
)

// PlayWAV plays a sound from memory without waiting for it.
func PlayWAV(b []byte) error {
	if len(b) < 44 {
		return errors.New("no sound")
	}
	soundMu.Lock()
	defer soundMu.Unlock()
	pPlaySoundW.Call(0, 0, 0) // stop the previous one before its buffer is freed
	soundBuf = b
	const async, noDefault, memory = 0x1, 0x2, 0x4
	if r, _, err := pPlaySoundW.Call(uintptr(unsafe.Pointer(&soundBuf[0])), 0, async|noDefault|memory); r == 0 {
		return err
	}
	return nil
}
