package main

// Win32 control IDs. Keep the document and review pages in their original
// command groups. A zero rectangle means the control is off this page.
const (
	openID = iota + 3
	clearID
	zLabel
	zID
	applyID
	numberLabel
	numberID
	stopID
	renumberID
	listID
	detailID
	statusID
	exportID
	mergeID
	reviewID
	cancelID
	writeID
)

type dpi int

func (d dpi) px(n int) int { return (n*int(d) + 48) / 96 }

const minWidth, minHeight = 656, 376

// Same signed coordinates as a Win32 RECT, with exclusive right/bottom edges.
type rect struct{ l, t, r, b int32 }

func bounds(x, y, w, h int) rect {
	return rect{int32(x), int32(y), int32(x + w), int32(y + h)}
}
func (r rect) width() int  { return int(r.r - r.l) }
func (r rect) height() int { return int(r.b - r.t) }
func (r rect) inset(x, y int) rect {
	return rect{r.l + int32(x), r.t + int32(y), r.r - int32(x), r.b - int32(y)}
}
func (r rect) contains(x, y int32) bool { return x >= r.l && x < r.r && y >= r.t && y < r.b }

type pageLayout struct {
	client, header, footer, toolbar rect
	left, right, heading, details   rect
	zFrame, numberFrame             rect
	control                         [writeID + 1]rect
}

// The inputs keep a full-height hit area around a native single-line EDIT.
// The document panes share the remaining space with no content-based sizing.
func layoutPage(d dpi, w, h int, empty, review bool) pageLayout {
	p := d.px
	margin, gap := p(22), p(16)
	head, foot, bar, heading := p(68), p(72), p(64), p(44)
	btn, space := p(138), p(10)
	pad, group, field := p(18), p(30), p(112)
	if w < p(960) {
		margin, gap = p(14), p(12)
	}
	if w < p(830) {
		pad, group, field = p(12), p(14), p(82)
	}
	if w < p(704) {
		margin, btn = p(10), p(132)
		pad, group, field = p(8), p(8), p(78)
	}
	if h < p(560) {
		head, foot, bar, heading, gap = p(56), p(56), p(52), p(36), p(10)
	}
	l := pageLayout{
		client: bounds(0, 0, w, h),
		header: bounds(0, 0, w, head),
		footer: bounds(0, h-foot, w, foot),
	}
	c := &l.control
	x, end := margin, w-margin
	by := h - foot + (foot-p(38))/2
	first, last := exportID, mergeID
	if review {
		first, last = cancelID, writeID
	}
	c[last] = bounds(end-btn, by, btn, p(38))
	c[first] = bounds(end-2*btn-space, by, btn, p(38))
	c[statusID] = bounds(x, by, int(c[first].l)-x-p(14), p(38))
	bottom := h - foot - gap
	if review {
		l.heading = bounds(x, head+gap/2, end-x, heading)
		l.right = bounds(x, int(l.heading.b), end-x, bottom-int(l.heading.b))
		c[reviewID] = l.right.inset(p(14), p(12))
		return l
	}

	y := (head - p(36)) / 2
	c[clearID] = bounds(end-p(72), y, p(72), p(36))
	c[openID] = bounds(int(c[clearID].l)-space-p(116), y, p(116), p(36))

	l.toolbar = bounds(x, head+gap, end-x, bar)
	y = int(l.toolbar.t) + (bar-p(36))/2
	at := x + pad
	next := func(width int) rect {
		r := bounds(at, y, width, p(36))
		at += width
		return r
	}
	c[zLabel] = next(p(54))
	l.zFrame = next(field)
	at += p(8)
	c[applyID] = next(p(104))
	at += group
	c[numberLabel] = next(p(74))
	l.numberFrame = next(field)
	at = max(at+group, end-pad-p(206))
	c[stopID] = next(p(106))
	c[renumberID] = next(p(100))
	c[zID] = l.zFrame.inset(p(6), p(7))
	c[numberID] = l.numberFrame.inset(p(6), p(7))

	top := int(l.toolbar.b) + gap
	column := (end - x - gap) * 55 / 100
	if !empty {
		top = int(l.toolbar.b) + gap/2
		l.heading = bounds(x, top, column, heading)
		l.details = bounds(x+column+gap, top, end-x-column-gap, heading)
		top += heading
	}
	l.left = bounds(x, top, column, bottom-top)
	l.right = bounds(x+column+gap, top, end-x-column-gap, bottom-top)
	if !empty {
		c[listID] = l.left
		c[detailID] = l.right.inset(p(14), p(12))
	}
	return l
}

func (d dpi) rowHeight() int {
	// LB_SETITEMHEIGHT accepts at most 255 physical pixels.
	return min(d.px(96), 255)
}

type cardLayout struct {
	panel, check, segment, tool, operation, warning rect
	lines, duration, depth, file, dialect, name     rect
}

// Keep the warning and checkbox out of the two variable-length text cells.
// The list supplies the actual item width excluding its native scrollbar.
func layoutCard(d dpi, area rect, warning bool) cardLayout {
	p := d.px
	panel := area
	panel.b -= int32(p(7))
	panel.r -= int32(p(3))
	x, end := int(panel.l)+p(12), int(panel.r)-p(12)
	row := (panel.height() - p(12)) / 3
	y := int(panel.t) + p(6)
	l := cardLayout{panel: panel, check: bounds(x, y+(row-p(18))/2, p(18), p(18))}
	x += p(29)
	first, second := x+p(62), x+p(174)
	if area.width() < p(370) {
		first, second = x+p(54), x+p(140)
	}
	limit := end
	if warning {
		l.warning = bounds(end-p(72), y, p(72), row)
		limit = int(l.warning.l) - p(6)
	}
	l.segment = bounds(x, y, first-x-p(4), row)
	l.tool = bounds(first, y, second-first-p(4), row)
	l.operation = bounds(second, y, limit-second, row)
	y += row
	l.lines = bounds(x, y, first-x-p(4), row)
	l.duration = bounds(first, y, second-first-p(4), row)
	l.depth = bounds(second, y, end-second, row)
	y += row
	l.file = bounds(x, y, first-x-p(4), row)
	l.dialect = bounds(first, y, second-first-p(4), row)
	l.name = bounds(second, y, end-second, row)
	return l
}
