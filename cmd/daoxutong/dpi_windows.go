//go:build windows && amd64

package main

import (
	"syscall"
	"unsafe"
)

const frameStyle = 0xcf0000 | 0x2000000 // WS_OVERLAPPEDWINDOW | WS_CLIPCHILDREN

var (
	getDPI    = user.NewProc("GetDpiForWindow")
	adjustDPI = user.NewProc("AdjustWindowRectExForDpi")
	position  = user.NewProc("SetWindowPos")
)

// Called before creating any HWND, including OLE's hidden windows.
func enableDPI() {
	context := user.NewProc("SetProcessDpiAwarenessContext")
	if context.Find() == nil {
		if ok, _, _ := context.Call(^uintptr(3)); ok != 0 { // PER_MONITOR_AWARE_V2
			return
		}
	}
	user.NewProc("SetProcessDPIAware").Call()
}

func windowDPI(h uintptr) dpi {
	if h != 0 && getDPI.Find() == nil {
		if v, _, _ := getDPI.Call(h); v > 0 {
			return dpi(v)
		}
	}
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	v, _, _ := gdi.NewProc("GetDeviceCaps").Call(dc, 88) // LOGPIXELSX
	if v == 0 {
		return 96
	}
	return dpi(v)
}

// WM_GETMINMAXINFO deals in outer window pixels, not client dimensions.
func frameSize(d dpi, width, height int) point {
	r := bounds(0, 0, d.px(width), d.px(height))
	var ok uintptr
	if adjustDPI.Find() == nil {
		ok, _, _ = adjustDPI.Call(uintptr(unsafe.Pointer(&r)), frameStyle, 0, 0, uintptr(d))
	}
	if ok == 0 {
		user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&r)), frameStyle, 0, 0)
	}
	return point{r.r - r.l, r.b - r.t}
}

func initialFrame(d dpi) rect {
	size := frameSize(d, 1160, 760)
	var work rect
	ok, _, _ := user.NewProc("SystemParametersInfoW").Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	if ok == 0 {
		return rect{0, 0, size.x, size.y}
	}
	w, h := min(work.width(), int(size.x)), min(work.height(), int(size.y))
	return bounds(int(work.l)+(work.width()-w)/2, int(work.t)+(work.height()-h)/2, w, h)
}

type faces struct {
	small, normal, label, heading, title uintptr
}

func newFaces(d dpi) faces {
	return faces{font(d.px(13), 400), font(d.px(15), 400), font(d.px(15), 600),
		font(d.px(17), 600), font(d.px(23), 700)}
}

func (f faces) release() {
	for _, h := range []uintptr{f.small, f.normal, f.label, f.heading, f.title} {
		if h != 0 {
			deleteObject.Call(h)
		}
	}
}

func (a *window) resizeFonts(d dpi) {
	old := a.faces
	a.dpi = d
	a.faces = newFaces(d)
	for id, h := range a.controls {
		if h == 0 {
			continue
		}
		face := a.normal
		if id == statusID {
			face = a.small
		}
		msg(h, 0x30, face, 0) // WM_SETFONT
	}
	msg(a.controls[listID], 0x1a0, 0, uintptr(d.rowHeight())) // LB_SETITEMHEIGHT
	old.release()
}

func (a *window) changeDPI(d dpi, suggested rect) {
	if a.controls[writeID] == 0 {
		return
	}
	a.resizeFonts(d)
	position.Call(a.main, 0, uintptr(suggested.l), uintptr(suggested.t),
		uintptr(suggested.width()), uintptr(suggested.height()), 0x14) // no activation or Z order change
	a.layout()
}

// Windows 11 can color the native caption without replacing its hit testing,
// system menu or snap buttons. Older Windows simply keeps the system caption.
func styleCaption(h uintptr) {
	lib, _, _ := kernel.NewProc("LoadLibraryExW").Call(uintptr(unsafe.Pointer(u("dwmapi.dll"))), 0, 0x800)
	if lib == 0 {
		return
	}
	defer syscall.FreeLibrary(syscall.Handle(lib))
	setAttr, err := syscall.GetProcAddress(syscall.Handle(lib), "DwmSetWindowAttribute")
	if err != nil {
		return
	}
	for i, c := range []color{paper, ink} {
		value := uint32(c.ref())
		syscall.SyscallN(setAttr, h, uintptr(35+i), uintptr(unsafe.Pointer(&value)), 4)
	}
}
