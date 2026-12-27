//go:build windows

package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"jarvis/assets"
	"jarvis/internal/api/web/fonts"
	"jarvis/internal/updater"
	"jarvis/internal/winx"
)

//go:embed setup.html
var page string

var (
	user32 = windows.NewLazySystemDLL("user32.dll")

	pRegisterClassExW    = user32.NewProc("RegisterClassExW")
	pCreateWindowExW     = user32.NewProc("CreateWindowExW")
	pDefWindowProcW      = user32.NewProc("DefWindowProcW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pGetMessageW         = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessageW    = user32.NewProc("DispatchMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pPostMessageW        = user32.NewProc("PostMessageW")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pLoadImageW          = user32.NewProc("LoadImageW")
	pLoadCursorW         = user32.NewProc("LoadCursorW")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pFindWindowW         = user32.NewProc("FindWindowW")
	pSystemParametersInf = user32.NewProc("SystemParametersInfoW")
	pGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	pAdjustWindowRectEx  = user32.NewProc("AdjustWindowRectEx")
	pGetModuleHandleW    = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	pDwmSetWindowAttr    = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	pCreateSolidBrush    = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
)

const (
	wmDestroy  = 0x0002
	wmMove     = 0x0003
	wmSize     = 0x0005
	wmActivate = 0x0006
	wmClose    = 0x0010
	wmTell     = 0x8001     // messages are waiting for the page
	wmDone     = 0x8002     // close the window
	winStyle   = 0x00CA0000 // caption, system menu, minimise; not resizable
	winClass   = "JarvisSetupWindow"
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background windows.Handle
	MenuName, ClassName                *uint16
	IconSm                             windows.Handle
}

type winMsg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type window struct {
	in       *installer
	hwnd     uintptr
	chromium *edge.Chromium
	mu       sync.Mutex
	queue    []string
	busy     bool
	answer   chan bool
	st       state
	res      outcome
	code     int
}

var win *window

// tell sends an event to the page; safe from any goroutine.
func (w *window) tell(kind string, data any) {
	b, _ := json.Marshal(map[string]any{"type": kind, "data": data})
	w.mu.Lock()
	w.queue = append(w.queue, string(b))
	w.mu.Unlock()
	pPostMessageW.Call(w.hwnd, wmTell, 0, 0)
}

func (w *window) flush() {
	w.mu.Lock()
	q := w.queue
	w.queue = nil
	w.mu.Unlock()
	for _, s := range q {
		w.chromium.Eval("window.on && window.on(" + s + ")")
	}
}

// the updater reports through these
func (w *window) Step(msg string) { consoleUI{w.in.log}.Step(msg); w.tell("step", msg) }
func (w *window) Info(msg string) { consoleUI{w.in.log}.Info(msg) }

func (w *window) Confirm(title, msg string) bool { return true } // the page already asked
func (w *window) RetryCancel(title, msg string) bool {
	w.tell("ask", map[string]string{"title": title, "text": msg})
	return <-w.answer
}

func (w *window) setBusy(v bool) {
	w.mu.Lock()
	w.busy = v
	w.mu.Unlock()
}

func (w *window) isBusy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy
}

