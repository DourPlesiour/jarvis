//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"jarvis/internal/api"
	"jarvis/internal/app"
	"jarvis/internal/winx"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	pRegisterClassExW    = user32.NewProc("RegisterClassExW")
	pCreateWindowExW     = user32.NewProc("CreateWindowExW")
	pDefWindowProcW      = user32.NewProc("DefWindowProcW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pUpdateWindow        = user32.NewProc("UpdateWindow")
	pGetMessageW         = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessageW    = user32.NewProc("DispatchMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pPostMessageW        = user32.NewProc("PostMessageW")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pLoadImageW          = user32.NewProc("LoadImageW")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pIsIconic            = user32.NewProc("IsIconic")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenuW         = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pSystemParametersInf = user32.NewProc("SystemParametersInfoW")
	pGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pMessageBoxW         = user32.NewProc("MessageBoxW")
	pShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	pDwmSetWindowAttr    = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmActivate      = 0x0006
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmCommand       = 0x0111
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmApp           = 0x8000
	wmTray          = wmApp + 1
	wmShowMain      = wmApp + 2
	wmNavigate      = wmApp + 3
	nimAdd          = 0
	nimModify       = 1
	nimDelete       = 2
	nifMessage      = 1
	nifIcon         = 2
	nifTip          = 4
	nifInfo         = 0x10
	niifInfo        = 1
	swHide          = 0
	swShow          = 5
	swRestore       = 9
	swShowNormal    = 1
	tpmRightButton  = 0x0002
	tpmReturnCmd    = 0x0100
	mfString        = 0
	mfSeparator     = 0x800
	cmdOpen         = 1001
	cmdTransfer     = 1002
	cmdExit         = 1003
	cmdBreakNow     = 1004
	cmdBreakPause   = 1005
	cmdPower        = 1006
	cmdCancelPower  = 1007
	wsOverlappedWin = 0x00CF0000
	cwUseDefault    = 0x80000000
	imageIcon       = 1
	lrDefaultSize   = 0x40
	lrShared        = 0x8000
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     uintptr
}

type minMaxInfo struct {
	Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize struct{ X, Y int32 }
}

type host struct {
	a        *app.App
	srv      *api.Server
	hwnd     uintptr
	chromium *edge.Chromium
	icon     uintptr
	tray     notifyIconData
	trayOn   bool
	quitting bool
	mu       sync.Mutex
	pending  string
}

var theHost *host

func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

func messageBox(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x40)
}

// singleInstance returns false (after asking the running copy to show itself)
// if Jarvis is already running.
func singleInstance(start) bool {
	name, _ := windows.UTF16PtrFromString(`Local\Jarvis-PCControlCenter-SingleInstance`)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		ev, _ := windows.UTF16PtrFromString(`Local\Jarvis-PCControlCenter-Show`)
		if e, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, ev); err == nil {
			windows.SetEvent(e)
			windows.CloseHandle(e)
		}
		return false
	}
	_ = h // keep the mutex for the process lifetime
	return true
}

// listenQuitEvent lets the updater ask Jarvis to exit cleanly (like Exit in
// the tray menu), so the database is closed before files are replaced.
func (h *host) listenQuitEvent() {
	ev, _ := windows.UTF16PtrFromString(`Local\Jarvis-PCControlCenter-Quit`)
	e, err := windows.CreateEvent(nil, 0, 0, ev)
	if err != nil {
		return
	}
	for {
		if s, _ := windows.WaitForSingleObject(e, windows.INFINITE); s == windows.WAIT_OBJECT_0 {
			pPostMessageW.Call(h.hwnd, wmCommand, cmdExit, 0)
		}
	}
}

func (h *host) listenShowEvent() {
	ev, _ := windows.UTF16PtrFromString(`Local\Jarvis-PCControlCenter-Show`)
	e, err := windows.CreateEvent(nil, 0, 0, ev)
	if err != nil {
		return
	}
	for {
		if s, _ := windows.WaitForSingleObject(e, windows.INFINITE); s == windows.WAIT_OBJECT_0 {
			pPostMessageW.Call(h.hwnd, wmShowMain, 0, 0)
		}
	}
}

