package main

import (
	"math"
	"nc-segmenter/nc"
	"os"
	"testing"
)

func TestCardAppearance(t *testing.T) {
	m := model{config: nc.DefaultConfig()}
	var files []source
	for _, name := range []string{"fanuc_five.nc", "fanuc_locked.nc"} {
		path := "../../samples/" + name
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, source{path, data, m.config.Detect(data)})
	}
	if err := m.reload(files, "40"); err != nil {
		t.Fatal(err)
	}
	if len(m.rows) != 6 {
		t.Fatal(len(m.rows))
	}
	normal, locked := m.rows[2], m.rows[5]
	v := describeCard(normal, true)
	if v.segment != "段 03" || v.tool != "T01 第2次" || v.file != "文件 01" || v.lines != "11 行" ||
		v.duration != normal.card.TimeText() || v.depth != "最深 Z  "+normal.card.ZText() || v.warning != "" ||
		v.fill == describeCard(normal, false).fill || !normal.checkedByDefault() {
		t.Fatalf("selected card: %+v", v)
	}
	if err := m.reload(files[:1], ""); err != nil {
		t.Fatal(err)
	}
	for _, checked := range []bool{false, true} {
		a, b := describeCard(m.rows[0], checked), describeCard(locked, checked)
		if a.warning != "需复核" || b.warning != "跨段锁定" || b.file != "文件 02" ||
			a.text != risk || b.text != risk || a.fill != riskWash || b.fill != riskWash ||
			m.rows[0].checkedByDefault() || locked.checkedByDefault() {
			t.Fatalf("checked=%v, review=%+v locked=%+v", checked, a, b)
		}
	}
}

func TestButtonAppearance(t *testing.T) {
	for _, empty := range []bool{true, false} {
		if primaryAction(openID, empty) != empty || primaryAction(exportID, empty) == empty || !primaryAction(writeID, empty) {
			t.Fatal("wrong primary action")
		}
		for _, id := range []uintptr{clearID, applyID, mergeID, cancelID, dialectMitsubishiID, dialectFanucID, dialectCancelID} {
			if primaryAction(id, empty) {
				t.Fatal("unintended emphasis", id)
			}
		}
	}
	states := make(map[surface]bool)
	for _, primary := range []bool{true, false} {
		for _, pressed := range []bool{true, false} {
			states[buttonColors(primary, pressed, false)] = true
			states[buttonColors(primary, pressed, true)] = true
		}
	}
	if len(states) != 5 {
		t.Fatal("expected two enabled styles, two pressed styles and one disabled style")
	}
}

func TestPaletteContrast(t *testing.T) {
	if color(0x123456).ref() != 0x563412 {
		t.Fatal("wrong COLORREF channel order")
	}
	luminance := func(c color) float64 {
		channel := func(v color) float64 {
			s := float64(v&255) / 255
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(c>>16) + 0.7152*channel(c>>8) + 0.0722*channel(c)
	}
	for _, pair := range [][2]color{
		{paper, accent}, {paper, pressedBlue}, {ink, paper}, {body, paper}, {body, blueWash},
		{muted, canvas}, {muted, blueWash}, {muted, riskWash}, {accent, blueWash}, {accent, blueTint},
		{risk, riskWash}, {risk, riskTint}, {risk, paper},
	} {
		a, b := luminance(pair[0]), luminance(pair[1])
		if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
			t.Errorf("%06x on %06x contrast %.2f", pair[0], pair[1], ratio)
		}
	}
}
