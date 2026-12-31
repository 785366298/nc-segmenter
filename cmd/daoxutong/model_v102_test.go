package main

import (
	"nc-segmenter/nc"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestV102CardWarningsAndDefaultSelection(t *testing.T) {
	raw, err := os.ReadFile("../../samples/fanuc_five.nc")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		before, after, reason string
		row                   int
		want                  []int
	}{
		{"M05\nN20", "M05 (note\n)N20", "跨行注释", 0, []int{2, 3, 4}},
		{"M05\nN20", "M05 (note\nT99M6\n)N20", "无法按完整行", 0, []int{2, 3, 4}},
		{"R2 Q1", "R2 Q0", "G83", 3, []int{1, 2, 3}},
		{"R2 Q1", "R2", "进刀量", 3, []int{1, 2, 3}},
	} {
		data := strings.Replace(string(raw), tc.before, tc.after, 1)
		m := model{config: nc.DefaultConfig()}
		if err := m.reload([]source{{"demo.nc", []byte(data), nc.Fanuc}}, "40"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(m.detail(tc.row), tc.reason) || m.rows[tc.row].checkedByDefault() {
			t.Fatal(m.detail(tc.row))
		}
		selection, err := m.selection("40", func(i int) bool { return m.rows[i].checkedByDefault() })
		if err != nil || len(selection) != 1 || !slices.Equal(selection[0].Numbers, tc.want) {
			t.Fatal(tc.reason, selection, err)
		}
	}
}
