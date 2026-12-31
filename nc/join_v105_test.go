package nc

import (
	"fmt"
	"strings"
	"testing"
)

func TestV105ChangeAndCancellationInHead(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		a := strings.NewReplacer("O1234", "O444", "T1M6", "N9T2M6", "H1", "H2", "M30", "M02").Replace(validBase)
		p := analyze(t, "one", a, d)
		for _, work := range []string{"G54", "G55"} {
			for _, tc := range []struct{ name, omit, change string }{
				{"postMix", " G40 G49 G80", "M00 (MARK)\nT1M6\nG90 G40 G49 G80"},
				{"postLine", " G40 G49 G80", "M00 (MARK)\nT1M6 G40 G49 G80"},
				{"postFeed", " G94", "M00 (MARK)\nT1M6\nG94"},
				{"postAux", " G40 G49 G80", "M01 (MARK)\nM09 (OFF)\nT1M6\nG40 G49 G80 M05"},
				{"postCool", " G40 G49 G80", "M08 (MARK)\nM00 (STOP)\nT1M6\nG90G40G49G80"},
				{"repeatedFeed", " G40 G49 G80", "M00 (MARK)\nT1M6\nN1g94g40\n(note)\nG49G80M05"},
				{"onT", " G54", "M00 (MARK)\nT1M6 G54"},
				{"split", " G40 G49 G80", "M00 (MARK)\nM6\nT1\nT01\nG17 G21 G90 G40 G49 G80"},
			} {
				b := replaceOnce(t, validBase, tc.omit, "")
				b = replaceOnce(t, b, "T1M6", tc.change)
				b = replaceOnce(t, b, "G54", work)
				if tc.name == "postCool" {
					b = replaceOnce(t, b, "F120M8", "F120")
				}
				r := analyze(t, "two", b, d)
				for _, stop := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/stop=%t", d, work, tc.name, stop), func(t *testing.T) {
						opt := Options{ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop}
						plan := prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, opt)
						q, _ := writeAndRead(t, plan, d)
						tail := strings.Join(p.tailAt("40"), "\n") + "\n"
						if stop {
							tail += "M01\n"
						}
						if len(q.Cards()) != 2 || !strings.HasSuffix(q.Original(1), tail) ||
							!strings.Contains(q.Original(2), "(MARK)") || q.Original(1)+q.Original(2) != plan.Outputs()[0].Content {
							t.Fatal("wrong head ownership", q.Original(1), q.Original(2))
						}
						for i, c := range q.Cards() {
							if c.Locked || c.End.Work != []string{"G54", work}[i] || c.End.Z != (Axis{40, true}) {
								t.Fatal(c)
							}
						}
						// Match all original B blocks, including M08 before M00 and M06.
						start := q.Cards()[1].First - 1
						for i, l := range r.lines[2 : len(r.lines)-2] {
							got := q.lines[start+i]
							if blockText(got) != blockText(l) || !stop && got.Raw != l.Raw {
								t.Fatal(l.Raw, got.Raw)
							}
						}
						requireSameCut(t, p, 0, q, 0)
						requireSameCut(t, r, 0, q, 1)
						one, view := writeAndRead(t, prep(t, t.TempDir(), []Selection{{q, []int{2}}}, Options{ProgramNumber: 9}), d)
						head, _, ok := strings.Cut(q.Original(2), "S900M3")
						if !ok || !strings.Contains(view, head) || one.Original(1) != "%\nO0009\n"+q.Original(2) {
							t.Fatal("missing, moved or regenerated B setup", view, one.Original(1))
						}
						requireSameCut(t, r, 0, one, 0)
					})
				}
			}
		}
	}
}

// Do not use the previous tool's cancellations, or search past machining
// or another change, to make a partial setup look self-contained.
func TestV105IncompleteHead(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		p := analyze(t, "base", validBase, d)
		tail := p.tailAt("40")
		for _, barrier := range []string{"G0X1", "G43H1", "T2M6", "/G80", "G90G91", "M98P9"} {
			src := strings.Join(tail, "\n") + "\nG21 G90 G17 G94 G54 G98\nM00\nT1M6\n" + barrier + "\nG40 G49 G80"
			q := analyze(t, "partial", src, d)
			c := changes(q.lines)[0]
			if at, setup := q.sourceHead(0, c, tail); at != -1 || setup != noSetup {
				t.Fatal("unsafe prologue match", barrier, at, setup)
			}
		}
	}
}
