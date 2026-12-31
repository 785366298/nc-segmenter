package nc

import (
	"fmt"
	"strings"
	"testing"
)

func TestV104StopsInFileHead(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		a := strings.NewReplacer("O1234", "O444", "T1M6", "N9T2M6", "H1", "H2", "M30", "M02").Replace(validBase)
		p := analyze(t, "one", a, d)
		tail := strings.Join(p.tailAt("40"), "\n") + "\n"
		for _, work := range []string{"G54", "G55"} {
			for _, tc := range []struct{ before, after string }{
				{"M00", ""}, {"M01", ""}, {"M1", ""}, {"M08", ""}, {"M09\nM01", ""},
				{"M01\nM05", ""}, {"M01\nN17G90", ""}, {"N4m0 M09", ""}, {"M07", ""},
				{"G98 M01", ""},
				{"", "G40G49G80"}, {"M01", "G40\nG49 G80"},
			} {
				b := replaceOnce(t, validBase, "G54", work)
				if tc.before != "" {
					b = replaceOnce(t, b, "T1M6", tc.before+" (CHECK B)\nT1M6")
				}
				if tc.before == "M08" || tc.before == "M07" {
					b = replaceOnce(t, b, "F120M8", "F120")
				}
				if tc.after != "" {
					b = replaceOnce(t, b, " G40 G49 G80", "")
					b = replaceOnce(t, b, "T1M6", "T1M6\n"+tc.after)
				}
				r := analyze(t, "two", b, d)
				for _, stop := range []bool{false, true} {
					name := fmt.Sprintf("%s/%s/%s_%s/stop=%t", d, work, tc.before, tc.after, stop)
					t.Run(strings.ReplaceAll(name, "\n", "_"), func(t *testing.T) {
						opt := Options{ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop}
						plan := prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, opt)
						q, _ := writeAndRead(t, plan, d)
						suffix := tail
						if stop {
							suffix += "M01\n"
						}
						if len(q.segments) != 2 || !strings.HasSuffix(q.Original(1), suffix) ||
							strings.Contains(q.Original(1), "CHECK B") || q.Original(1)+q.Original(2) != plan.Outputs()[0].Content {
							t.Fatal("incorrect join", q.Original(1), q.Original(2))
						}
						for i, c := range q.Cards() {
							if c.Locked || c.End.Work != []string{"G54", work}[i] || c.End.Z != (Axis{40, true}) {
								t.Fatal(c)
							}
						}
						requireSameCut(t, p, 0, q, 0)
						requireSameCut(t, r, 0, q, 1)
						// Match every source block in order, including the auxiliary
						// instructions, then require the entire head in B2's preview.
						start := q.segments[1].First - 1
						for j, l := range r.lines[2 : len(r.lines)-2] {
							got := q.lines[start+j]
							if blockText(got) != blockText(l) || !stop && got.Raw != l.Raw {
								t.Fatal("lost or moved block", l.Raw, got.Raw)
							}
						}
						head, _, ok := strings.Cut(q.Original(2), "T1M6")
						if !ok || tc.before != "" && !strings.Contains(head, "CHECK B") {
							t.Fatal("missing original head", q.Original(2))
						}
						single := prep(t, t.TempDir(), []Selection{{q, []int{2}}}, Options{ProgramNumber: 9})
						one, view := writeAndRead(t, single, d)
						if !strings.Contains(view, head+"T1M6") || one.Original(1) != "%\nO0009\n"+q.Original(2) {
							t.Fatal("different standalone head or body", head, view, one.Original(1))
						}
						requireSameCut(t, r, 0, one, 0)
					})
				}
			}
		}
	}
}

func TestV104StopAfterExistingTail(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		tail := strings.Join(analyze(t, "base", validBase, d).tailAt("40"), "\n")
		tail = replaceOnce(t, tail, "M09\nM05", "M09 (A OFF)\nM05 (A STOP)\n(A NOTE)\nM01 (A END)")
		p := analyze(t, "one", replaceOnce(t, validBase, "M30", tail+"\nM30"), d)
		b := replaceOnce(t, validBase, "G54", "G55")
		r := analyze(t, "two", replaceOnce(t, b, "T1M6", "M01 (B CHECK)\nT1M6"), d)
		for _, stop := range []bool{false, true} {
			opt := Options{ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop}
			q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, opt), d)
			for _, mark := range []string{"A OFF", "A STOP", "A NOTE", "A END"} {
				if !strings.Contains(q.Original(1), mark) || strings.Contains(q.Original(2), mark) {
					t.Fatal("previous tail moved", mark, q.Original(2))
				}
			}
			if !strings.Contains(q.Original(2), "B CHECK") || strings.Count(q.Original(2), "M01") != 1 {
				t.Fatal(q.Original(2))
			}
		}
	}
}
