package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Reuse the same two analyses in both orders. With a retained 02 the
// forward order collides, with a retained 01 the reverse order collides.
// A retained 07 must survive both orders without closing the gap.
func TestV113MixedFileNumbers(t *testing.T) {
	cfg := DefaultConfig()
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := replaceOnce(t, sample(t, string(d)+"_five"), "S1200 M03", "(\xb2\xe2\xca\xd4) S1200 M03")
		broken := replaceOnce(t, base, "G41 D02 X8", "(中) G41 D02 X8")
		for _, retained := range []int{2, 1, 7} {
			for bad := range 2 {
				data := [2]string{base, base}
				data[bad] = broken
				fixed, err := cfg.AnalyzeFile(retained, "folder-A/same.nc", []byte(data[0]), Unknown, "40")
				if err != nil {
					t.Fatal(err)
				}
				auto := analyze(t, "folder-B/same", data[1], Unknown)
				checkMixedOrder(t, [2]*Program{fixed, auto}, [2]int{retained, 2}, bad)
				checkMixedOrder(t, [2]*Program{auto, fixed}, [2]int{1, retained}, 1-bad)
			}
		}
	}
}

func checkMixedOrder(t *testing.T, pair [2]*Program, want [2]int, bad int) {
	t.Helper()
	original := [2]int{pair[0].fileNumber, pair[1].fileNumber}
	for _, merge := range []bool{false, true} {
		name := fmt.Sprintf("%s/input=%d-%d/merge=%t/bad=%d", pair[0].Dialect(), original[0], original[1], merge, bad+1)
		t.Run(name, func(t *testing.T) {
			in := []Selection{{pair[0], []int{2}}, {pair[1], []int{2}}}
			dir := t.TempDir()
			plan, err := Prepare(dir, in, Options{Merge: merge, ProgramNumber: 4200})
			for i, p := range pair {
				if p.fileNumber != original[i] || in[i].Program != p {
					t.Fatal("Prepare changed the caller's inputs")
				}
			}
			if want[0] == want[1] {
				requireNumberConflict(t, plan, err, want[0], 1, 2)
			} else {
				if err != nil {
					t.Fatal(err)
				}
				checkMixedReview(t, plan, pair[0].Dialect(), want, bad)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}

func requireNumberConflict(t *testing.T, plan *Preview, err error, number, first, second int) {
	t.Helper()
	positions := fmt.Sprintf("第 %d 份和第 %d 份输入", first, second)
	if plan != nil || err == nil || !strings.Contains(err.Error(), "文件序号冲突") ||
		!strings.Contains(err.Error(), fmt.Sprintf("文件 %02d", number)) ||
		!strings.Contains(err.Error(), positions) || strings.Contains(err.Error(), "folder-") {
		t.Fatalf("want conflict for file %02d at inputs %d and %d, got plan=%t err=%v", number, first, second, plan != nil, err)
	}
}

func checkMixedReview(t *testing.T, plan *Preview, d Dialect, numbers [2]int, bad int) {
	t.Helper()
	text, raw := plan.Review()
	last := -1
	for _, n := range numbers {
		header := fmt.Sprintf("文件 %02d  same.nc  ·  %s  ·  段02", n, d)
		at := strings.Index(text, header)
		if at <= last || strings.Count(text, header) != 1 {
			t.Fatal("missing, misplaced or ambiguous heading", header, text)
		}
		last = at
	}
	ticket, err := plan.ReviewForDisplay(checkRawLine, func(string) error {
		t.Fatal("mixed encoding reached display")
		return nil
	})
	label := fmt.Sprintf("文件 %02d  same.nc  段02  L24  GBK（CP936）", numbers[bad])
	if err == nil || !strings.HasPrefix(err.Error(), label) || strings.Contains(err.Error(), "folder-") {
		t.Fatal("wrong source", err)
	}
	_, retry := plan.Review()
	for _, k := range []Ticket{raw, ticket, retry} {
		if k != (Ticket{}) {
			t.Fatal("issued a ticket for mixed encoding")
		}
		for _, risk := range []bool{false, true} {
			if paths, e := k.Write(true, risk); e == nil || len(paths) != 0 {
				t.Fatal("write allowed", paths, e)
			}
		}
	}
}

func TestV113BatchNumberConflicts(t *testing.T) {
	cfg := DefaultConfig()
	base := sample(t, "fanuc_five")
	file := func(number int, name, src string) Selection {
		t.Helper()
		p, err := cfg.AnalyzeFile(number, name, []byte(src), Unknown, "40")
		if err != nil {
			t.Fatal(err)
		}
		return selectAll(p)
	}
	first := file(3, "folder-A/same.nc", base)
	other := file(7, "folder-B/other.nc", base)
	// Resolve all numbers before reporting a source-specific framing error.
	broken := file(3, "folder-A/same.nc", replaceOnce(t, base, "M30\n%", "M30\nM30\n%"))
	for _, tc := range []struct {
		name string
		in   []Selection
	}{
		{"two-retained", []Selection{first, other, file(3, "folder-C/same.nc", base)}},
		{"different-names", []Selection{first, other, file(0, "folder-C/third.nc", base)}},
		{"before-framing", []Selection{broken, other, file(0, "folder-C/same.nc", base)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			plan, err := Prepare(dir, tc.in, Options{ProgramNumber: 4200})
			requireNumberConflict(t, plan, err, 3, 1, 3)
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}
