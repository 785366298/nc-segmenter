package main

import (
	"nc-segmenter/nc"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestV109CyclePlaneSelection(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		for blocks, risk := range map[string]bool{
			"G18\nG17\nX10\nG80": true,
			"G19\nG17\nX10\nG80": true,
			"G18\nG80":           true,
			"G19 X10\nG80":       true,
			"X10\nG80\nG19":      false,
			"G17\nX10\nG80":      false,
		} {
			data := strings.Replace(string(raw), "X10\nG80", blocks, 1)
			m := model{config: nc.DefaultConfig()}
			if err := m.reload([]source{{"demo.nc", []byte(data), d}}, "40"); err != nil || len(m.rows) != 5 {
				t.Fatal(err, m.rows)
			}
			selection, err := m.selection("40", func(i int) bool { return m.rows[i].checkedByDefault() })
			if err != nil || len(selection) != 1 || slices.Contains(selection[0].Numbers, 4) == risk ||
				strings.Contains(m.detail(3), "L47 非 XY 平面固定循环") != risk {
				t.Fatal(d, blocks, selection, err, m.detail(3))
			}
		}
	}
}
