//go:build windows && amd64

package main

import (
	"syscall"
	"unsafe"
)

var (
	setProc    = user.NewProc("SetWindowLongPtrW")
	callProc   = user.NewProc("CallWindowProcW")
	controlID  = user.NewProc("GetDlgCtrlID")
	enabled    = user.NewProc("IsWindowEnabled")
	parent     = user.NewProc("GetParent")
	buttonProc = syscall.NewCallback(buttonProcedure)
	// All HWNDs live on the locked UI thread.
	buttonProcs = make(map[uintptr]uintptr)
)

// Subclass only the paint path. BS_OWNERDRAW would replace the dialog's
// BS_DEFPUSHBUTTON and the options' BS_AUTOCHECKBOX button type.
func styleButton(h uintptr) {
	if h != 0 {
		if prev, _, _ := setProc.Call(h, ^uintptr(3), buttonProc); prev != 0 {
			buttonProcs[h] = prev
		}
	}
}

func buttonProcedure(h uintptr, id uint32, w, l uintptr) uintptr {
	switch id {
	case 0xf: // WM_PAINT
		var ps paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		defer endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 {
			paintButton(h, dc)
		}
		return 0
	case 0x318: // WM_PRINTCLIENT
		paintButton(h, w)
		return 0
	case 0x14: // WM_ERASEBKGND
		return 1
	}
	result, _, _ := callProc.Call(buttonProcs[h], h, uintptr(id), w, l)
	switch id {
	case 0x82: // WM_NCDESTROY
		delete(buttonProcs, h)
	case 7, 8, 10, 0xf1, 0xf3, 0xf4: // focus, enable, BM_SETCHECK/SETSTATE/SETSTYLE
		invalidate.Call(h, 0, 0)
	}
	return result
}

func paintButton(h, dc uintptr) {
	saved, _, _ := saveDC.Call(dc)
	defer restoreDC.Call(dc, saved)
	var r rect
	clientRect.Call(h, uintptr(unsafe.Pointer(&r)))
	id, _, _ := controlID.Call(h)
	active, _, _ := enabled.Call(h)
	owner, _, _ := parent.Call(h)
	ownerActive, _, _ := enabled.Call(owner)
	disabled := active == 0 || ownerActive == 0
	state := msg(h, 0xf2, 0, 0) // BM_GETSTATE
	pressed, focused := state&4 != 0, state&8 != 0
	p := painter{dc, windowDPI(h)}
	p.clear(r, paper)
	face := msg(h, 0x31, 0, 0) // use the dialog manager's scaled font in the modal
	if id == stopID || id == renumberID {
		if focused {
			p.panel(r, 6, paper, blueEdge)
		}
		p.checkbox(bounds(p.px(5), (r.height()-p.px(18))/2, p.px(18), p.px(18)), state&1 != 0)
		r.l += int32(p.px(30))
		p.text(r, face, buttonColors(false, pressed, disabled).text, left, read(h))
		return
	}
	primary := primaryAction(id, len(app.rows) == 0)
	style := buttonColors(primary, pressed, disabled)
	if focused && !disabled {
		p.panel(r, 7, accent, accent)
		r = r.inset(p.px(2), p.px(2))
		p.panel(r, 5, paper, paper)
		r = r.inset(p.px(1), p.px(1))
	}
	p.panel(r, 6, style.fill, style.edge)
	if primary {
		face = app.label
	}
	p.text(r, face, style.text, center, read(h))
}