func wndProc(hwnd, m, wp, lp uintptr) uintptr {
	h := theHost
	switch uint32(m) {
	case wmSize:
		if h.chromium != nil {
			h.chromium.Resize()
		}
		return 0
	case wmMove:
		if h.chromium != nil {
			h.chromium.NotifyParentWindowPositionChanged()
		}
	case wmActivate:
		if wp != 0 && h.chromium != nil {
			h.chromium.Focus()
		}
	case wmGetMinMaxInfo:
		mmi := (*minMaxInfo)(unsafe.Pointer(lp))
		mmi.MinTrackSize.X, mmi.MinTrackSize.Y = int32(scale(940)), int32(scale(600))
		return 0
	case wmClose:
		set := h.a.Settings.Get()
		if !h.quitting && set.CloseToTray && h.trayOn {
			pShowWindow.Call(hwnd, swHide)
			h.balloonOnce()
			return 0
		}
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		h.removeTray()
		pPostQuitMessage.Call(0)
		return 0
	case wmShowMain:
		h.showMain("")
		return 0
	case wmNavigate:
		h.mu.Lock()
		hash := h.pending
		h.mu.Unlock()
		h.showMain(hash)
		return 0
	case wmBreakShow:
		h.showBreak()
		return 0
	case wmBreakHide:
		h.hideBreak()
		return 0
	case wmTray:
		switch uint32(lp) {
		case wmLButtonUp, wmLButtonDblClk:
			h.showMain("")
		case wmRButtonUp:
			h.trayMenu()
		}
		return 0
	case wmCommand:
		switch uint32(wp & 0xffff) {
		case cmdOpen:
			h.showMain("")
		case cmdTransfer:
			h.showMain("transfer")
		case cmdPower:
			h.showMain("power")
		case cmdCancelPower:
			h.a.Power.Cancel()
		case cmdBreakNow:
			go h.a.Breaks.TakeNow()
		case cmdBreakPause:
			if h.a.Breaks.Status().PausedUntil != "" {
				h.a.Breaks.Pause(0)
			} else {
				h.a.Breaks.Pause(time.Hour)
			}
		case cmdExit:
			h.quitting = true
			pDestroyWindow.Call(hwnd)
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

var dpi uintptr = 96

func scale(v int) uintptr { return uintptr(v) * dpi / 96 }

func (h *host) showMain(page string) {
	if visible, _, _ := pIsWindowVisible.Call(h.hwnd); visible == 0 {
		pShowWindow.Call(h.hwnd, swShow)
	}
	if iconic, _, _ := pIsIconic.Call(h.hwnd); iconic != 0 {
		pShowWindow.Call(h.hwnd, swRestore)
	}
	pSetForegroundWindow.Call(h.hwnd)
	if page != "" && h.chromium != nil {
		h.chromium.Eval(`window.jarvisNavigate && window.jarvisNavigate(` + "`" + page + "`" + `)`)
	}
}

func (h *host) trayMenu() {
	menu, _, _ := pCreatePopupMenu.Call()
	add := func(id uintptr, text string) {
		t, _ := windows.UTF16PtrFromString(text)
		pAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(t)))
	}
	add(cmdOpen, "Open Jarvis")
	add(cmdTransfer, "Wireless Transfer")
	if p := h.a.Power.Pending(); p != nil {
		add(cmdCancelPower, fmt.Sprintf("Cancel: %s in %d seconds", strings.ToLower(p.Label), p.SecondsLeft))
	} else {
		add(cmdPower, "Power and schedule")
	}
	pAppendMenuW.Call(menu, mfSeparator, 0, 0)
	add(cmdBreakNow, "Take an eye break now")
	if h.a.Breaks.Status().PausedUntil != "" {
		add(cmdBreakPause, "Resume breaks and reminders")
	} else {
		add(cmdBreakPause, "Pause breaks for 1 hour")
	}
	pAppendMenuW.Call(menu, mfSeparator, 0, 0)
	add(cmdExit, "Exit Jarvis")
	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(h.hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, h.hwnd, 0)
	pDestroyMenu.Call(menu)
	if cmd != 0 {
		pPostMessageW.Call(h.hwnd, wmCommand, cmd, 0)
	}
}

func (h *host) addTray() {
	if h.trayOn {
		return
	}
	h.tray = notifyIconData{Wnd: h.hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: h.icon}
	h.tray.Size = uint32(unsafe.Sizeof(h.tray))
	copyUTF16(h.tray.Tip[:], "Jarvis — PC Control Center")
	if r, _, _ := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&h.tray))); r != 0 {
		h.trayOn = true
	}
}

func (h *host) removeTray() {
	if h.trayOn {
		pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&h.tray)))
		h.trayOn = false
	}
}

