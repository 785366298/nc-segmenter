package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
)

func TestV103CardDetailsAndSelection(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		load := func(before, after string) model {
			t.Helper()
			m := model{config: nc.DefaultConfig()}
			data := strings.Replace(string(raw), before, after, 1)
			if err := m.reload([]source{{"demo.nc", []byte(data), d}}, "40"); err != nil {
				t.Fatal(err)
			}
			return m
		}
		m := load("N20T2 (OP: SLOT B)", "T02\nN20T2 (OP: SLOT B)\nG90 G17")
		if len(m.rows) != 5 || m.rows[4].card.ToolLabel() != "T02 第2次" ||
			!strings.Contains(m.detail(3), "固定循环返回方式 G98") || !strings.Contains(m.detail(4), "固定循环返回方式 G99") {
			t.Fatal(m.rows)
		}
		for _, r := range m.rows {
			if !r.checkedByDefault() {
				t.Fatal(r.card)
			}
		}
		for _, tc := range []struct {
			before, after, reason string
			index                 int
		}{
			{"X10\nG80", "G19Y5\nG80\nG17", "非 XY 平面固定循环", 3},
			{"X12.5", "G2X5I2.5K7", "平面外圆心字 K", 0},
			{"N10T1M06", "T1\nIF[#1EQ1]THENT2\nM6", "换刀或预选刀不明确", 0},
		} {
			m = load(tc.before, tc.after)
			if m.rows[tc.index].checkedByDefault() || !strings.Contains(m.detail(tc.index), tc.reason) {
				t.Fatal(m.detail(tc.index))
			}
		}
		if m.rows[0].card.ToolLabel() != "刀号待定" {
			t.Fatal(m.rows[0].card)
		}
		m = load("G49 M09\nG00 Z25", "G49 M09\nG00 Z-3")
		if m.rows[0].card.ZText() != "未知" || !m.rows[0].checkedByDefault() {
			t.Fatal(m.rows[0].card)
		}
	}
}
