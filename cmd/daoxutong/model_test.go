package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
)

func TestSelectionModel(t *testing.T) {
	m := model{config: nc.DefaultConfig()}
	good, e := os.ReadFile("../../samples/fanuc_five.nc")
	if e != nil {
		t.Fatal(e)
	}
	files := []source{{"B.nc", good, nc.Fanuc}, {"A.nc", []byte("T1M6\nT2M6"), nc.Fanuc}}
	if e = m.reload(files, "40"); e != nil {
		t.Fatal(e)
	}
	if len(m.rows) != 7 || !m.rows[5].card.Red() || !strings.Contains(m.detail(5), "需逐项复核") {
		t.Fatal("red card missing")
	}
	auto := func(i int) bool { return !m.rows[i].card.Red() }
	s, e := m.selection("40", auto)
	if e != nil || len(s) != 1 || len(s[0].Numbers) != 5 {
		t.Fatal(s, e)
	}
	if _, e = m.selection("42", auto); e == nil {
		t.Fatal("stale snapshot")
	}
	s, e = m.selection("40", func(i int) bool { return i == 4 || i == 5 })
	if e != nil || len(s) != 2 || s[0].Program.Name() != "B.nc" || s[1].Program.Name() != "A.nc" || s[0].Numbers[0] != 5 {
		t.Fatal(s, e)
	}
	if e = m.reload(files, "X"); e == nil || m.height != "40" {
		t.Fatal("bad state commit")
	}
}
