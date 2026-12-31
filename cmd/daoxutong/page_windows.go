//go:build windows && amd64

package main

import (
	"fmt"
	"nc-segmenter/nc"
	"unsafe"
)

func (a *window) paint(h uintptr) {
	var ps paintStruct
	dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	defer endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 || a.page.client == (rect{}) {
		return
	}
	p := painter{dc, a.dpi}
	l := a.page
	p.clear(l.client, canvas)
	p.clear(l.header, paper)
	p.clear(l.footer, paper)
	p.clear(bounds(0, int(l.header.b)-1, l.client.width(), 1), divider)
	p.clear(bounds(0, int(l.footer.t), l.client.width(), 1), divider)
	x := int(l.control[statusID].l)
	p.text(bounds(x, 0, p.px(80), l.header.height()), a.title, ink, left, "刀序通")
	p.text(bounds(x+p.px(86), p.px(2), p.px(230), l.header.height()), a.normal, muted, left, "NC Segmenter    "+nc.Version)

	if a.preview != nil {
		note, c := "只读   ·   确认前不会写入", muted
		if a.preview.Risky() {
			note, c = "包含标红段   ·   请逐项复核风险", risk
		}
		a.section(p, l.heading, "导出预览", note, c)
		p.panel(l.right, 10, paper, divider)
		return
	}
	p.panel(l.toolbar, 10, paper, divider)
	focus, _, _ := getFocus.Call()
	field := func(r rect, id int) {
		if focus == a.controls[id] {
			p.panel(r, 6, accent, accent)
			p.panel(r.inset(p.px(2), p.px(2)), 4, paper, paper)
		} else {
			p.panel(r, 6, paper, outline)
		}
	}
	field(l.zFrame, zID)
	field(l.numberFrame, numberID)
	if len(a.rows) == 0 {
		a.welcome(p)
		return
	}
	a.section(p, l.heading, fmt.Sprintf("刀具段  %d", len(a.rows)), "点击切换勾选   ·   红色段默认不选", muted)
	note, c := "只读", muted
	i := a.detailRow
	if i >= 0 && i < len(a.rows) {
		r := a.rows[i]
		note = fmt.Sprintf("文件 %02d   /   段 %02d   ·   只读", r.file+1, r.card.Number)
		if r.card.Red() {
			c = risk
		}
	}
	a.section(p, l.details, "段详情", note, c)
	p.panel(l.right, 10, paper, divider)
}

func (a *window) section(p painter, r rect, title, note string, fg color) {
	first := r
	first.r = first.l + int32(p.px(126))
	r.l = first.r
	p.text(first, a.heading, ink, left, title)
	p.text(r, a.small, fg, right, note)
}

func (a *window) welcome(p painter) {
	drop, guide := a.page.left, a.page.right
	p.panel(drop, 12, paper, blueEdge)
	p.panel(guide, 12, paper, divider)

	// The tray indicates where to drop files. On short screens the wording
	// alone leaves more room for the instructions.
	x, y := int(drop.l)+drop.width()/2, int(drop.t)+drop.height()/2
	if drop.height() >= p.px(230) {
		icon := bounds(x-p.px(28), y-p.px(72), p.px(56), p.px(56))
		p.panel(icon, 14, blueWash, blueWash)
		pt := func(x, y int) point { return point{icon.l + int32(p.px(x)), icon.t + int32(p.px(y))} }
		p.stroke(accent, 2, pt(28, 14), pt(28, 33))
		p.stroke(accent, 2, pt(20, 25), pt(28, 33), pt(36, 25))
		p.stroke(accent, 2, pt(15, 33), pt(15, 40), pt(41, 40), pt(41, 33))
		y += p.px(26)
	}
	line := func(offset, height int) rect {
		return bounds(int(drop.l), y+offset-p.px(34), drop.width(), height)
	}
	p.text(line(0, p.px(34)), a.title, ink, center, "拖入 NC 文件")
	p.text(line(p.px(42), p.px(24)), a.normal, muted, center, "支持多个文件，也可点击右上角“追加文件”")

	steps := [][2]string{
		{"核对程序", "确认系统、工件坐标系和单位。"},
		{"应用安全 Z", "输入绝对值并重算，再勾选刀具段。"},
		{"预览并确认", "核对每段安全头尾和输出文件。"},
	}
	step := min(p.px(88), (guide.height()-p.px(14))/3)
	y = int(guide.t) + (guide.height()-step*3)/2
	x = int(guide.l) + min(p.px(40), guide.width()/16)
	for i, s := range steps {
		middle := y + step/2
		num := bounds(x, middle-p.px(14), p.px(28), p.px(28))
		p.panel(num, 14, blueTint, blueTint)
		p.text(num, a.label, accent, center, fmt.Sprint(i+1))
		start := x + p.px(40)
		width := int(guide.r) - start - p.px(10)
		p.text(bounds(start, middle-p.px(22), width, p.px(22)), a.label, ink, left, s[0])
		p.text(bounds(start, middle+p.px(2), width, p.px(21)), a.small, muted, left, s[1])
		y += step
	}
}

func (a *window) draw(d *drawItem) {
	if d.id != listID || int(d.index) >= len(a.rows) {
		return
	}
	saved, _, _ := saveDC.Call(d.dc)
	defer restoreDC.Call(d.dc, saved)
	p := painter{d.dc, a.dpi}
	r := a.rows[d.index]
	source := a.programs[r.file]
	checked := d.state&1 != 0
	v := describeCard(r, checked)
	l := layoutCard(a.dpi, d.area, v.warning != "")
	p.clear(d.area, canvas)
	panel := l.panel
	if d.state&0x10 != 0 { // ODS_FOCUS, independent of the selection
		p.panel(panel, 9, v.text, v.text)
		panel = panel.inset(p.px(2), p.px(2))
	}
	p.panel(panel, 8, v.fill, v.edge)
	p.checkbox(l.check, checked)
	p.text(l.segment, a.label, v.text, left, v.segment)
	p.text(l.tool, a.label, ink, left, v.tool)
	operation, err := displayWithEncoding(r.card.Operation, windows936, r.card.Encoding)
	if err != nil {
		operation = "工序名无法显示"
	}
	p.text(l.operation, a.normal, body, left, operation)
	if v.warning != "" {
		p.panel(l.warning, 6, riskTint, riskTint)
		p.text(l.warning, a.small, risk, center, v.warning)
	}
	p.text(l.lines, a.small, body, left, v.lines)
	p.text(l.duration, a.small, body, left, v.duration)
	p.text(l.depth, a.small, body, left, v.depth)
	p.text(l.file, a.small, muted, left, v.file)
	p.text(l.dialect, a.small, muted, left, string(source.Dialect()))
	p.text(l.name, a.small, muted, left, source.Name())
}
