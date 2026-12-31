package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Check the reviewed bytes, the actual files and the states obtained by
// parsing those files. A successful Preview on its own is insufficient.
func writeAndRead(t *testing.T, plan *Preview, d Dialect) (*Program, string) {
	t.Helper()
	view, ticket := plan.Review()
	paths, err := ticket.Write(true, false)
	if plan.Risky() || err != nil || len(paths) != 2 {
		t.Fatalf("ordinary confirmation %v %v\n%s", paths, err, view)
	}
	data, err := os.ReadFile(paths[1])
	if err != nil || string(data) != plan.Outputs()[0].Content {
		t.Fatal("file differs from preview", err)
	}
	q := analyze(t, "reread", string(data), d)
	for _, c := range q.Cards() {
		if c.Red() {
			t.Fatalf("red on readback %+v\n%s", c, data)
		}
	}
	return q, view
}

func TestV102GapCommentOrder(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		raw := sample(t, string(d)+"_five")
		for _, tc := range []struct {
			change, next, work string
			n                  int
		}{
			{"T03 (note\n) G56 ", "S800", "G56", 4},
			{"T03 (note\n(T90 M6 G59)\n) G57 G18\nG17 ", "S800", "G57", 4},
			{"T03 (note\n)\nG56 ", "S800", "G56", 4},
			{"N30M06\nT1 (chg\n) F100 ", "G54 S1350", "G54", 3},
		} {
			before := "T03\n"
			if tc.n == 3 {
				before = "N30M06T1 (OP: FACE C)\n"
			}
			src := replaceOnce(t, raw, before+tc.next, tc.change+tc.next)
			p := analyze(t, "first", src, d)
			other := analyze(t, "second", src, d)
			for _, mode := range []string{"direct", "stop", "files", "alone", "adjacent"} {
				t.Run(fmt.Sprintf("%s/%s/%d/%s", d, tc.work, tc.n, mode), func(t *testing.T) {
					opt := Options{ProgramNumber: 42, Merge: true, OptionalStop: mode == "stop", Renumber: mode == "stop"}
					in := []Selection{{p, []int{1, tc.n}}}
					switch mode {
					case "files":
						in = []Selection{{p, []int{1}}, {other, []int{tc.n}}}
					case "alone":
						in = []Selection{{p, []int{tc.n}}}
						opt.Merge = false
					case "adjacent":
						in = []Selection{{p, []int{tc.n - 1, tc.n}}}
					}
					q, view := writeAndRead(t, prep(t, t.TempDir(), in, opt), d)
					last := len(q.segments) - 1
					if last != 1 && mode != "alone" || last != 0 && mode == "alone" {
						t.Fatal(q.Cards())
					}
					tail := q.segments[last]
					if tail.End.Work != tc.work || !strings.Contains(view, "工件坐标 "+tail.End.Work+"  设定安全") {
						t.Fatal(view, q.Original(last+1))
					}
					requireSameCut(t, p, tc.n-1, q, last)
					for i := tail.First - 1; i < tail.Last; i++ {
						if q.lines[i].any("XYZ") && q.steps[i+1].before.Work != tc.work {
							t.Fatal("wrong work frame at", i+1, q.Original(last+1))
						}
					}
				})
			}
		}
	}
}

func TestV102BlockedPostChangeInsertion(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := replaceOnce(t, sample(t, string(d)+"_five"), "T03\nS800 M03 F80 M08", "T03 (note\n) G56 S800 M03 M08")
		p := analyze(t, "blocked", src, d)
		other := analyze(t, "second", src, d)
		if !p.Cards()[3].Red() {
			t.Fatal("missing card warning")
		}
		for _, in := range [][]Selection{{{p, []int{4}}}, {{p, []int{1, 4}}}, {{p, []int{1}}, {other, []int{4}}}} {
			for _, stop := range []bool{false, true} {
				dir := t.TempDir()
				plan, err := Prepare(dir, in, Options{ProgramNumber: 9, Merge: true, OptionalStop: stop, Renumber: stop})
				if err == nil || plan != nil || !strings.Contains(err.Error(), "L43 ") || !strings.Contains(err.Error(), "插入") {
					t.Fatal(plan, err)
				}
				if files, e := os.ReadDir(dir); e != nil || len(files) != 0 {
					t.Fatal(files, e)
				}
			}
		}
	}
}

