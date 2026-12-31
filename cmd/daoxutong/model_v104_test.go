package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
)

func TestV104DefaultSelection(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		load := func(old, change string) model {
			t.Helper()
			m := model{config: nc.DefaultConfig()}
			src := strings.Replace(string(raw), old, change, 1)
			if src == string(raw) {
				t.Fatal("fixture missing", old)
			}
			if err := m.reload([]source{{"demo.nc", []byte(src), d}}, "40"); err != nil {
				t.Fatal(err)
			}
			return m
		}
		const original = "N20T2 (OP: SLOT B)\nM6"
		for _, block := range []string{"N20T02T2M6", "T2 T02\nG40G49\nG00\nM6"} {
			m := load(original, block)
			if len(m.rows) != 5 || m.rows[4].card.ToolLabel() != "T02 第2次" || !strings.Contains(m.detail(1), block) {
				t.Fatal(m.rows)
			}
			for _, r := range m.rows {
				if !r.checkedByDefault() {
					t.Fatal(r.card)
				}
			}
		}
		m := load(original, "N20T02T3M6")
		if m.rows[0].checkedByDefault() || m.rows[0].card.ToolLabel() != "刀号待定" {
			t.Fatal(m.rows[0])
		}
		for _, next := range []string{"H02\nX10", "G55X10Y3"} {
			m := load("X10\nG80", next+"\nG80")
			if m.rows[3].checkedByDefault() || !strings.Contains(m.detail(3), "固定循环续孔起始高度未知") {
				t.Fatal(m.detail(3))
			}
		}
	}
}
