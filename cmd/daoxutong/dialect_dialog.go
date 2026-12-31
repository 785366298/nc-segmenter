package main

import (
	"nc-segmenter/nc"
	"unicode/utf16"
)

const (
	dialectCancelID     = 2 // Win32 IDCANCEL, also sent for Esc
	dialectMitsubishiID = 101
	dialectFanucID      = 102
)

func dialectForButton(id uintptr) nc.Dialect {
	switch id {
	case dialectMitsubishiID:
		return nc.Mitsubishi
	case dialectFanucID:
		return nc.Fanuc
	default:
		return nc.Unknown
	}
}

// Build a standard Win32 DLGTEMPLATE in UTF-16 words. Coordinates are in
// dialog units, so the controls scale with the dialog font.
func dialectDialogTemplate(path string) []uint16 {
	const (
		dialogStyle = 0x80c80000 | 0x0800 | 0x80 | 0x40 // popup, caption, system menu, centered, modal frame, font
		childStyle  = 0x50000000                        // WS_CHILD | WS_VISIBLE
		group       = 0x20000                           // WS_GROUP
		tabStop     = 0x10000                           // WS_TABSTOP
		defaultBtn  = 1                                 // BS_DEFPUSHBUTTON
		button      = 0x80                              // BUTTON class atom
		static      = 0x82                              // STATIC class atom
	)
	words := []uint16{dialogStyle & 0xffff, dialogStyle >> 16, 0, 0, 5, 0, 0, 296, 94, 0, 0}
	text := func(s string) {
		for _, r := range s {
			words = utf16.AppendRune(words, r)
		}
		words = append(words, 0)
	}
	text("刀序通  ·  " + nc.Version)
	words = append(words, 10)
	text(uiFont)
	item := func(class, id uint16, label string, style uint32, x, y, width, height uint16) {
		// Each DLGITEMTEMPLATE starts on a DWORD boundary.
		if len(words)%2 != 0 {
			words = append(words, 0)
		}
		style |= childStyle
		words = append(words, uint16(style), uint16(style>>16), 0, 0, x, y, width, height, id, 0xffff, class)
		text(label)
		words = append(words, 0) // no creation data
	}
	item(static, 0xffff, "该文件未识别到唯一方言，请明确选择系统。", group|0x200, 14, 10, 268, 16)
	item(static, 0xffff, path, 0x8000|0x80|0x200, 14, 29, 268, 14) // SS_PATHELLIPSIS | SS_NOPREFIX | SS_CENTERIMAGE

	// The first tab stop is also the only default button. All three share
	// one arrow-key group, wrapping from the rightmost button to the left.
	item(button, dialectCancelID, "取消", group|tabStop|defaultBtn, 222, 58, 60, 22)
	item(button, dialectMitsubishiID, "三菱 Mitsubishi", tabStop, 14, 58, 96, 22)
	item(button, dialectFanucID, "发那科 FANUC", tabStop, 118, 58, 96, 22)
	return words
}
