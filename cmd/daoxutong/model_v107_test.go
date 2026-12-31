package main

import (
	"nc-segmenter/nc"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestV107DefaultSelection(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
		if err != nil {
			t.Fatal(err)
		}
		m := model{config: nc.DefaultConfig()}
		load := func(data []byte, want ...int) {
			t.Helper()
			if err := m.reload([]source{{"demo.nc", data, d}}, "40"); err != nil {
				t.Fatal(err)
			}
			in, err := m.selection("40", func(i int) bool { return m.rows[i].checkedByDefault() })
			if err != nil || len(in) != 1 || !slices.Equal(in[0].Numbers, want) {
				t.Fatal("default selection", in, err)
			}
		}
		if d == nc.Fanuc {
			mixed := strings.Replace(string(raw), "G99 G83 X6 Y6 Z-6 R2 Q1", "G99 G84.2 X6 Y6 Z-6 R2", 1)
			load([]byte(mixed), 1, 2, 3, 5)
			if len(m.rows) != 5 || !strings.Contains(m.detail(3), "L46 所选系统未声明刚性指令 G84.2") {
				t.Fatal("missing review reason", m.rows)
			}
		}
		src := strings.Replace(string(raw), "N20T2 (OP: SLOT B)\nM6", "T2T002G00M6", 1)
		load([]byte(src), 1, 2, 3, 4, 5)
		in, err := m.selection("40", func(i int) bool { return i == 1 })
		if err != nil {
			t.Fatal(err)
		}
		plan, err := nc.Prepare(t.TempDir(), in, nc.Options{ProgramNumber: 88})
		if err != nil || plan.Risky() {
			t.Fatal("unexpected warning", err)
		}
		load([]byte(plan.Outputs()[0].Content), 1)
		if len(m.rows) != 1 || !strings.Contains(m.detail(0), "G0\nT2T002G00M6") {
			t.Fatal("missing rapid before selection", m.rows)
		}
	}
}