var balloonShown bool

func (h *host) balloonOnce() {
	if balloonShown {
		return
	}
	balloonShown = true
	h.notify("Jarvis is still running", "Jarvis keeps running in the system tray. Right-click its icon to exit.")
}

// notify shows a tray balloon (Windows shows it as a toast notification).
func (h *host) notify(title, text string) {
	if !h.trayOn {
		return
	}
	n := h.tray
	n.Flags = nifInfo
	n.InfoFlags = niifInfo
	copyUTF16(n.InfoTitle[:], title)
	copyUTF16(n.Info[:], text)
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&n)))
}

func (h *host) setDark(dark bool) {
	v := int32(0)
	if dark {
		v = 1
	}
	pDwmSetWindowAttr.Call(h.hwnd, 20, uintptr(unsafe.Pointer(&v)), 4)
}

func runHost(a *app.App, srv *api.Server, minimized bool) {
	runtime.LockOSThread()
	h := &host{a: a, srv: srv}
	theHost = h
	if r, _, _ := pGetDpiForSystem.Call(); r != 0 {
		dpi = r
	}
	hinst, _, _ := pGetModuleHandleW.Call(0)
	h.icon, _, _ = pLoadImageW.Call(hinst, 1, imageIcon, 0, 0, lrDefaultSize|lrShared)
	cls, _ := windows.UTF16PtrFromString("JarvisMainWindow")
	wc := wndClassEx{WndProc: windows.NewCallback(wndProc), Instance: windows.Handle(hinst), ClassName: cls, Icon: windows.Handle(h.icon), IconSm: windows.Handle(h.icon)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	// size to 80% of the work area, at most 1440x900 (scaled)
	var work struct{ L, T, R, B int32 }
	pSystemParametersInf.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0)
	w, ht := scale(1440), scale(900)
	if ww := uintptr(work.R-work.L) * 9 / 10; w > ww && ww > 0 {
		w = ww
	}
	if wh := uintptr(work.B-work.T) * 9 / 10; ht > wh && wh > 0 {
		ht = wh
	}
	x := uintptr(work.L) + (uintptr(work.R-work.L)-w)/2
	y := uintptr(work.T) + (uintptr(work.B-work.T)-ht)/2
	title, _ := windows.UTF16PtrFromString("Jarvis — PC Control Center")
	h.hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), wsOverlappedWin, x, y, w, ht, 0, 0, hinst, 0)
	a.OwnerHWND = func() uintptr { return h.hwnd }
	set := a.Settings.Get()
	if set.TrayEnabled || minimized {
		h.addTray()
	}
	a.HostNotify = func(title, text string) { h.notify(title, text) }
	a.ShowPage = func(page string) {
		h.mu.Lock()
		h.pending = page
		h.mu.Unlock()
		pPostMessageW.Call(h.hwnd, wmNavigate, 0, 0)
	}
	h.hookBreaks()
	srv.SetDarkTitleBar = h.setDark
	go h.listenShowEvent()
	go h.listenQuitEvent()
	if !minimized {
		pShowWindow.Call(h.hwnd, swShowNormal)
		pUpdateWindow.Call(h.hwnd)
	}
	h.chromium = edge.NewChromium()
	h.chromium.DataPath = a.Paths.WebViewDir
	if !h.chromium.Embed(h.hwnd) {
		h.chromium = nil
		a.Log.Printf("WebView2 runtime unavailable; opening the interface in the default browser")
		messageBox("Jarvis", "Jarvis needs the Microsoft Edge WebView2 Runtime, which is normally part of Windows 11.\n\nJarvis will open in your web browser instead. To fix this permanently, install the WebView2 Runtime from Microsoft (search \"WebView2 Runtime download\").")
		winx.ShellOpen(srv.URL(), "", "")
		h.addTray()
		pShowWindow.Call(h.hwnd, swHide)
	} else {
		if s, err := h.chromium.GetSettings(); err == nil {
			debug := os.Getenv("JARVIS_DEBUG") == "1"
			s.PutAreDevToolsEnabled(debug)
			s.PutAreDefaultContextMenusEnabled(debug)
			s.PutIsStatusBarEnabled(false)
			s.PutIsZoomControlEnabled(true)
		}
		h.chromium.Resize()
		h.chromium.Navigate(srv.URL())
	}
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	h.removeTray()
	_ = syscall.EINVAL
}
