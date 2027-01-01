package nc

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func snapshotCases(t *testing.T, test func(*testing.T, Dialect, int, Options)) {
	t.Helper()
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, n := range []int{7, 0} {
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/file=%d/merge=%t", d, n, merge), func(t *testing.T) {
					test(t, d, n, Options{ProgramNumber: 4200, Merge: merge})
				})
			}
		}
	}
}

func slotProgram(t *testing.T, n int, src string) Program {
	t.Helper()
	p, err := DefaultConfig().AnalyzeFile(n, "same.nc", []byte(src), Unknown, "40")
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

func requireNoWrites(t *testing.T, dir string, tickets ...Ticket) {
	t.Helper()
	for _, k := range tickets {
		for _, risk := range []bool{false, true} {
			if paths, err := k.Write(true, risk); err == nil || len(paths) != 0 {
				t.Fatal("unauthorized write", paths, err)
			}
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestV115ShortReplacement(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		slot := slotProgram(t, n, src)
		original := slot.Original(2)
		in := []Selection{{&slot, []int{2}}}
		dir := t.TempDir()
		if p, err := Prepare(dir, []Selection{in[0], in[0]}, opt); p != nil || err == nil || !strings.Contains(err.Error(), "同一程序") {
			t.Fatal("lost original pointer identity", err)
		}
		plan := prep(t, dir, in, opt)
		rawDir := t.TempDir()
		rawPlan := prep(t, rawDir, in, opt)
		want := plan.Outputs()
		prefix, _, _ := strings.Cut(src, "N20T2")
		slot = slotProgram(t, n, prefix+"M30\n%\n")
		in[0].Numbers[0] = 1
		if len(slot.Cards()) != 1 || plan.Risky() || len(want) != 1 || !strings.Contains(want[0].Content, original) {
			t.Fatal("unexpected short program or prepared output")
		}
		text, raw := plan.Review()
		label := fmt.Sprintf("文件 %02d  same.nc  ·  %s  ·  段02", max(n, 1), d)
		if again, k := plan.Review(); again != text || !strings.Contains(text, label) || raw == (Ticket{}) || k == (Ticket{}) {
			t.Fatal("lost original selection", text)
		}
		rawText, rawTicket := rawPlan.Review()
		checkNumberedWrite(t, rawDir, rawText, rawTicket, want)
		// The display decoder must see every selected physical line before
		// the complete output and summary, including lines outside the summary.
		var lines []string
		ticket, err := plan.ReviewForDisplay(func(s, enc string) (string, error) {
			lines = append(lines, s)
			return checkRawLine(s, enc)
		}, func(shown string) error {
			if shown != text {
				t.Fatal("display changed after replacement", shown)
			}
			return nil
		})
		expected := append(strings.Split(strings.TrimSuffix(original, "\n"), "\n"), want[0].Content)
		if err != nil || len(lines) <= len(expected) || !slices.Equal(lines[:len(expected)], expected) {
			t.Fatal("wrong source preflight", lines, err)
		}
		requireNoWrites(t, dir, raw)
		checkNumberedWrite(t, dir, text, ticket, want)
	})
}

const nulLine = "G41 D02 X8 (P\x00Q)"

func checkOriginalNUL(t *testing.T, dir string, plan *Preview, number int) {
	t.Helper()
	if !plan.Risky() || !slices.ContainsFunc(plan.Outputs(), func(out Output) bool {
		return strings.Contains(out.Content, nulLine)
	}) {
		t.Fatal("lost original bytes or risk")
	}
	for range 2 {
		text, raw := plan.Review()
		if raw != (Ticket{}) || !strings.Contains(text, "L24") || strings.ContainsRune(text, 0) {
			t.Fatal("NUL outside the summary must block raw review", text)
		}
		requireNoWrites(t, dir, raw)
	}
	prefix := fmt.Sprintf("文件 %02d  same.nc  段02  L24  含 NUL", number)
	// A caller-supplied decoder that accepts all bytes must not hide NUL.
	for range 2 {
		ticket, err := plan.ReviewForDisplay(func(s, _ string) (string, error) { return s, nil }, func(string) error {
			t.Fatal("NUL reached display")
			return nil
		})
		_, retry := plan.Review()
		if err == nil || !strings.HasPrefix(err.Error(), prefix) || ticket != (Ticket{}) || retry != (Ticket{}) {
			t.Fatal("expected a source error and no tickets", prefix, err)
		}
		requireNoWrites(t, dir, ticket, retry)
	}
}

// Keep both orders live while reusing just one of two same-name inputs.
func TestV115ReuseAcrossPlans(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		otherDialect := Mitsubishi
		if d == Mitsubishi {
			otherDialect = Fanuc
		}
		otherNumber := 0
		if n == 0 {
			otherNumber = 7
		}
		other := slotProgram(t, otherNumber, replaceOnce(t, src, "SLOT B", "SLOT OTHER"))
		for _, bad := range []bool{false, true} {
			t.Run(fmt.Sprintf("originalNUL=%t", bad), func(t *testing.T) {
				old, replacement := src, sample(t, string(otherDialect)+"_five")
				if bad {
					old = replaceOnce(t, old, "G41 D02 X8", nulLine)
				} else {
					replacement = replaceOnce(t, replacement, "G41 D02 X8", nulLine)
				}
				slot := slotProgram(t, n, old)
				a, b := Selection{&slot, []int{2}}, Selection{&other, []int{2}}
				dirs := []string{t.TempDir(), t.TempDir()}
				plans := []*Preview{
					prep(t, dirs[0], []Selection{a, b}, opt),
					prep(t, dirs[1], []Selection{b, a}, opt),
				}
				replacement = replaceOnce(t, replacement, "M30\n%", other.Original(2)+"M30\n%")
				replacement = replaceOnce(t, replacement, "SLOT B", "\xb2\xe2\xca\xd4")
				slot = slotProgram(t, 88, replacement)
				if len(slot.Cards()) != 6 || slot.Dialect() != otherDialect || slot.Encoding() != "GBK" {
					t.Fatal("invalid replacement fixture")
				}
				for i, plan := range plans {
					number := n
					if number == 0 {
						number = i + 1
					}
					if bad {
						checkOriginalNUL(t, dirs[i], plan, number)
						continue
					}
					checkReusedReview(t, dirs[i], plan, number, i == 1)
				}
			})
		}
	})
}

