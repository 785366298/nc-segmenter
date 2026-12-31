package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
)

func TestV105DefaultSelection(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		const change = "M05\nN20T2 (OP: SLOT B)\nM6"
		for _, tc := range []struct{ from, to, issue string }{
			{change, "M05\nM6\nT2\nT02", ""},
			{change, "G80 M05\nT2\nN21g80 G40 G49\nM6", ""},
			{change, "M05\nT2\nT02F321\nM6", "预选刀"},
			{change, "M05\nT2\nT002S810\nM6", "预选刀"},
			{change, "M05\nT2\nG80\nM6", "预选刀"},
			{"M30\n%", "M30\n%G0X12 (n\n)", "程序边界"},
		} {
			m := model{config: nc.DefaultConfig()}
			src := strings.Replace(string(raw), tc.from, tc.to, 1)
			if src == string(raw) {
				t.Fatal("fixture missing", tc.from)
			}
			if err := m.reload([]source{{"demo.nc", []byte(src), d}}, "40"); err != nil {
				t.Fatal(err)
			}
			if tc.issue == "程序边界" {
				if len(m.rows) != 1 || !m.rows[0].card.Locked || m.rows[0].checkedByDefault() || !strings.Contains(m.detail(0), tc.issue) {
					t.Fatal(tc, m.rows)
				}
				continue
			}
			if len(m.rows) != 5 {
				t.Fatal(tc, m.rows)
			}
			for i, r := range m.rows {
				review := tc.issue != "" && i < 2
				if r.checkedByDefault() == review || review && !strings.Contains(m.detail(i), tc.issue) {
					t.Fatal(tc, m.detail(i))
				}
			}
		}
	}
}
