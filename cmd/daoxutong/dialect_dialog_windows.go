//go:build windows && amd64

package main

import (
	"nc-segmenter/nc"
	"syscall"
	"unsafe"
)

var (
	dialectDialogProc = syscall.NewCallback(dialectProcedure)
	dialogBox         = user.NewProc("DialogBoxIndirectParamW")
	endDialog         = user.NewProc("EndDialog")
)

func dialectProcedure(h uintptr, message uint32, w, l uintptr) uintptr {
	switch message {
	case 0x110: // WM_INITDIALOG: let Windows focus the first tab stop (Cancel).
		styleCaption(h)
		for _, id := range []uintptr{dialectCancelID, dialectMitsubishiID, dialectFanucID} {
			button, _, _ := user.NewProc("GetDlgItem").Call(h, id)
			styleButton(button)
		}
		return 1
	case 0x136: // WM_CTLCOLORDLG
		return white
	case 0x138: // WM_CTLCOLORSTATIC
		first, _, _ := user.NewProc("GetWindow").Call(h, 5) // GW_CHILD, the prompt
		if l == first {
			return background(w, ink, paper)
		}
		return background(w, muted, paper)
	case 0x111: // WM_COMMAND: BN_CLICKED has a zero high word.
		switch w {
		case dialectCancelID, dialectMitsubishiID, dialectFanucID:
			endDialog.Call(h, w)
			return 1
		}
	case 0x10: // WM_CLOSE
		endDialog.Call(h, dialectCancelID)
		return 1
	}
	return 0
}

func (a *window) chooseDialect(path string) nc.Dialect {
	template := dialectDialogTemplate(path)
	result, _, _ := dialogBox.Call(a.instance, uintptr(unsafe.Pointer(&template[0])), a.main, dialectDialogProc, 0)
	if result == 0 || result == ^uintptr(0) {
		box(a.main, "无法打开系统选择窗口，已取消本次添加。", 0x10)
	}
	return dialectForButton(result)
}
