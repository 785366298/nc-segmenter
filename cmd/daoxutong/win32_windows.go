//go:build windows && amd64

package main

import (
	"fmt"
	"nc-segmenter/nc"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user         = syscall.NewLazyDLL("user32.dll")
	gdi          = syscall.NewLazyDLL("gdi32.dll")
	shell        = syscall.NewLazyDLL("shell32.dll")
	kernel       = syscall.NewLazyDLL("kernel32.dll")
	ole          = syscall.NewLazyDLL("ole32.dll")
	create       = user.NewProc("CreateWindowExW")
	send         = user.NewProc("SendMessageW")
	show         = user.NewProc("ShowWindow")
	setText      = user.NewProc("SetWindowTextW")
	getText      = user.NewProc("GetWindowTextW")
	textLength   = user.NewProc("GetWindowTextLengthW")
	toWide       = kernel.NewProc("MultiByteToWideChar")
	drawText     = user.NewProc("DrawTextW")
	fill         = user.NewProc("FillRect")
	setColor     = gdi.NewProc("SetTextColor")
	selectObject = gdi.NewProc("SelectObject")
	newBrush     = gdi.NewProc("CreateSolidBrush")
	messageBox   = user.NewProc("MessageBoxW")
	getDrop      = shell.NewProc("DragQueryFileW")
	openFile     = syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW")
)

type point struct{ x, y int32 }
type message struct {
	hwnd    uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	pos     point
	private uint32
}
type windowClass struct {
	size, style                        uint32
	proc                               uintptr
	extraClass, extraWnd               int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	smallIcon                          uintptr
}
type drawItem struct {
	kind, id, index, action, state uint32
	wnd, dc                        uintptr
	area                           rect
	data                           uintptr
}
type openName struct {
	size               uint32
	owner, instance    uintptr
	filter, custom     *uint16
	maxCustom, index   uint32
	file               *uint16
	maxFile            uint32
	fileTitle          *uint16
	maxTitle           uint32
	dir, title         *uint16
	flags              uint32
	offset, extension  uint16
	defExt             *uint16
	data, hook         uintptr
	template           *uint16
	reserved           uintptr
	reserved2, flagsEx uint32
}
type browseInfo struct {
	owner, root     uintptr
	display, title  *uint16
	flags           uint32
	callback, param uintptr
	image           int32
}
type minMax struct{ reserved, maxSize, maxPosition, minTrack, maxTrack point }

// Fail the cross-build if the Win64 structures lose their required layout.
var (
	_ [80]byte  = [unsafe.Sizeof(windowClass{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(message{})]byte{}
	_ [64]byte  = [unsafe.Sizeof(drawItem{})]byte{}
	_ [152]byte = [unsafe.Sizeof(openName{})]byte{}
	_ [64]byte  = [unsafe.Sizeof(browseInfo{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(minMax{})]byte{}
	_ [24]byte  = [unsafe.Offsetof(drawItem{}.wnd)]byte{}
	_ [48]byte  = [unsafe.Offsetof(openName{}.file)]byte{}
)

func u(s string) *uint16 {
	v, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", "�"))
	return v
}
func box(owner uintptr, text string, flags uintptr) uintptr {
	r, _, _ := messageBox.Call(owner, uintptr(unsafe.Pointer(u(text))), uintptr(unsafe.Pointer(u("刀序通  ·  "+nc.Version))), flags)
	return r
}
func set(h uintptr, s string) bool {
	ok, _, _ := setText.Call(h, uintptr(unsafe.Pointer(u(s))))
	return ok != 0
}
func read(h uintptr) string {
	n, _, _ := textLength.Call(h)
	b := make([]uint16, n+1)
	getText.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return strings.TrimSpace(syscall.UTF16ToString(b))
}
func msg(h, id, a, b uintptr) uintptr { r, _, _ := send.Call(h, id, a, b); return r }
func pickFile(owner uintptr) string {
	buf := make([]uint16, 32768)
	ofn := openName{owner: owner, file: &buf[0], maxFile: uint32(len(buf)), title: u("追加 NC 文件（按添加顺序合并）"), flags: 0x1000 | 0x800 | 8 | 4 | 0x80000}
	ofn.size = uint32(unsafe.Sizeof(ofn))
	ok, _, _ := openFile.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}
func pickDir(owner uintptr) string {
	var buf [260]uint16
	info := browseInfo{owner: owner, display: &buf[0], title: u("选择输出目录，已有文件将保留"), flags: 0x41}
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		box(owner, "请选择有效的本地文件夹。", 0x30)
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}
func dropped(h uintptr) []string {
	defer shell.NewProc("DragFinish").Call(h)
	n, _, _ := getDrop.Call(h, 0xffffffff, 0, 0)
	paths := make([]string, 0, n)
	for i := uintptr(0); i < n; i++ {
		size, _, _ := getDrop.Call(h, i, 0, 0)
		buf := make([]uint16, size+1)
		getDrop.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), size+1)
		paths = append(paths, syscall.UTF16ToString(buf))
	}
	return paths
}

func windows936(src []byte, dst []uint16) int {
	const mbErrInvalidChars = 0x8
	if len(src) > 1<<31-1 {
		return 0
	}
	n, _, _ := toWide.Call(936, mbErrInvalidChars,
		uintptr(unsafe.Pointer(unsafe.SliceData(src))), uintptr(len(src)),
		uintptr(unsafe.Pointer(unsafe.SliceData(dst))), uintptr(len(dst)))
	return int(n)
}

type winEdit uintptr

func (h winEdit) setText(buf []uint16) bool {
	ok, _, _ := setText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])))
	return ok != 0
}
func (h winEdit) length() int {
	n, _, _ := textLength.Call(uintptr(h))
	return int(n)
}
func (h winEdit) getText(buf []uint16) int {
	n, _, _ := getText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return int(n)
}

func brush(color uintptr) uintptr { r, _, _ := newBrush.Call(color); return r }
func font(size int, weight uintptr) uintptr {
	r, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-size), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u(uiFont))))
	return r
}
func child(owner, instance uintptr, id int, kind, title string, style uintptr) uintptr {
	h, _, err := create.Call(0, uintptr(unsafe.Pointer(u(kind))), uintptr(unsafe.Pointer(u(title))), 0x40000000|style, 0, 0, 10, 10, owner, uintptr(id), instance, 0)
	if h == 0 {
		panic(fmt.Sprintf("创建 %s 失败 %v", kind, err))
	}
	return h
}
