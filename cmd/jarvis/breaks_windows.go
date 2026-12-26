//go:build windows

package main

import (
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"jarvis/internal/wellbeing"
)

// The eye break covers every monitor with a calm dark screen and gives it back
// by itself. It is a nudge, not a lock: Windows can't unlock itself, so a real
// lock (an option in Tools › Breaks) needs you to sign in again.

var (
	gdi32 = windows.NewLazySystemDLL("gdi32.dll")

	pEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	pSetLayeredAttrs     = user32.NewProc("SetLayeredWindowAttributes")
	pSetTimer            = user32.NewProc("SetTimer")
	pBeginPaint          = user32.NewProc("BeginPaint")
	pEndPaint            = user32.NewProc("EndPaint")
	pInvalidateRect      = user32.NewProc("InvalidateRect")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pFillRect            = user32.NewProc("FillRect")
	pDrawTextW           = user32.NewProc("DrawTextW")
	pLoadCursorW         = user32.NewProc("LoadCursorW")
	pRegisterHotKey      = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey    = user32.NewProc("UnregisterHotKey")
	pGetForegroundWindow = user32.NewProc("GetForegroundWindow")

	pCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBmp = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject        = gdi32.NewProc("SelectObject")
	pDeleteObject        = gdi32.NewProc("DeleteObject")
	pDeleteDC            = gdi32.NewProc("DeleteDC")
	pBitBlt              = gdi32.NewProc("BitBlt")
	pCreateSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	pCreatePen           = gdi32.NewProc("CreatePen")
	pRoundRect           = gdi32.NewProc("RoundRect")
	pCreateFontW         = gdi32.NewProc("CreateFontW")
	pSetTextColor        = gdi32.NewProc("SetTextColor")
	pSetBkMode           = gdi32.NewProc("SetBkMode")
)

const (
	wmBreakShow = wmApp + 10
	wmBreakHide = wmApp + 11
	wmPaint     = 0x000F
	wmEraseBkgd = 0x0014
	wmKeyDown   = 0x0100
	wmTimer     = 0x0113
	wmHotkey    = 0x0312
	vkEscape    = 0x1B
)

type rect struct{ L, T, R, B int32 }