func checkReusedReview(t *testing.T, dir string, plan *Preview, number int, reverse bool) {
	t.Helper()
	text, raw := plan.Review()
	first, second := strings.Index(text, "SLOT B"), strings.Index(text, "SLOT OTHER")
	if plan.Risky() || raw == (Ticket{}) || first < 0 || second < 0 || (first > second) != reverse {
		t.Fatal("wrong original or order", text)
	}
	show := func(shown string) error {
		if shown != text {
			t.Fatal("display differs from original review", shown)
		}
		return nil
	}
	good, err := plan.ReviewForDisplay(checkRawLine, show)
	if err != nil || good == (Ticket{}) {
		t.Fatal(err)
	}
	// The first exact match is the physical line, the second its summary.
	hits := 0
	fault := errors.New("summary decoder failure")
	failed, err := plan.ReviewForDisplay(func(s, enc string) (string, error) {
		if enc != "" {
			t.Fatal("replacement changed source encoding", enc)
		}
		if s == "N20T2 (OP: SLOT B)" {
			hits++
			if hits == 2 {
				return "", fault
			}
		}
		return s, nil
	}, show)
	_, retry := plan.Review()
	label := fmt.Sprintf("文件 %02d  same.nc  段02  预览摘要", number)
	if !errors.Is(err, fault) || !strings.HasPrefix(err.Error(), label) || failed != (Ticket{}) || retry != (Ticket{}) {
		t.Fatal("wrong summary source or usable ticket", label, err)
	}
	requireNoWrites(t, dir, raw, good, failed, retry)
	fresh, err := plan.ReviewForDisplay(checkRawLine, show)
	if err != nil {
		t.Fatal(err)
	}
	requireNoWrites(t, dir, raw, good)
	checkNumberedWrite(t, dir, text, fresh, plan.Outputs())
}

func TestV115CleanReplacement(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		slot := slotProgram(t, n, replaceOnce(t, src, "G41 D02 X8", nulLine))
		dir := t.TempDir()
		plan := prep(t, dir, []Selection{{&slot, []int{2}}}, opt)
		slot = slotProgram(t, n, src)
		checkOriginalNUL(t, dir, plan, max(n, 1))
	})
}

func TestV115SnapshotSlices(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := replaceOnce(t, sample(t, string(d)+"_five"), "G41 D02 X8", nulLine)
		// Use inherited feed to exercise a nonempty resume as well as a head.
		src = replaceOnce(t, src, "M08 F100", "M08")
		slot := slotProgram(t, n, src)
		want := slotProgram(t, max(n, 1), src)
		dir := t.TempDir()
		plan := prep(t, dir, []Selection{{&slot, []int{2}}}, opt)
		slot.lines[23].Raw = "G41 D02 X8"
		slot.lines[23].Words[0].Text = "changed"
		slot.steps[23].before = State{}
		slot.segments[1].Last = 23
		s, p := slot.segments[1], slot.profile
		for _, a := range [][]string{
			slot.lines[23].Comments, slot.steps[23].issues, s.Issues, s.head, s.resume,
			p.Features, p.Rigid, p.otherRigid, p.Head, p.Resume, p.Tail,
		} {
			if len(a) == 0 {
				t.Fatal("missing slice in fixture")
			}
			a[0] = "changed"
		}
		slot.name, slot.encoding, slot.fileNumber = "changed.nc", "GBK", 88
		checkOriginalNUL(t, dir, plan, want.fileNumber)
		got := plan.selected[0]
		if !reflect.DeepEqual(got.p, &want) || !reflect.DeepEqual(got.s, want.segments[1]) || len(plan.sources) == 0 {
			t.Fatal("selection shares mutable state with caller")
		}
		for _, r := range plan.sources {
			if r.program != got.p {
				t.Fatal("summary and selection have different sources")
			}
		}
	})
}
