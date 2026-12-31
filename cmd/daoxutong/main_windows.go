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

type window struct {
	model
	main, instance uintptr
	controls       [writeID + 1]uintptr
	dpi
	faces
	page      pageLayout
	listBrush uintptr
	detailRow int
	preview   *nc.Preview
	ticket    nc.Ticket
}

var app window

func (a *window) init() {
	styleCaption(a.main)
	a.listBrush = brush(canvas.ref())
	add := func(id int, class, title string, style uintptr) {
		h := child(a.main, a.instance, id, class, title, style)
		a.controls[id] = h
		if class == "BUTTON" {
			styleButton(h)
		}
	}
	btn := func(id int, title string) { add(id, "BUTTON", title, 0x10000) }
	btn(openID, "追加文件")
	btn(clearID, "清空")
	const label = 0x200 | 0x80 | 0x4000 // SS_CENTERIMAGE | SS_NOPREFIX | SS_ENDELLIPSIS
	add(zLabel, "STATIC", "安全 Z", label)
	add(zID, "EDIT", "", 0x10080)
	btn(applyID, "应用并重算")
	add(numberLabel, "STATIC", "起始 O 号", label)
	add(numberID, "EDIT", "1000", 0x12080)
	add(stopID, "BUTTON", "段间 M01", 0x10003)
	add(renumberID, "BUTTON", "重排 N 号", 0x10003)
	// The native multi-select list remains the source of all check states.
	add(listID, "LISTBOX", "", 0x200000|0x10000|0x100|0x40|0x10|8|1)
	for _, id := range []int{detailID, reviewID} {
		add(id, "EDIT", "", 0x200000|0x100000|0x10000|0x800|0x80|0x40|4)
		msg(a.controls[id], 0xc5, 0x7ffffffe, 0)
	}
	add(statusID, "STATIC", "", label)
	btn(exportID, "预览独立导出")
	btn(mergeID, "预览顺序合并")
	btn(cancelID, "返回修改")
	btn(writeID, "确认写入…")
	a.resizeFonts(windowDPI(a.main))
	a.refresh()
	shell.NewProc("DragAcceptFiles").Call(a.main, 1)
}

func (a *window) layout() {
	if a.controls[writeID] == 0 {
		return
	}
	var client rect
	clientRect.Call(a.main, uintptr(unsafe.Pointer(&client)))
	if client.width() == 0 || client.height() == 0 {
		return
	}
	a.page = layoutPage(a.dpi, client.width(), client.height(), len(a.rows) == 0, a.preview != nil)
	for id, r := range a.page.control {
		h := a.controls[id]
		if h == 0 {
			continue
		}
		if r == (rect{}) {
			show.Call(h, 0)
			continue
		}
		// Queue a single repaint after positioning. Preserve focus and Z order.
		position.Call(h, 0, uintptr(r.l), uintptr(r.t), uintptr(r.width()), uintptr(r.height()), 0x54)
		invalidate.Call(h, 0, 1)
	}
	invalidate.Call(a.main, 0, 0)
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
	a.detailRow = 0
	if len(a.rows) == 0 {
		set(a.controls[detailID], "")
	} else {
		msg(h, 0x19e, 0, 0)
		set(a.controls[detailID], display(a.detail(0)))
	}
	a.layout()
	a.status()
}

func (a *window) status() {
	n := msg(a.controls[listID], 0x190, 0, 0)
	s := fmt.Sprintf("%d 份文件   ·   已选 %d / %d 段   ·   红色段须复核", len(a.files), n, len(a.rows))
	switch {
	case len(a.rows) == 0:
		s = "文件仅在本机处理。上机前请完成仿真和人工复核。"
	case a.height == "":
		s = "请填写并应用绝对安全 Z。重算或追加会重置勾选。"
	}
	set(a.controls[statusID], s)
	invalidate.Call(a.main, uintptr(unsafe.Pointer(&a.page.details)), 0)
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
			d = a.chooseDialect(path)
			if d == nc.Unknown {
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
				a.detailRow = i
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
	case 10: // WM_ENABLE: show the disabled appearance behind modal dialogs
		for button := range buttonProcs {
			invalidate.Call(button, 0, 0)
		}
	case 0xf: // WM_PAINT
		app.paint(h)
		return 0
	case 0x14: // WM_ERASEBKGND: the parent paints the entire exposed region
		return 1
	case 0x24:
		mm := *(**minMax)(unsafe.Pointer(&l))
		mm.minTrack = frameSize(windowDPI(h), minWidth, minHeight)
		return 0
	case 0x2b:
		app.draw(*(**drawItem)(unsafe.Pointer(&l)))
		return 1
	case 0x2e0: // WM_DPICHANGED
		suggested := *(**rect)(unsafe.Pointer(&l))
		app.changeDPI(dpi(w&0xffff), *suggested)
		return 0
	case 0x201: // WM_LBUTTONDOWN in either EDIT's painted padding
		x, y := int32(int16(l)), int32(int16(l>>16))
		if app.page.zFrame.contains(x, y) {
			user.NewProc("SetFocus").Call(app.controls[zID])
		} else if app.page.numberFrame.contains(x, y) {
			user.NewProc("SetFocus").Call(app.controls[numberID])
		}
	case 0x133: // WM_CTLCOLOREDIT
		return background(w, ink, paper)
	case 0x134: // WM_CTLCOLORLISTBOX
		setBkColor.Call(w, canvas.ref())
		return app.listBrush
	case 0x138: // WM_CTLCOLORSTATIC also covers read-only EDITs
		if l == app.controls[statusID] {
			if app.preview != nil && app.preview.Risky() {
				return background(w, risk, paper)
			}
			return background(w, muted, paper)
		}
		return background(w, body, paper)
	case 0x111:
		control, notice := int(w&0xffff), int(w>>16)
		if (control == zID || control == numberID) && (notice == 0x100 || notice == 0x200) {
			invalidate.Call(h, 0, 0) // EDIT focus border
		}
		app.command(control, notice)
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
	enableDPI()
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
	cls := windowClass{proc: syscall.NewCallback(procedure), style: 3, instance: app.instance, icon: icon, cursor: cursor, className: u("DaoXuTongMain")}
	cls.size = uint32(unsafe.Sizeof(cls))
	if ok, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); ok == 0 {
		panic(err)
	}
	r := initialFrame(windowDPI(0))
	h, _, err := create.Call(0, uintptr(unsafe.Pointer(cls.className)), uintptr(unsafe.Pointer(u(caption))), frameStyle, uintptr(r.l), uintptr(r.t), uintptr(r.width()), uintptr(r.height()), 0, 0, app.instance, 0)
	if h == 0 {
		panic(err)
	}
	app.main = h
	app.init()
	defer func() { app.faces.release() }()
	defer deleteObject.Call(app.listBrush)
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