type paintStruct struct {
	DC        uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type breakScreen struct {
	windows []uintptr
	b       wellbeing.Break
	alpha   int
	before  uintptr // the window you were using
}

var (
	screen       breakScreen
	breakClass   = windows.StringToUTF16Ptr("JarvisBreakWindow")
	registerOnce sync.Once
	monitors     []rect
	enumMonitors = windows.NewCallback(func(_, _, r, _ uintptr) uintptr {
		monitors = append(monitors, *(*rect)(unsafe.Pointer(r)))
		return 1
	})
)

// hookBreaks connects the break timer to this window.
func (h *host) hookBreaks() {
	h.a.Breaks.Show = func(wellbeing.Break) { pPostMessageW.Call(h.hwnd, wmBreakShow, 0, 0) }
	h.a.Breaks.Hide = func() { pPostMessageW.Call(h.hwnd, wmBreakHide, 0, 0) }
}

// showBreak runs on the window thread.
func (h *host) showBreak() {
	cur := h.a.Breaks.Current()
	if cur == nil || len(screen.windows) > 0 {
		return
	}
	hinst, _, _ := pGetModuleHandleW.Call(0)
	registerOnce.Do(func() {
		arrow, _, _ := pLoadCursorW.Call(0, 32512)
		wc := wndClassEx{WndProc: windows.NewCallback(breakProc), Instance: windows.Handle(hinst), ClassName: breakClass, Cursor: windows.Handle(arrow)}
		wc.Size = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	monitors = nil
	pEnumDisplayMonitors.Call(0, 0, enumMonitors, 0)
	screen = breakScreen{b: *cur}
	screen.before, _, _ = pGetForegroundWindow.Call()
	title := windows.StringToUTF16Ptr("Eye break")
	for _, m := range monitors {
		const topmost, toolWindow, layered, popup = 0x8, 0x80, 0x80000, 0x80000000
		w, _, err := pCreateWindowExW.Call(topmost|toolWindow|layered, uintptr(unsafe.Pointer(breakClass)), uintptr(unsafe.Pointer(title)), popup,
			uintptr(m.L), uintptr(m.T), uintptr(m.R-m.L), uintptr(m.B-m.T), 0, 0, hinst, 0)
		if w == 0 {
			h.a.Log.Printf("eye break: %v", err)
			continue
		}
		screen.windows = append(screen.windows, w)
		pSetLayeredAttrs.Call(w, 0, 0, 2)
		pShowWindow.Call(w, swShow)
	}
	if len(screen.windows) == 0 {
		return
	}
	first := screen.windows[0]
	pSetForegroundWindow.Call(first)
	pSetTimer.Call(first, 1, 30, 0)
	if cur.CanSkip {
		pRegisterHotKey.Call(first, 1, 0, vkEscape)
	}
}

// hideBreak gives the screen back.
func (h *host) hideBreak() {
	if len(screen.windows) == 0 {
		return
	}
	list, before := screen.windows, screen.before
	screen = breakScreen{}
	pUnregisterHotKey.Call(list[0], 1)
	for _, w := range list {
		pDestroyWindow.Call(w)
	}
	if before != 0 {
		pSetForegroundWindow.Call(before)
	}
}

func breakProc(hwnd, m, wp, lp uintptr) uintptr {
	h := theHost
	switch uint32(m) {
	case wmEraseBkgd:
		return 1
	case wmPaint:
		paintBreak(hwnd)
		return 0
	case wmTimer:
		// The engine decides when it is over; this also covers a lost message.
		if h.a.Breaks.Current() == nil {
			h.hideBreak()
			return 0
		}
		if screen.alpha < 255 {
			if screen.alpha = min(255, screen.alpha+17); screen.alpha == 255 {
				pSetTimer.Call(hwnd, 1, 200, 0)
			}
			for _, w := range screen.windows {
				pSetLayeredAttrs.Call(w, 0, uintptr(screen.alpha), 2)
			}
		}
		for _, w := range screen.windows {
			pInvalidateRect.Call(w, 0, 0)
		}
		return 0
	case wmClose:
		h.a.Breaks.Skip()
		return 0
	case wmHotkey:
		h.a.Breaks.Skip()
		return 0
	case wmKeyDown:
		if wp == vkEscape {
			h.a.Breaks.Skip()
		}
		return 0
	case wmLButtonUp:
		var c rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&c)))
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		if b := skipButton(c); x >= b.L && x < b.R && y >= b.T && y < b.B {
			h.a.Breaks.Skip()
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

// px sizes everything from the height of the monitor, so it looks the same on
// a laptop and a 4K screen.
func px(c rect, v int) int32 { return int32(v) * min(c.B-c.T, (c.R-c.L)*3/4) / 1080 }

func skipButton(c rect) rect {
	mid, y := (c.L+c.R)/2, c.B/2+px(c, 330)
	return rect{mid - px(c, 100), y, mid + px(c, 100), y + px(c, 56)}
}

func rgb(r, g, b uint32) uintptr { return uintptr(r | g<<8 | b<<16) }

func paintBreak(hwnd uintptr) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var ps paintStruct
	dc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var c rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&c)))
	mem, _, _ := pCreateCompatibleDC.Call(dc)
	bmp, _, _ := pCreateCompatibleBmp.Call(dc, uintptr(c.R), uintptr(c.B))
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer func() {
		pBitBlt.Call(dc, 0, 0, uintptr(c.R), uintptr(c.B), mem, 0, 0, 0x00CC0020)
		pSelectObject.Call(mem, old)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mem)
	}()
	fill := func(r rect, col uintptr) {
		br, _, _ := pCreateSolidBrush.Call(col)
		pFillRect.Call(mem, uintptr(unsafe.Pointer(&r)), br)
		pDeleteObject.Call(br)
	}
	fill(c, rgb(14, 20, 30))
	pSetBkMode.Call(mem, 1)
	face := windows.StringToUTF16Ptr("Segoe UI")
	text := func(s string, y, size, weight int, col uintptr) {
		f, _, _ := pCreateFontW.Call(uintptr(-px(c, size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
		prev, _, _ := pSelectObject.Call(mem, f)
		pSetTextColor.Call(mem, col)
		r := rect{0, c.B/2 + px(c, y), c.R, c.B/2 + px(c, y+size*3/2)}
		u, _ := windows.UTF16FromString(s)
		pDrawTextW.Call(mem, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), 0x1|0x4|0x20|0x800)
		pSelectObject.Call(mem, prev)
		pDeleteObject.Call(f)
	}
	b := screen.b
	left := time.Until(b.Until)
	secs := max(0, int((left+999*time.Millisecond)/time.Second))
	count := fmt.Sprint(secs)
	if secs >= 60 {
		count = fmt.Sprintf("%d:%02d", secs/60, secs%60)
	}
	white, soft, accent := rgb(240, 245, 250), rgb(150, 164, 182), rgb(98, 170, 255)
	text("EYE BREAK", -330, 24, 600, accent)
	text("Look at something far away", -270, 62, 600, white)
	text("About 6 metres or more. A window is perfect. Blink slowly.", -160, 28, 400, soft)
	text(count, -70, 170, 300, white)
	mid, half, y, th := c.R/2, px(c, 260), c.B/2+px(c, 220), max(3, px(c, 6))
	fill(rect{mid - half, y, mid + half, y + th}, rgb(36, 46, 62))
	if total := time.Duration(b.Seconds) * time.Second; total > 0 {
		done := 1 - float64(max(0, left))/float64(total)
		fill(rect{mid - half, y, mid - half + int32(float64(2*half)*min(1, done)), y + th}, accent)
	}
	if b.CanSkip {
		r := skipButton(c)
		pen, _, _ := pCreatePen.Call(0, uintptr(max(1, px(c, 2))), rgb(58, 72, 94))
		br, _, _ := pCreateSolidBrush.Call(rgb(22, 30, 43))
		p0, _, _ := pSelectObject.Call(mem, pen)
		b0, _, _ := pSelectObject.Call(mem, br)
		pRoundRect.Call(mem, uintptr(r.L), uintptr(r.T), uintptr(r.R), uintptr(r.B), uintptr(px(c, 20)), uintptr(px(c, 20)))
		pSelectObject.Call(mem, p0)
		pSelectObject.Call(mem, b0)
		pDeleteObject.Call(pen)
		pDeleteObject.Call(br)
		text("Skip (Esc)", 340, 24, 400, soft)
	}
}
