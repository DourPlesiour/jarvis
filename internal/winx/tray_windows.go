//go:build windows

package winx

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const trayKey = `Control Panel\NotifyIconSettings`

var (
	procTrayRect     = modShell32.NewProc("Shell_NotifyIconGetRect")
	procFindWindowEx = pmUser32.NewProc("FindWindowExW")
	procAppUserModel = modKernel32.NewProc("GetApplicationUserModelId")
)

type trayID struct {
	Size uint32
	Hwnd uintptr
	ID   uint32
	GUID windows.GUID
}

func trayVisible(hwnd uintptr, id uint32, g windows.GUID) bool {
	t := trayID{Hwnd: hwnd, ID: id, GUID: g}
	t.Size = uint32(unsafe.Sizeof(t))
	var rc [4]int32
	r, _, _ := procTrayRect.Call(uintptr(unsafe.Pointer(&t)), uintptr(unsafe.Pointer(&rc)))
	return int32(r) >= 0
}

// windowsByProcess lists every window, hidden and message-only ones included.
func windowsByProcess() map[uint32][]uintptr {
	out := map[uint32][]uintptr{}
	for _, parent := range []uintptr{0, ^uintptr(2)} { // the desktop, and HWND_MESSAGE (-3)
		var h uintptr
		for i := 0; i < 20000; i++ {
			h, _, _ = procFindWindowEx.Call(parent, h, 0, 0)
			if h == 0 {
				break
			}
			var pid uint32
			windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
			out[pid] = append(out[pid], h)
		}
	}
	return out
}

// expandKnownFolder turns {guid}\Steam\steam.exe into a full path.
func expandKnownFolder(p string) string {
	if !strings.HasPrefix(p, "{") {
		return p
	}
	i := strings.Index(p, "}")
	if i < 0 {
		return p
	}
	g, err := windows.GUIDFromString(p[:i+1])
	if err != nil {
		return p
	}
	dir, err := windows.KnownFolderPath((*windows.KNOWNFOLDERID)(&g), 0)
	if err != nil {
		return p
	}
	return filepath.Join(dir, p[i+1:])
}

// TrayIcons lists the icons that are in the tray now. Windows remembers every
// icon it has ever seen; only those a running program still shows are returned.
func TrayIcons() ([]TrayIcon, error) {
	root, err := registry.OpenKey(registry.CURRENT_USER, trayKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, errors.New("this version of Windows doesn't share its tray icons")
	}
	defer root.Close()
	keys, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	procs, err := Processes()
	if err != nil {
		return nil, err
	}
	pids := map[string][]uint32{}
	for _, p := range procs {
		if p.Path != "" {
			l := strings.ToLower(p.Path)
			pids[l] = append(pids[l], p.PID)
		}
	}
	wins := windowsByProcess()
	out := []TrayIcon{}
	for _, key := range keys {
		k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		raw, _, _ := k.GetStringValue("ExecutablePath")
		t := TrayIcon{Key: key, Path: expandKnownFolder(raw)}
		t.Tip, _, _ = k.GetStringValue("InitialTooltip")
		t.Icon, _, _ = k.GetBinaryValue("IconSnapshot")
		shown, _, _ := k.GetIntegerValue("IsPromoted")
		t.Shown = shown == 1
		uid, _, uidErr := k.GetIntegerValue("UID")
		gs, _, _ := k.GetStringValue("IconGuid")
		k.Close()
		owners := pids[strings.ToLower(t.Path)]
		if len(owners) == 0 || strings.EqualFold(filepath.Base(t.Path), "explorer.exe") {
			continue
		}
		live := false
		if g, err := windows.GUIDFromString(gs); err == nil {
			live = trayVisible(0, 0, g)
		} else if uidErr == nil {
			for _, pid := range owners {
				for _, h := range wins[pid] {
					if live = trayVisible(h, uint32(uid), windows.GUID{}); live {
						break
					}
				}
				if live {
					break
				}
			}
		}
		if !live {
			continue
		}
		t.Tip = strings.TrimSpace(strings.Trim(t.Tip, "\u202a\u202c"))
		file := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
		t.Name = strings.TrimSpace(FileVersion(t.Path).Description)
		if t.Name == "" || strings.EqualFold(t.Name, file) { // no real name: the icon's own text says more
			if tip, _, _ := strings.Cut(t.Tip, "\n"); tip != "" && len(tip) < 40 {
				t.Name = strings.TrimSpace(tip)
			} else {
				t.Name = file
			}
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// SetTrayShown moves an icon onto the taskbar or behind the arrow.
func SetTrayShown(key string, on bool) error {
	if key == "" || strings.Trim(key, "0123456789") != "" {
		return errors.New("unknown icon")
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, trayKey+`\`+key, registry.SET_VALUE)
	if err != nil {
		return errors.New("Windows doesn't know that icon any more")
	}
	defer k.Close()
	v := uint32(0)
	if on {
		v = 1
	}
	return k.SetDWordValue("IsPromoted", v)
}

// OpenProgram brings a running program's window up by starting it again, as
// clicking its shortcut does. Store apps are started by their own name.
func OpenProgram(path string) error {
	procs, err := Processes()
	if err != nil {
		return err
	}
	for _, p := range procs {
		if !strings.EqualFold(p.Path, path) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 512)
		n := uint32(len(buf))
		r, _, _ := procAppUserModel.Call(uintptr(h), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0])))
		windows.CloseHandle(h)
		if r == 0 {
			return ShellOpen(`shell:AppsFolder\`+windows.UTF16ToString(buf), "", "")
		}
	}
	return ShellOpen(path, "", filepath.Dir(path))
}
