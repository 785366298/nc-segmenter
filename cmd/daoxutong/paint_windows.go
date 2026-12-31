//go:build windows && amd64

package main

import "unsafe"

var (
	beginPaint    = user.NewProc("BeginPaint")
	endPaint      = user.NewProc("EndPaint")
	clientRect    = user.NewProc("GetClientRect")
	invalidate    = user.NewProc("InvalidateRect")
	getFocus      = user.NewProc("GetFocus")
	getStock      = gdi.NewProc("GetStockObject")
	deleteObject  = gdi.NewProc("DeleteObject")
	setBkColor    = gdi.NewProc("SetBkColor")
	setBkMode     = gdi.NewProc("SetBkMode")
	setBrush      = gdi.NewProc("SetDCBrushColor")
	setPen        = gdi.NewProc("SetDCPenColor")
	roundRect     = gdi.NewProc("RoundRect")
	saveDC        = gdi.NewProc("SaveDC")
	restoreDC     = gdi.NewProc("RestoreDC")
	makePen       = gdi.NewProc("CreatePen")
	polyline      = gdi.NewProc("Polyline")
	dcBrush, _, _ = getStock.Call(18) // DC_BRUSH
	dcPen, _, _   = getStock.Call(19) // DC_PEN
	white, _, _   = getStock.Call(0)  // WHITE_BRUSH
)

type paintStruct struct {
	dc              uintptr
	erase           int32
	area            rect
	restore, update int32
	reserved        [32]byte
}

var _ [72]byte = [unsafe.Sizeof(paintStruct{})]byte{}

type painter struct {
	dc uintptr
	dpi
}

func (p painter) clear(r rect, c color) {
	setBrush.Call(p.dc, c.ref())
	fill.Call(p.dc, uintptr(unsafe.Pointer(&r)), dcBrush)
}

func (p painter) panel(r rect, radius int, bg, edge color) {
	selectObject.Call(p.dc, dcBrush)
	selectObject.Call(p.dc, dcPen)
	setBrush.Call(p.dc, bg.ref())
	setPen.Call(p.dc, edge.ref())
	diameter := uintptr(p.px(radius * 2))
	roundRect.Call(p.dc, uintptr(r.l), uintptr(r.t), uintptr(r.r), uintptr(r.b), diameter, diameter)
}

func (p painter) stroke(c color, width int, points ...point) {
	pen, _, _ := makePen.Call(0, uintptr(p.px(width)), c.ref())
	old, _, _ := selectObject.Call(p.dc, pen)
	polyline.Call(p.dc, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
	selectObject.Call(p.dc, old)
	deleteObject.Call(pen)
}

func (p painter) checkbox(r rect, checked bool) {
	if !checked {
		p.panel(r, 4, paper, muted)
		return
	}
	p.panel(r, 4, accent, accent)
	pt := func(x, y int) point { return point{r.l + int32(p.px(x)), r.t + int32(p.px(y))} }
	p.stroke(paper, 2, pt(4, 9), pt(8, 13), pt(14, 5))
}

const (
	left   = 0
	center = 1
	right  = 2
)

// Clip each cell separately. DT_NOPREFIX displays literal '&' in NC comments
// and paths. Ellipses apply to painted labels only, never to the review EDIT.
func (p painter) text(r rect, face uintptr, c color, align uintptr, s string) {
	if s == "" || r.width() <= 0 || r.height() <= 0 {
		return
	}
	selectObject.Call(p.dc, face)
	setColor.Call(p.dc, c.ref())
	setBkMode.Call(p.dc, 1)
	drawText.Call(p.dc, uintptr(unsafe.Pointer(u(s))), 0xffffffff, uintptr(unsafe.Pointer(&r)), 0x8000|0x800|0x20|0x4|align)
}

func background(dc uintptr, fg, bg color) uintptr {
	setColor.Call(dc, fg.ref())
	setBkColor.Call(dc, bg.ref())
	return white
}