// command handles a message from the page.
func (w *window) command(raw string) {
	var c struct {
		Do     string `json:"do"`
		Choice choice `json:"choice"`
		Yes    bool   `json:"yes"`
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		return
	}
	switch c.Do {
	case "ready":
		go func() { w.st = w.in.look(); w.tell("state", w.st) }()
	case "check":
		go func() { w.tell("folder", checkDir(c.Choice.Dir, c.Choice.All)) }()
	case "browse":
		go func() {
			start := c.Choice.Dir
			for start != "" && !isDir(start) && filepath.Dir(start) != start {
				start = filepath.Dir(start)
			}
			p, err := winx.PickFolder(w.hwnd, "Where should Jarvis go?", start)
			if err != nil || p == "" {
				return
			}
			if !strings.EqualFold(filepath.Base(p), "Jarvis") {
				p = filepath.Join(p, "Jarvis") // never mix with other files
			}
			w.tell("picked", p)
			w.tell("folder", checkDir(p, c.Choice.All))
		}()
	case "start":
		if w.isBusy() {
			return
		}
		w.setBusy(true)
		go func() {
			res, err := w.in.run(w.st, c.Choice, w, func(done, total int64) { w.tell("progress", float64(done)/float64(max(total, 1))) })
			w.setBusy(false)
			if err != nil {
				w.code = 2
				w.Info("Not finished: " + err.Error())
				w.tell("failed", err.Error())
				return
			}
			w.code, w.res = 0, res
			w.Info("Done: Jarvis " + w.st.Version + " in " + res.Dir)
			w.tell("done", res)
		}()
	case "answer":
		select {
		case w.answer <- c.Yes:
		default:
		}
	case "logs":
		winx.ShellOpen(filepath.Join(w.in.o.data, "Logs"), "", "")
	case "open":
		dir := w.res.Dir
		if dir == "" {
			dir = w.st.Dir
		}
		if err := w.in.pf.Launch(filepath.Join(dir, "Jarvis.exe")); err != nil {
			w.tell("failed", "Jarvis is installed, but it didn't start: "+err.Error())
			return
		}
		pPostMessageW.Call(w.hwnd, wmDone, 0, 0)
	case "close":
		pPostMessageW.Call(w.hwnd, wmClose, 0, 0)
	}
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func wndProc(hwnd, m, wp, lp uintptr) uintptr {
	w := win
	switch uint32(m) {
	case wmSize:
		if w.chromium != nil {
			w.chromium.Resize()
		}
		return 0
	case wmMove:
		if w.chromium != nil {
			w.chromium.NotifyParentWindowPositionChanged()
		}
	case wmActivate:
		if wp&0xffff != 0 && w.chromium != nil {
			w.chromium.Focus()
		}
	case wmTell:
		if w.chromium != nil {
			w.flush()
		}
		return 0
	case wmClose:
		if w.isBusy() {
			w.tell("wait", nil) // stopping halfway would leave a mess
			return 0
		}
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDone:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

func darkMode() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

func fullPage() string {
	b64 := base64.StdEncoding.EncodeToString
	return strings.NewReplacer("{{INTER}}", b64(fonts.Inter), "{{UBUNTU}}", b64(fonts.Ubuntu), "{{ICON}}", b64(assets.Icon)).Replace(page)
}

func runWindow(in *installer) int {
	runtime.LockOSThread()
	cls, _ := windows.UTF16PtrFromString(winClass)
	if h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0); h != 0 {
		pShowWindow.Call(h, 9)
		pSetForegroundWindow.Call(h) // a second double-click shows the first window
		return 0
	}
	w := &window{in: in, answer: make(chan bool)}
	win = w
	dpi := uintptr(96)
	if r, _, _ := pGetDpiForSystem.Call(); r != 0 {
		dpi = r
	}
	hinst, _, _ := pGetModuleHandleW.Call(0)
	icon, _, _ := pLoadImageW.Call(hinst, 1, 1, 0, 0, 0x8040)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	dark := darkMode()
	back := uintptr(0xffffff)
	if dark {
		back = 0x26140b // BGR of #0b1426
	}
	brush, _, _ := pCreateSolidBrush.Call(back)
	wc := wndClassEx{WndProc: windows.NewCallback(wndProc), Instance: windows.Handle(hinst), ClassName: cls, Icon: windows.Handle(icon), IconSm: windows.Handle(icon), Cursor: windows.Handle(cursor), Background: windows.Handle(brush)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	r := struct{ L, T, R, B int32 }{0, 0, int32(900 * dpi / 96), int32(560 * dpi / 96)}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), winStyle, 0, 0)
	var work struct{ L, T, R, B int32 }
	pSystemParametersInf.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0)
	ww, wh := min(r.R-r.L, work.R-work.L), min(r.B-r.T, work.B-work.T)
	x, y := work.L+(work.R-work.L-ww)/2, work.T+(work.B-work.T-wh)/2
	title, _ := windows.UTF16PtrFromString("Jarvis Setup")
	w.hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), winStyle, uintptr(x), uintptr(y), uintptr(ww), uintptr(wh), 0, 0, hinst, 0)
	if dark {
		v := int32(1)
		pDwmSetWindowAttr.Call(w.hwnd, 20, uintptr(unsafe.Pointer(&v)), 4)
	}
	pShowWindow.Call(w.hwnd, 1)
	pSetForegroundWindow.Call(w.hwnd)

	tmp, err := os.MkdirTemp("", "jarvis-setup-view-")
	if err != nil {
		return w.dialogs()
	}
	c := edge.NewChromium()
	c.DataPath = tmp
	c.MessageCallback = w.command
	c.AcceleratorKeyCallback = func(vk uint) bool { return vk == 0x74 } // F5 would empty the page
	if !c.Embed(w.hwnd) {
		os.RemoveAll(tmp)
		pShowWindow.Call(w.hwnd, 0)
		return w.dialogs()
	}
	w.chromium = c
	if s, err := c.GetSettings(); err == nil {
		s.PutAreDevToolsEnabled(false)
		s.PutAreDefaultContextMenusEnabled(false)
		s.PutIsStatusBarEnabled(false)
		s.PutIsZoomControlEnabled(false)
	}
	c.Resize()
	c.NavigateToString(fullPage())
	c.Focus()
	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	// the page's process needs a moment to let go of its temporary files
	for i := 0; i < 20 && os.RemoveAll(tmp) != nil; i++ {
		time.Sleep(250 * time.Millisecond)
	}
	return w.code
}

// dialogs is used on PCs without WebView2: the same steps with plain Windows
// messages.
func (w *window) dialogs() int {
	st := w.in.look()
	title := "Jarvis " + st.Version
	ask := map[string]string{"install": "Install Jarvis " + st.Version + "?\n\nIt goes to " + st.Dir, "update": "Update Jarvis " + st.From + " to " + st.Version + "?\n\nYour data stays.",
		"same": "Jarvis " + st.Version + " is already installed. Install it again to repair it?"}[st.Mode]
	if ask == "" {
		updater.MessageBox(title, "A newer Jarvis ("+st.From+") is already installed. Nothing to do.", "info")
		return 0
	}
	if !updater.MessageBox(title, ask, "yesno") {
		return 1
	}
	res, err := w.in.run(st, choice{Dir: st.Dir, Desktop: true}, consoleUI{w.in.log}, func(int64, int64) {})
	if err != nil {
		updater.MessageBox(title, "Not finished: "+err.Error(), "error")
		return 2
	}
	if updater.MessageBox(title, "Jarvis "+st.Version+" is ready. Open it now?", "yesno") {
		w.in.pf.Launch(filepath.Join(res.Dir, "Jarvis.exe"))
	}
	return 0
}
