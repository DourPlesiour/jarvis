//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// AppID is the Inno Setup AppId of Jarvis (installer/jarvis.iss). Tests build
// with another one so they never touch a real installation.
var AppID = "{6F1C2B7A-3E44-4C59-9C1B-7D2A9E1F4A10}"

const (
	mutexName = `Local\Jarvis-PCControlCenter-SingleInstance`
	quitEvent = `Local\Jarvis-PCControlCenter-Quit` // understood by Jarvis 1.1.0+
	wmCommand = 0x0111
	cmdExit   = 1003 // the tray menu's "Exit Jarvis" (Jarvis 1.0.0+)
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	shell32         = windows.NewLazySystemDLL("shell32.dll")
	pFindWindowW    = user32.NewProc("FindWindowW")
	pPostMessageW   = user32.NewProc("PostMessageW")
	pMessageBoxW    = user32.NewProc("MessageBoxW")
	pShellExecuteEx = shell32.NewProc("ShellExecuteExW")
)

// WindowsPlatform talks to the real system.
type WindowsPlatform struct{}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// FindInstalls reads Inno Setup's uninstall entries (per-user and all-users)
// and the default folders.
func (WindowsPlatform) FindInstalls() []Install {
	var out []Install
	seen := map[string]bool{}
	add := func(in Install) {
		k := strings.ToLower(filepath.Clean(in.Dir))
		if in.Dir == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, in)
	}
	type src struct {
		root  registry.Key
		scope string
		view  uint32
	}
	for _, s := range []src{{registry.CURRENT_USER, "user", 0}, {registry.LOCAL_MACHINE, "machine", registry.WOW64_64KEY}, {registry.LOCAL_MACHINE, "machine", registry.WOW64_32KEY}} {
		path := `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + AppID + `_is1`
		k, err := registry.OpenKey(s.root, path, registry.QUERY_VALUE|s.view)
		if err != nil {
			continue
		}
		loc, _, _ := k.GetStringValue("InstallLocation")
		ver, _, _ := k.GetStringValue("DisplayVersion")
		k.Close()
		rootName := "HKCU"
		if s.root == registry.LOCAL_MACHINE {
			rootName = "HKLM"
		}
		add(Install{Dir: strings.TrimRight(loc, `\`), Version: ver, Scope: s.scope, UninstallKey: rootName + `\` + path})
	}
	for _, d := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Jarvis"), filepath.Join(os.Getenv("ProgramFiles"), "Jarvis")} {
		if _, err := os.Stat(filepath.Join(d, "Jarvis.exe")); err == nil {
			scope := "user"
			if strings.HasPrefix(strings.ToLower(d), strings.ToLower(os.Getenv("ProgramFiles"))) {
				scope = "machine"
			}
			add(Install{Dir: d, Scope: scope})
		}
	}
	return out
}

// IsRunning checks Jarvis's single-instance mutex.
func (WindowsPlatform) IsRunning() bool {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

// RequestClose asks Jarvis to exit the same way its tray menu does, so it
// stops its work and closes the database cleanly.
func (WindowsPlatform) RequestClose() error {
	if name, err := windows.UTF16PtrFromString(quitEvent); err == nil {
		if e, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name); err == nil {
			windows.SetEvent(e)
			windows.CloseHandle(e)
		}
	}
	cls, _ := windows.UTF16PtrFromString("JarvisMainWindow")
	hwnd, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd != 0 {
		pPostMessageW.Call(hwnd, wmCommand, cmdExit, 0)
	}
	return nil
}

// CanWrite tests whether files can be created in dir.
func (WindowsPlatform) CanWrite(dir string) bool {
	f, err := os.CreateTemp(dir, ".jarvis-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// SetDisplayVersion updates the version shown in Settings › Apps.
func (WindowsPlatform) SetDisplayVersion(in Install, version string) error {
	if in.UninstallKey == "" {
		return nil
	}
	root := registry.CURRENT_USER
	path := strings.TrimPrefix(in.UninstallKey, `HKCU\`)
	if strings.HasPrefix(in.UninstallKey, `HKLM\`) {
		root, path = registry.LOCAL_MACHINE, strings.TrimPrefix(in.UninstallKey, `HKLM\`)
	}
	k, err := registry.OpenKey(root, path, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	k.SetStringValue("DisplayVersion", version)
	return k.SetStringValue("DisplayName", "Jarvis - PC Control Center")
}

// Launch starts Jarvis without waiting for it.
func (WindowsPlatform) Launch(exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// ---------------------------------------------------------------- elevation & dialogs

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

// RunElevated starts this program again as administrator (UAC prompt) and
// waits for it, returning its exit code.
func RunElevated(args string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return -1, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(args)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	info := shellExecuteInfo{fMask: 0x00000040 /* SEE_MASK_NOCLOSEPROCESS */, lpVerb: verb, lpFile: file, lpParameters: params, lpDirectory: dir, nShow: 1}
	info.cbSize = uint32(unsafe.Sizeof(info))
	if r, _, e := pShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return -1, fmt.Errorf("administrator permission wasn't given (%v)", e)
	}
	defer windows.CloseHandle(info.hProcess)
	windows.WaitForSingleObject(info.hProcess, windows.INFINITE)
	var code uint32
	windows.GetExitCodeProcess(info.hProcess, &code)
	return int(code), nil
}

// IsAdmin reports whether the process is elevated.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// MessageBox shows a native dialog. kind: info | error | yesno | retrycancel.
func MessageBox(title, text, kind string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	flags := uintptr(0x40) // MB_ICONINFORMATION
	switch kind {
	case "error":
		flags = 0x10
	case "yesno":
		flags = 0x4 | 0x20 // MB_YESNO | MB_ICONQUESTION
	case "retrycancel":
		flags = 0x5 | 0x30 // MB_RETRYCANCEL | MB_ICONWARNING
	}
	flags |= 0x10000 // MB_SETFOREGROUND
	r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags)
	return r == 6 || r == 4 || r == 1 // IDYES, IDRETRY, IDOK
}

var _ = time.Second
