package nc

import (
	"os"
	"strings"
	"testing"
)

// Verify the mode before T, not just after the original G00 has run.
// The fixture's positioning block can otherwise hide a missing restore.
func checkRapidChange(t *testing.T, src, q *Program, index int, restored bool) {
	t.Helper()
	s := q.segments[index]
	if s.Tool != 2 || s.Locked || s.Red() {
		t.Fatal(s.Card)
	}
	foundT := false
	for i := s.First - 1; i < s.Last; i++ {
		l := q.lines[i]
		if !foundT && l.any("T") {
			foundT = true
			if restored && (i == 0 || q.lines[i-1].Raw != "G0" || q.steps[i].before.Motion != "G0") {
				t.Fatal("missing motion before selection", q.Original(index+1))
			}
		}
		if !l.any("XYZ") {
			continue
		}
		a := q.steps[i+1].before
		if !foundT || !l.has('X', 5) || !l.has('Y', 5) || a.Motion != "G0" || a.Work != "G55" {
			t.Fatal("wrong positioning", l.Raw, a)
		}
		if firstCut(t, q, s).Motion != "G1" {
			t.Fatal("first cut is not linear", q.Original(index+1))
		}
		requireSameCut(t, src, 1, q, index)
		return
	}
	t.Fatal("missing positioning block")
}

func TestV107RapidAtRepeatedTool(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		other := analyze(t, "first", base, d)
		for _, tc := range []struct {
			name, block string
		}{
			{"inline", "T2\nT002G00M6"},
			{"compact", "T2T002G00M6"},
			{"separate", "T2\nT002G00\nM6"},
			{"once", "T002G00M6"},
			{"reordered", "N20t2\n(note)\nn22m06g0t002"},
			{"twice", "T2\nG00\nT002G00M6"},
			{"inherited", "T2T002G00M6"},
		} {
			t.Run(string(d)+"/"+tc.name, func(t *testing.T) {
				src := replaceOnce(t, base, secondChange, tc.block)
				if tc.name == "inherited" {
					src = replaceOnce(t, src, "G00 X5 Y5", "X5 Y5")
				}
				p := analyze(t, "second", src, d)
				cards := p.Cards()
				if len(cards) != 5 || cards[1].Start.Motion != "G0" || !strings.HasPrefix(p.Original(2), tc.block+"\n") {
					t.Fatal(cards)
				}
				checkRapidChange(t, p, p, 1, false)
				single := Options{ProgramNumber: 88}
				merged := Options{ProgramNumber: 88, Merge: true, OptionalStop: true, Renumber: true}
				for _, path := range []string{"independent", "cross-file", "continuous"} {
					t.Run(path, func(t *testing.T) {
						in := []Selection{{p, []int{2}}}
						opt, count, index := single, 1, 0
						switch path {
						case "cross-file":
							in = []Selection{{other, []int{1}}, {p, []int{2, 3, 4, 5}}}
							opt, count, index = merged, 5, 1
						case "continuous":
							in = []Selection{selectAll(p)}
							opt, count, index = merged, 5, 1
						}
						plan := prep(t, t.TempDir(), in, opt)
						q, view := writeAndRead(t, plan, d)
						data := plan.Outputs()[0].Content
						if len(q.Cards()) != count {
							t.Fatal(q.Cards())
						}
						if opt.Merge {
							if strings.Count(data, "\nM01\n") != 4 || !strings.Contains(data, "\nN10 ") {
								t.Fatal("expected M01 and N renumbering", data)
							}
						} else if !strings.Contains(view, tc.block) || !strings.Contains(data, p.Original(2)) {
							t.Fatal("changed source or missing change in preview", view, data)
						}
						restore := tc.name != "once" && path != "continuous"
						want := 0
						if restore {
							want = 1
						}
						if strings.Count(data, "\nG0\n") != want || strings.Count(view, "\nG0\n") != want {
							t.Fatal("unexpected generated mode count", view, data)
						}
						checkRapidChange(t, p, q, index, restore)
						again := prep(t, t.TempDir(), []Selection{selectAll(q)}, Options{ProgramNumber: 89, Merge: opt.Merge})
						r, _ := writeAndRead(t, again, d)
						if len(r.Cards()) != count || strings.Count(again.Outputs()[0].Content, "\nG0\n") != want {
							t.Fatal("second export changed the tool count or duplicated the restore", r.Cards())
						}
						checkRapidChange(t, p, r, index, restore)
					})
				}
			})
		}
	}
}

func TestV107RealChangeAtRepeatedTool(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		for _, word := range []string{"G80", "G01", "G00F321", "S810G00", "G00H11", "D8G00", "G00X3"} {
			for _, sep := range []string{"\n", ""} {
				block := "T2" + sep + "T002" + word + "M6"
				p := analyze(t, "changed", replaceOnce(t, base, secondChange, block), d)
				if len(p.Cards()) != 5 || p.Cards()[1].Start.Motion != "G0" {
					t.Fatal(block, p.Cards())
				}
				const issue = "重申同号 T 夹带状态字"
				plan := requireRisk(t, p, 2, issue)
				if !strings.Contains(plan.Outputs()[0].Content, block+"\n") {
					t.Fatal("changed original", block)
				}
				_, ticket := plan.Review()
				paths, err := ticket.Write(true, true)
				if err != nil || len(paths) != 2 {
					t.Fatal(paths, err)
				}
				data, err := os.ReadFile(paths[1])
				if err != nil || string(data) != plan.Outputs()[0].Content {
					t.Fatal("change differs from preview", err)
				}
				requireRisk(t, analyze(t, "again", string(data), d), 1, issue)
			}
		}
	}
}