func TestV102WorkAtMotionBeforeFinalReset(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := replaceOnce(t, sample(t, string(d)+"_five"), "T03\nS800", "T03 (note\n) G56 S800")
		src = replaceOnce(t, src, "X10\nG80\nG00 Z25", "X10\nG80\nG54 G00 Z25")
		p := analyze(t, "reset", src, d)
		in := []Selection{{p, []int{1, 4}}}
		opt := Options{ProgramNumber: 10, Merge: true}
		q, _ := writeAndRead(t, prep(t, t.TempDir(), in, opt), d)
		requireSameCut(t, p, 3, q, 1)
		if q.Cards()[1].End.Work != "G54" || firstCut(t, q, q.segments[1]).Work != "G56" {
			t.Fatal("incorrect work at drilling or end")
		}

		// Reproduce the old insertion error inside the composer. Checking
		// only the end of this segment would miss the G54 at the drill.
		s := &p.segments[3]
		s.insertError = ""
		s.insertAfter = s.firstChange.end + 1
		dir := t.TempDir()
		plan, err := Prepare(dir, in, opt)
		if plan != nil || err == nil || !strings.Contains(err.Error(), "L44 输出工件坐标") {
			t.Fatal("wrong frame at first positioning escaped review", err)
		}
		if files, e := os.ReadDir(dir); e != nil || len(files) != 0 {
			t.Fatal(files, e)
		}
	}
}

func TestV102FilePrologueAtJoin(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		a := strings.NewReplacer("O1234", "O444", "T1M6", "N9T2M6", "H1", "H2", "M30", "M02").Replace(validBase)
		b := replaceOnce(t, validBase, "G54", "G55")
		feature := map[Dialect]string{Fanuc: "G05.1 Q0", Mitsubishi: "G61.1"}[d]
		for _, src := range []string{
			b,
			replaceOnce(t, b, "G21 G90 G17 G94 G55", "(new file)\n"+feature+"\nN17G21G90G17\nG94G55"),
			replaceOnce(t, b, "G55", "G56"),
			replaceOnce(t, b, "G21", "G00G21"),
			replaceOnce(t, b, "T1M6\nS900M3F120M8", "S900 F120\nT1M6\nM3M8"),
		} {
			p, r := analyze(t, "one", a, d), analyze(t, "two", src, d)
			for _, stop := range []bool{false, true} {
				opt := Options{ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop}
				q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, opt), d)
				if len(q.segments) != 2 || q.Cards()[0].End.Work != "G54" || q.Cards()[0].End.Z != (Axis{40, true}) || !strings.Contains(q.Original(2), r.Cards()[0].End.Work) {
					t.Fatal(q.Cards())
				}
				requireSameCut(t, p, 0, q, 0)
				requireSameCut(t, r, 0, q, 1)
				split := prep(t, t.TempDir(), []Selection{{q, []int{2}}}, Options{ProgramNumber: 9})
				one, _ := writeAndRead(t, split, d)
				requireSameCut(t, r, 0, one, 0)
				if strings.Contains(one.Original(1), "G54") {
					t.Fatal("restored previous file header", one.Original(1))
				}
			}
		}
	}
}

func TestV102ModalRetractNotice(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		tail := map[Dialect]string{Fanuc: "G80 G40", Mitsubishi: "G40 G80"}[d]
		for _, z := range []string{"G00 Z40", "G0\nZ40", "N42 g0 z40.0 (keep)", "G90 G00 Z40.0"} {
			added := tail + "\n" + z + "\nG49\nM09\nM05\n"
			src := replaceOnce(t, validBase, "M30", added+"M30")
			p := analyze(t, "one", src, d)
			a := []Selection{selectAll(p)}
			for n := 1; n <= 2; n++ {
				plan := prep(t, t.TempDir(), a, Options{ProgramNumber: 1, Merge: n == 2})
				view, _ := plan.Review()
				out := plan.Outputs()[0].Content
				// The fixture also has two G0Z10 blocks before this tail.
				// The warning must identify the actual last retract.
				parts := strings.Split(z, "\n")
				if strings.Count(view, "可能重复") != n || strings.Count(view, "\n"+parts[len(parts)-1]+"\n") != n ||
					strings.Count(out, added) != n || strings.Count(out, "G90 G00 Z40\n") != n {
					t.Fatal(out, view)
				}
				a = append(a, selectAll(analyze(t, "two", src, d)))
			}
		}
	}
}
