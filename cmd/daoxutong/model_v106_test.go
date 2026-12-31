package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
)

func TestV106CardAndReview(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ block, issue string }{
			{"T2\nT02F321M6", "L18 重申同号 T"},
			{"T2T02D8M06", "L17 重申同号 T"},
			{"T2\nT02M6", ""},
			{"T02S810M6", ""},
		} {
			m := model{config: nc.DefaultConfig()}
			change := tc.block + " (OP: SLOT B\n finish)"
			src := strings.Replace(string(raw), "N20T2 (OP: SLOT B)\nM6", change, 1)
			if err := m.reload([]source{{"demo.nc", []byte(src), d}}, "40"); err != nil {
				t.Fatal(err)
			}
			if len(m.rows) != 5 || m.rows[1].card.Operation != "SLOT B finish" || !strings.Contains(m.detail(1), change) {
				t.Fatal(tc, m.rows)
			}
			for i, r := range m.rows {
				review := i == 1 && tc.issue != ""
				if r.checkedByDefault() == review || review && !strings.Contains(m.detail(i), tc.issue) {
					t.Fatal(tc, m.detail(i))
				}
			}
		}
	}
}
