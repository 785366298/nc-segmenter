package nc

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestV114NegativeFileNumbers(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		for _, numbers := range [][]int{
			{-1, 0}, {0, -1}, {-1, -1}, {math.MinInt},
			{-17, 7}, {7, -17}, {0, -2, 7}, {7, -2, 0},
		} {
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%v/merge=%t", d, numbers, merge), func(t *testing.T) {
					checkRejectedNumbers(t, src, numbers, merge)
				})
			}
		}
	}
}

func checkRejectedNumbers(t *testing.T, src string, numbers []int, merge bool) {
	t.Helper()
	cfg := DefaultConfig()
	data := []byte(src)
	var programs []*Program
	var in []Selection
	for i, n := range numbers {
		name := fmt.Sprintf("folder-%d/same.nc", i+1)
		p, err := cfg.AnalyzeFile(n, name, data, Unknown, "40")
		if n < 0 {
			if p != nil || err == nil || !strings.Contains(err.Error(), "文件序号") ||
				!strings.Contains(err.Error(), fmt.Sprint(n)) || !strings.Contains(err.Error(), "0 表示自动编号") ||
				!strings.Contains(err.Error(), "从 1 开始") {
				t.Fatalf("AnalyzeFile(%d): program=%t, err=%v", n, p != nil, err)
			}
		} else if err != nil || p == nil || p.fileNumber != n {
			t.Fatalf("valid input %d rejected or renumbered: %v", n, err)
		}
		programs = append(programs, p)
		in = append(in, Selection{p, []int{2}})
	}

	// Even a caller that passes the failed result along cannot get a plan.
	dir := t.TempDir()
	plan, err := Prepare(dir, in, Options{ProgramNumber: 4200, Merge: merge})
	if err == nil || plan != nil {
		t.Fatal("invalid batch reached preview", err)
	}
	for _, risk := range []bool{false, true} {
		if paths, err := (Ticket{}).Write(true, risk); err == nil || len(paths) != 0 {
			t.Fatal("write without a preview", paths, err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || string(data) != src {
		t.Fatal("unexpected output or modified source", files, err)
	}
	for i, p := range programs {
		if in[i].Program != p || !slices.Equal(in[i].Numbers, []int{2}) {
			t.Fatal("changed selection", i)
		}
		if p != nil {
			want, err := cfg.AnalyzeFile(numbers[i], "same.nc", []byte(src), Unknown, "40")
			if err != nil || !reflect.DeepEqual(p, want) {
				t.Fatal("changed analysis", i, err)
			}
		}
	}
}

func TestV114ValidFileNumbers(t *testing.T) {
	cfg := DefaultConfig()
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		second := replaceOnce(t, src, "SLOT B", "SLOT SECOND")
		auto := []Selection{
			{analyze(t, "folder-A/same", src, Unknown), []int{2}},
			{analyze(t, "folder-B/same", second, Unknown), []int{2}},
		}
		numbered := func(first, last int) []Selection {
			t.Helper()
			a, err := cfg.AnalyzeFile(first, "folder-A/same.nc", []byte(src), Unknown, "40")
			if err != nil {
				t.Fatal(err)
			}
			b, err := cfg.AnalyzeFile(last, "folder-B/same.nc", []byte(second), Unknown, "40")
			if err != nil {
				t.Fatal(err)
			}
			return []Selection{{a, []int{2}}, {b, []int{2}}}
		}
		for _, merge := range []bool{false, true} {
			opt := Options{ProgramNumber: 4200, Merge: merge}
			want := prep(t, t.TempDir(), auto, opt).Outputs()
			for _, tc := range []struct {
				name   string
				in     []Selection
				labels [2]int
			}{
				{"Analyze", auto, [2]int{1, 2}},
				{"zero", numbered(0, 0), [2]int{1, 2}},
				{"retained-first", numbered(7, 0), [2]int{7, 2}},
				{"retained-last", numbered(0, 7), [2]int{1, 7}},
				{"positive-limits", numbered(math.MaxInt, 1), [2]int{math.MaxInt, 1}},
			} {
				t.Run(fmt.Sprintf("%s/%s/merge=%t", d, tc.name, merge), func(t *testing.T) {
					original := [2]int{tc.in[0].Program.fileNumber, tc.in[1].Program.fileNumber}
					dir := t.TempDir()
					plan := prep(t, dir, tc.in, opt)
					text, ticket := plan.Review()
					if !slices.Equal(plan.Outputs(), want) || plan.Risky() {
						t.Fatal("numbering changed output or risk")
					}
					last := -1
					for i, label := range tc.labels {
						header := fmt.Sprintf("文件 %02d  same.nc  ·  %s  ·  段02", label, d)
						at := strings.Index(text, header)
						mark := strings.Index(text, []string{"(OP: SLOT B)", "(OP: SLOT SECOND)"}[i])
						if at <= last || mark <= at || strings.Count(text, header) != 1 || tc.in[i].Program.fileNumber != original[i] {
							t.Fatal("incorrect heading or modified input", header, text)
						}
						last = mark
					}
					checkNumberedWrite(t, dir, text, ticket, want)
				})
			}
		}
	}
}

func checkNumberedWrite(t *testing.T, dir, text string, ticket Ticket, want []Output) {
	t.Helper()
	if paths, err := ticket.Write(false, true); err == nil || len(paths) != 0 {
		t.Fatal("wrote without confirmation", paths, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	paths, err := ticket.Write(true, false)
	if err != nil || len(paths) != len(want)+1 {
		t.Fatal(paths, err)
	}
	raw, err := os.ReadFile(paths[0])
	var record struct{ Version, Review string }
	if err != nil || json.Unmarshal(raw, &record) != nil || record.Version != Version || record.Review != text {
		t.Fatal("confirmation record differs from preview", err, string(raw))
	}
	for i, out := range want {
		body, err := os.ReadFile(paths[i+1])
		if err != nil || string(body) != out.Content {
			t.Fatal("NC bytes differ from Analyze", out.Name, err)
		}
	}
}
