//go:build windows

package winx

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modPowrprof = windows.NewLazySystemDLL("powrprof.dll")

	procSetSuspend      = modPowrprof.NewProc("SetSuspendState")
	procSuspendAllowed  = modPowrprof.NewProc("IsPwrSuspendAllowed")
	procHiberAllowed    = modPowrprof.NewProc("IsPwrHibernateAllowed")
	procPowerScheme     = modPowrprof.NewProc("PowerGetActiveScheme")
	procPowerSetScheme  = modPowrprof.NewProc("PowerSetActiveScheme")
	procPowerReadAC     = modPowrprof.NewProc("PowerReadACValueIndex")
	procPowerWriteAC    = modPowrprof.NewProc("PowerWriteACValueIndex")
	procPowerWriteDC    = modPowrprof.NewProc("PowerWriteDCValueIndex")
	procCreateTimer     = modKernel32.NewProc("CreateWaitableTimerExW")
	procSetTimer        = modKernel32.NewProc("SetWaitableTimer")
	procCancelTimer     = modKernel32.NewProc("CancelWaitableTimer")
	procExecutionState  = modKernel32.NewProc("SetThreadExecutionState")
	procFirmwareType    = modKernel32.NewProc("GetFirmwareType")
	procPostMessage     = pmUser32.NewProc("PostMessageW")
	guidSleepSettings   = guid("238C9FA8-0AAD-41ED-83F4-97BE242C8F20")
	guidAllowWakeTimers = guid("BD3B718A-0680-4D9D-8AB2-E1D2B4AC806D")
)

func allowShutdown() error {
	var t windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t); err != nil {
		return err
	}
	defer t.Close()
	name, _ := windows.UTF16PtrFromString("SeShutdownPrivilege")
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, name, &p.Privileges[0].Luid); err != nil {
		return err
	}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	return windows.AdjustTokenPrivileges(t, false, &p, 0, nil, nil)
}

func suspend(hibernate bool) error {
	if r, _, err := procSetSuspend.Call(boolArg(hibernate), 0, 0); r&0xff == 0 {
		return fmt.Errorf("Windows couldn't do that: %v", err)
	}
	return nil
}

// PowerAction shuts down, restarts, sleeps and so on. Without force, Windows
// waits for apps with unsaved work, as the Start menu does.
func PowerAction(action string, force bool) error {
	if os.Getenv("JARVIS_NO_POWER") == "1" { // testing
		return nil
	}
	const planned = 0x80000000
	flag := uint32(0)
	if force {
		flag = windows.EWX_FORCE
	}
	switch action {
	case "shutdown", "restart", "sleep", "hibernate":
		if err := allowShutdown(); err != nil {
			return err
		}
	}
	switch action {
	case "shutdown":
		return windows.ExitWindowsEx(windows.EWX_POWEROFF|flag, planned)
	case "restart":
		return windows.ExitWindowsEx(windows.EWX_REBOOT|flag, planned)
	case "signout":
		return windows.ExitWindowsEx(windows.EWX_LOGOFF|flag, planned)
	case "sleep":
		return suspend(false)
	case "hibernate":
		return suspend(true)
	case "lock":
		return LockWorkStation()
	case "screenoff":
		const broadcast, sysCommand, monitorPower = 0xffff, 0x0112, 0xF170
		procPostMessage.Call(broadcast, sysCommand, monitorPower, 2)
		return nil
	case "bios":
		code, err := runAsAdmin("shutdown.exe", "/r /fw /t 0")
		if err == nil && code != 0 {
			err = errors.New("this computer can't open its BIOS settings from Windows")
		}
		return err
	}
	return errors.New("unknown power action")
}

func wakeTimers() (uint32, bool) {
	var scheme *windows.GUID
	if r, _, _ := procPowerScheme.Call(0, uintptr(unsafe.Pointer(&scheme))); r != 0 || scheme == nil {
		return 0, false
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(scheme)))
	var v uint32
	r, _, _ := procPowerReadAC.Call(0, uintptr(unsafe.Pointer(scheme)), uintptr(unsafe.Pointer(&guidSleepSettings)), uintptr(unsafe.Pointer(&guidAllowWakeTimers)), uintptr(unsafe.Pointer(&v)))
	return v, r == 0
}

// GetPowerAbilities reads what this computer supports.
func GetPowerAbilities() PowerAbilities {
	a := PowerAbilities{WakeTimers: "unknown"}
	r, _, _ := procSuspendAllowed.Call()
	a.Sleep = r&0xff != 0
	r, _, _ = procHiberAllowed.Call()
	a.Hibernate = r&0xff != 0
	var fw uint32
	procFirmwareType.Call(uintptr(unsafe.Pointer(&fw)))
	a.UEFI = fw == 2
	if v, ok := wakeTimers(); ok {
		a.WakeTimers = map[uint32]string{0: "off", 1: "on", 2: "important"}[v]
	}
	return a
}

// AllowWakeTimers lets scheduled wake-ups work in the current power plan.
func AllowWakeTimers() error {
	var scheme *windows.GUID
	if r, _, _ := procPowerScheme.Call(0, uintptr(unsafe.Pointer(&scheme))); r != 0 || scheme == nil {
		return errors.New("Windows didn't say which power plan is used")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(scheme)))
	for _, p := range []*windows.LazyProc{procPowerWriteAC, procPowerWriteDC} {
		if r, _, _ := p.Call(0, uintptr(unsafe.Pointer(scheme)), uintptr(unsafe.Pointer(&guidSleepSettings)), uintptr(unsafe.Pointer(&guidAllowWakeTimers)), 1); r != 0 {
			return fmt.Errorf("Windows didn't allow changing the power plan (%d)", r)
		}
	}
	procPowerSetScheme.Call(0, uintptr(unsafe.Pointer(scheme)))
	if v, ok := wakeTimers(); !ok || v != 1 {
		return errors.New("Windows kept wake timers off. Turn them on in Power Options")
	}
	return nil
}

var (
	wakeMu    sync.Mutex
	wakeTimer uintptr
)

// SetWake wakes the computer from sleep at a time; the zero time cancels it.
func SetWake(at time.Time) error {
	wakeMu.Lock()
	defer wakeMu.Unlock()
	if wakeTimer == 0 {
		if at.IsZero() {
			return nil
		}
		h, _, err := procCreateTimer.Call(0, 0, 0, 0x1F0003)
		if h == 0 {
			return err
		}
		wakeTimer = h
	}
	if at.IsZero() {
		procCancelTimer.Call(wakeTimer)
		return nil
	}
	ft := windows.NsecToFiletime(at.UnixNano())
	due := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	r, _, err := procSetTimer.Call(wakeTimer, uintptr(unsafe.Pointer(&due)), 0, 0, 0, 1)
	if r == 0 {
		return err
	}
	if err == windows.ERROR_NOT_SUPPORTED {
		return errors.New("this computer can't wake itself from sleep")
	}
	return nil
}

// StayAwake turns the screen on and restarts Windows' idle clock, so the
// computer doesn't fall asleep again right after a scheduled wake-up.
func StayAwake() { procExecutionState.Call(0x1 | 0x2) }
