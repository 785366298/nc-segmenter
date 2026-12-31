//go:build windows && amd64

package main

import (
	"fmt"
	"nc-segmenter/nc"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	titleID = iota + 1
	subtitleID
	openID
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

type window struct {
	model
	main, instance                          uintptr
	controls                                [writeID + 1]uintptr
	normal, bold, large                     uintptr
	paper, selected, danger, selectedDanger uintptr
	preview                                 *nc.Preview
	ticket                                  nc.Ticket
	reviewLength                            int
}

var app window

func (a *window) init() {
	a.normal = font(16, 400)
	a.bold = font(17, 600)
	a.large = font(25, 700)
	a.paper = brush(0xffffff)
	a.selected = brush(0xf4f4dd)
	a.danger = brush(0xf4f5ff)
	a.selectedDanger = brush(0xdadaff)
	add := func(id int, class, title string, style, face uintptr) {
		a.controls[id] = child(a.main, a.instance, id, class, title, style, face)
	}
	btn := func(id int, title string) { add(id, "BUTTON", title, 0x10000, a.normal) }
	add(titleID, "STATIC", "刀序通   /   NC Segmenter   "+nc.Version, 0, a.large)
	add(subtitleID, "STATIC", "按刀分段    ·    顺序合并    ·    离线处理", 0, a.normal)
	btn(openID, "＋ 追加文件")
	btn(clearID, "清空")
	add(zLabel, "STATIC", "安全 Z", 0, a.normal)
	add(zID, "EDIT", "", 0x810080, a.normal)
	btn(applyID, "应用并重算")
	add(numberLabel, "STATIC", "起始 O 号", 0, a.normal)
	add(numberID, "EDIT", "1000", 0x812080, a.normal)
	add(stopID, "BUTTON", "段间 M01", 0x10003, a.normal)
	add(renumberID, "BUTTON", "重排 N 号", 0x10003, a.normal)
	// Native multiple-selection list. Each row is a fixed-height painted card.
	add(listID, "LISTBOX", "", 0x800000|0x200000|0x10000|0x100|0x40|0x10|8|1, a.normal)
	msg(a.controls[listID], 0x1a0, 0, 86)
	for _, id := range []int{detailID, reviewID} {
		add(id, "EDIT", "", 0x800000|0x200000|0x100000|0x10000|0x800|0x80|0x40|4, a.normal)
		msg(a.controls[id], 0xc5, 0x7ffffffe, 0)
	}
	add(statusID, "STATIC", "", 0, a.normal)
	btn(exportID, "预览独立导出")
	btn(mergeID, "预览顺序合并")
	btn(cancelID, "返回修改")
	btn(writeID, "确认写入…")
	a.layout()
	a.refresh()
	shell.NewProc("DragAcceptFiles").Call(a.main, 1)
}
func (a *window) layout() {
	if a.controls[writeID] == 0 {
		return
	}
	var r rect
	user.NewProc("GetClientRect").Call(a.main, uintptr(unsafe.Pointer(&r)))
	w, h := int(r.r), int(r.b)
	pos := func(id, x, y, width, height int) {
		move.Call(a.controls[id], uintptr(x), uintptr(y), uintptr(max(width, 1)), uintptr(max(height, 1)), 1)
	}
	pos(titleID, 20, 14, 440, 36)
	pos(subtitleID, w-372, 21, 350, 27)
	pos(openID, 20, 63, 124, 36)
	pos(clearID, 150, 63, 70, 36)
	pos(zLabel, 240, 71, 60, 27)
	pos(zID, 301, 65, 88, 32)
	pos(applyID, 395, 63, 112, 36)
	pos(numberLabel, 526, 71, 86, 27)
	pos(numberID, 612, 65, 78, 32)
	pos(stopID, 708, 65, 114, 31)
	pos(renumberID, 822, 65, 115, 31)
	split := w * 56 / 100
	pos(listID, 20, 118, split-29, h-190)
	pos(detailID, split+6, 118, w-split-26, h-190)
	pos(statusID, 20, h-50, w-360, 40)
	pos(exportID, w-327, h-57, 146, 40)
	pos(mergeID, w-172, h-57, 152, 40)
	pos(reviewID, 20, 63, w-40, h-135)
	pos(cancelID, w-327, h-57, 146, 40)
	pos(writeID, w-172, h-57, 152, 40)
	for id := openID; id <= writeID; id++ {
		visible := id == statusID || (id >= reviewID) == (a.preview != nil)
		if visible {
			show.Call(a.controls[id], 5)
		} else {
			show.Call(a.controls[id], 0)
		}
	}
}
func (a *window) refresh() {
	h := a.controls[listID]
	msg(h, 0x184, 0, 0)
	for i, r := range a.rows {
		send.Call(h, 0x180, 0, uintptr(unsafe.Pointer(u(strconv.Itoa(i)))))
		if r.checkedByDefault() {
			msg(h, 0x185, 1, uintptr(i))
		}
	}
	if len(a.rows) == 0 {
		set(a.controls[detailID], "\r\n   拖入一个或多个 NC 文件\r\n   或点击“追加文件”依次添加。\r\n\r\n   1   核实系统、工件坐标系和单位\r\n   2   输入绝对安全 Z，应用后勾选段\r\n   3   预览头尾，确认后写入新文件\r\n\r\n   红色段默认不选。点击卡片切换勾选。\r\n   应用或追加会重置勾选。\r\n   本工具不能替代仿真和上机前复核。")
	} else {
		msg(h, 0x19e, 0, 0)
		set(a.controls[detailID], display(a.detail(0)))
	}
	a.status()
}
func (a *window) status() {
	n := msg(a.controls[listID], 0x190, 0, 0)
	s := fmt.Sprintf("%d 份文件   ·   已选 %d / %d 段   ·   点击卡片切换勾选，红色须复核", len(a.files), n, len(a.rows))
	if len(a.rows) > 0 && a.height == "" {
		s = "请填写绝对安全 Z 并应用。重算后将重新勾选无警告段。"
	}
	set(a.controls[statusID], s)
}
func (a *window) draw(d *drawItem) {
	if d.id != listID || int(d.index) >= len(a.rows) {
		return
	}
	row := a.rows[d.index]
	c := row.card
	selected := d.state&1 != 0
	bg, ink, sub := a.paper, uintptr(0x393024), uintptr(0x78695c)
	mark := "□"
	if selected {
		mark = "☑"
		bg = a.selected
		ink = 0x625b00
	}
	tag := ""
	if c.Red() {
		bg = a.danger
		if selected {
			bg = a.selectedDanger
		}
		ink = 0x2020a6
		sub = ink
		tag = "  需复核"
	}
	if c.Locked {
		tag = "  跨段锁定"
	}
	r := d.area
	fill.Call(d.dc, uintptr(unsafe.Pointer(&r)), a.paper)
	r.b -= 3
	fill.Call(d.dc, uintptr(unsafe.Pointer(&r)), bg)
	gdi.NewProc("SetBkMode").Call(d.dc, 1)
	r.l += 12
	r.r -= 8
	r.t += 4
	r.b = r.t + 26
	line(d.dc, a.bold, ink, r, fmt.Sprintf("%s   段%02d     %s%s    %s", mark, c.Number, c.ToolLabel(), tag, display(c.Operation)))
	r.t += 26
	r.b += 26
	line(d.dc, a.normal, sub, r, fmt.Sprintf("       %d 行     ·     %s     ·     最深 Z   %s", c.Last-c.First+1, c.TimeText(), c.ZText()))
	r.t += 24
	r.b += 24
	line(d.dc, a.normal, sub, r, fmt.Sprintf("       %02d   /   %s   /   %s", row.file+1, a.programs[row.file].Dialect(), a.programs[row.file].Name()))
	if d.state&0x10 != 0 {
		user.NewProc("DrawFocusRect").Call(d.dc, uintptr(unsafe.Pointer(&d.area)))
	}
}
func (a *window) load(paths []string) {
	if a.preview != nil {
		return
	}
	files := append([]source(nil), a.files...)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			box(a.main, err.Error(), 0x10)
			return
		}
		d := a.config.Detect(data)
		if d == nc.Unknown {
			switch box(a.main, path+"\n\n未识别到唯一方言，请明确选择。\n\n是  =  发那科 FANUC\n否  =  三菱 Mitsubishi\n取消  =  放弃本次添加", 0x223) {
			case 6:
				d = nc.Fanuc
			case 7:
				d = nc.Mitsubishi
			default:
				return
			}
		}
		files = append(files, source{path, data, d})
	}
	if err := a.reload(files, read(a.controls[zID])); err != nil {
		box(a.main, err.Error(), 0x30)
		return
	}
	a.refresh()
}
func (a *window) begin(merge bool) {
	inputs, err := a.selection(read(a.controls[zID]), func(i int) bool { return msg(a.controls[listID], 0x187, uintptr(i), 0) == 1 })
	if err != nil {
		box(a.main, err.Error(), 0x30)
		return
	}
	number, _ := strconv.Atoi(read(a.controls[numberID]))
	dir := pickDir(a.main)
	if dir == "" {
		return
	}
	opt := nc.Options{Merge: merge, OptionalStop: merge && msg(a.controls[stopID], 0xf0, 0, 0) == 1, Renumber: msg(a.controls[renumberID], 0xf0, 0, 0) == 1, ProgramNumber: number}
	p, err := nc.Prepare(dir, inputs, opt)
	if err != nil {
		box(a.main, err.Error(), 0x30)
		return
	}
	summary, ticket := p.Review()
	view := display(summary)
	control := a.controls[reviewID]
	set(control, view)
	length, _, _ := user.NewProc("GetWindowTextLengthW").Call(control)
	expected, _ := syscall.UTF16FromString(view)
	if len(expected) < 2 || int(length) != len(expected)-1 {
		box(a.main, "不能完整显示本次预览，写入已阻止。", 0x10)
		return
	}
	a.preview = p
	a.ticket = ticket
	msg(control, 0xb1, 0, 0)
	msg(control, 0xb7, 0, 0)
	a.layout()
	set(a.controls[statusID], "逐段核对安全头尾和输出文件。确认前不会写入。")
	if p.Risky() {
		set(a.controls[statusID], "警告   ·   包含标红段，请逐项复核风险。")
	}
}
func (a *window) back() {
	a.preview = nil
	a.ticket = nc.Ticket{}
	a.layout()
	a.status()
	set(a.controls[reviewID], "")
}
func (a *window) commit() {
	if a.preview == nil {
		return
	}
	risk := a.preview.Risky()
	if risk && box(a.main, "有标红段。状态可能不完整，或存在未取消的循环、补偿和跨段依赖。\n\n已逐项核实风险，仍要允许导出并记录确认？", 0x134) != 6 {
		return
	}
	if box(a.main, "已核对每段安全头尾、回退高度、刀补、单位及目标目录，确认写入新文件？\n\n写入不代表可以直接上机。", 0x134) != 6 {
		return
	}
	paths, e := a.ticket.Write(true, risk)
	a.back()
	if e != nil {
		box(a.main, e.Error(), 0x10)
		return
	}
	box(a.main, fmt.Sprintf("已输出 %d 个 NC 文件和确认记录。\n%s", len(paths)-1, filepath.Dir(paths[0])), 0x40)
}
func (a *window) command(id, notification int) {
	if a.preview != nil {
		if id == cancelID {
			a.back()
		} else if id == writeID {
			a.commit()
		}
		return
	}
	switch id {
	case listID:
		if notification == 1 {
			i := int(msg(a.controls[listID], 0x19f, 0, 0))
			if i >= 0 && i < len(a.rows) {
				set(a.controls[detailID], display(a.detail(i)))
			}
			a.status()
		}
	case openID:
		if path := pickFile(a.main); path != "" {
			a.load([]string{path})
		}
	case applyID:
		a.load(nil)
	case clearID:
		a.model = model{config: a.config}
		set(a.controls[zID], "")
		a.refresh()
	case exportID, mergeID:
		a.begin(id == mergeID)
	}
}
func procedure(h uintptr, id uint32, w, l uintptr) uintptr {
	switch id {
	case 2:
		user.NewProc("PostQuitMessage").Call(0)
		return 0
	case 5:
		app.layout()
		return 0
	case 0x24:
		mm := *(**minMax)(unsafe.Pointer(&l))
		mm.minTrack = point{990, 600}
		return 0
	case 0x2b:
		app.draw(*(**drawItem)(unsafe.Pointer(&l)))
		return 1
	case 0x111:
		app.command(int(w&0xffff), int(w>>16))
		return 0
	case 0x233:
		app.load(dropped(w))
		return 0
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(id), w, l)
	return v
}
func loadConfig() (nc.Config, error) {
	exe, e := os.Executable()
	if e != nil {
		return nc.Config{}, e
	}
	raw, e := os.ReadFile(filepath.Join(filepath.Dir(exe), "dialects.json"))
	if os.IsNotExist(e) {
		return nc.DefaultConfig(), nil
	}
	if e != nil {
		return nc.Config{}, e
	}
	return nc.LoadConfig(raw)
}
func main() {
	runtime.LockOSThread()
	defer func() {
		if e := recover(); e != nil {
			box(0, fmt.Sprint(e), 0x10)
		}
	}()
	ole.NewProc("OleInitialize").Call(0)
	defer ole.NewProc("OleUninitialize").Call()
	cfg, e := loadConfig()
	if e != nil {
		box(0, "方言配置错误，已停止启动。\n"+e.Error(), 0x10)
		return
	}
	app.config = cfg
	app.instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
	cls := windowClass{proc: syscall.NewCallback(procedure), style: 3, instance: app.instance, icon: icon, cursor: cursor, background: 16, className: u("DaoXuTongMain")}
	cls.size = uint32(unsafe.Sizeof(cls))
	if ok, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); ok == 0 {
		panic(err)
	}
	h, _, err := create.Call(0, uintptr(unsafe.Pointer(cls.className)), uintptr(unsafe.Pointer(u("刀序通  ·  NC Segmenter  "+nc.Version))), 0xcf0000|0x2000000, 0x80000000, 0x80000000, 1120, 756, 0, 0, app.instance, 0)
	if h == 0 {
		panic(err)
	}
	app.main = h
	app.init()
	show.Call(h, 5)
	user.NewProc("UpdateWindow").Call(h)
	var m message
	get := user.NewProc("GetMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}
