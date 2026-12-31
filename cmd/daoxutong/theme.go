package main

import (
	"fmt"
	"nc-segmenter/nc"
)

// Palette in RGB order. Convert once at the Win32 boundary.
type color uint32

func (c color) ref() uintptr {
	return uintptr(c&0xff00 | (c&0xff)<<16 | c>>16)
}

const (
	canvas      color = 0xf3f6fa
	paper       color = 0xffffff
	ink         color = 0x19293e
	body        color = 0x34465d
	muted       color = 0x566980
	divider     color = 0xdce3ed
	outline     color = 0xb6c4d6
	accent      color = 0x245bc2
	pressedBlue color = 0x194694
	blueWash    color = 0xf1f6ff
	blueTint    color = 0xe1ecff
	blueEdge    color = 0x97b7eb
	risk        color = 0xa83440
	riskWash    color = 0xfff7f6
	riskTint    color = 0xfbe2e2
	riskEdge    color = 0xe9b9b9
)

type surface struct {
	fill, edge, text color
}

func primaryAction(id uintptr, empty bool) bool {
	return id == writeID || id == openID && empty || id == exportID && !empty
}

func buttonColors(primary, pressed, disabled bool) surface {
	switch {
	case disabled:
		return surface{0xeff2f6, divider, 0x8995a7}
	case primary && pressed:
		return surface{pressedBlue, pressedBlue, paper}
	case primary:
		return surface{accent, accent, paper}
	case pressed:
		return surface{blueTint, blueEdge, pressedBlue}
	default:
		return surface{paper, outline, body}
	}
}

type cardView struct {
	surface
	segment, tool, warning, lines, duration, depth, file string
}

// Only derive presentation from the existing card. In particular, checking
// a warning row must never change its risk styling or its lock indicator.
func describeCard(r row, checked bool) cardView {
	c := r.card
	v := cardView{
		surface:  surface{paper, divider, ink},
		segment:  fmt.Sprintf("段 %02d", c.Number),
		tool:     c.ToolLabel(),
		lines:    fmt.Sprintf("%d 行", c.Last-c.First+1),
		duration: c.TimeText(),
		depth:    "最深 Z  " + c.ZText(),
		file:     fmt.Sprintf("文件 %02d", r.file+1),
	}
	if !c.TimeKnown {
		v.duration = "估时未知"
	}
	if checked {
		v.surface = surface{blueWash, blueEdge, accent}
	}
	if c.Red() || c.Locked {
		v.surface = surface{riskWash, riskEdge, risk}
		v.warning = "需复核"
		if c.Locked {
			v.warning = "跨段锁定"
		}
	}
	return v
}

const uiFont = "Microsoft YaHei UI"
const caption = "刀序通  ·  NC Segmenter  " + nc.Version
