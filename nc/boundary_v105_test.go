package nc

import (
	"os"
	"strings"
	"testing"
)

func TestV105ToolAfterChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		for _, block := range []string{
			"M6\nT2\nT02", "T02M6\nT2", "M06T02\nN22t002",
			"T2\nM6\nT002T2", "M6\nT2\n(T9M6)\nN29\nT002\nt02t02",
		} {
			t.Run(string(d)+"/"+strings.ReplaceAll(block, "\n", "_"), func(t *testing.T) {
				src := replaceOnce(t, base, secondChange, block)
				checkFiveChanges(t, d, src, block)
				p := analyze(t, "after", src, d)
				// Once selected, every repetition leaves the tool installed
				// and does not arm a preselection, even between repetitions.
				first := 17
				if strings.HasPrefix(block, "M6\n") || strings.HasPrefix(block, "T2\n") {
					first++
				}
				for n := first; n <= 17+strings.Count(block, "\n"); n++ {
					if s, _ := p.BeforeLine(n + 1); s.Tool != 2 || s.Pending != 0 || s.Uncertain {
						t.Fatal(block, n, s)
					}
				}
			})
		}
		// An intervening executable block ends the group. This later T
		// is still pending and conflicts with the next explicit selection.
		for _, other := range []string{"G55", "M00", "S900", "G00 X5 Y5"} {
			block := "T02M6\n" + other + "\nT2"
			p := analyze(t, "later", replaceOnce(t, base, secondChange, block), d)
			if s, _ := p.BeforeLine(20); s.Pending != 2 {
				t.Fatal(block, s)
			}
			requireRisk(t, p, 2, "T 字冲突")
		}
		for _, block := range []string{"M6\nT2\nT3", "T2M6\n/T02", "M06T2\nT0", "M6\nT2\nT+02", "T2M6\nIF[#1]THENT2"} {
			p := analyze(t, "ambiguous", replaceOnce(t, validBase, "T1M6", block), d)
			c := p.Cards()[0]
			if c.Tool != 0 || c.Occurrence != 0 || c.End.Tool != 0 || c.ToolLabel() != "刀号待定" || !strings.Contains(p.Original(1), block) {
				t.Fatal(block, c)
			}
			requireRisk(t, p, 1, "换刀或预选刀不明确")
		}
	}
	for _, src := range []string{"T2M6\nT2\nM6", "M6\nT2\nT02\nM06", "T2M6\nT2M6"} {
		cuts := changes(Parse([]byte(src)))
		if len(cuts) != 2 || cuts[0].tool != 2 || cuts[1].tool != 2 || cuts[0].end >= cuts[1].start {
			t.Fatal("lost an actual M06", src, cuts)
		}
	}
}

func TestV105StateOnRepeatedTool(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		for _, pair := range [][2]string{{"T02", "F321"}, {"T002", "S810"}, {"T02", "H11"}, {"T002", "D8"}, {"N30t02g40", "F321"}} {
			for _, mid := range []string{pair[0] + pair[1], pair[1]} {
				block := "T2\n" + mid + "\nM6"
				src := replaceOnce(t, base, secondChange, block)
				p := analyze(t, "state", src, d)
				before, _ := p.BeforeLine(18)
				after, _ := p.BeforeLine(19)
				if before == after || len(p.Cards()) != 5 || p.Cards()[1].First != 19 {
					t.Fatal(mid, before, after, p.Cards())
				}
				requireRisk(t, p, 1, "预选刀至段末")
				single := requireRisk(t, p, 2, "预选刀不明确")
				if view, _ := single.Review(); !strings.Contains(view, "核对 L18") {
					t.Fatal("review missing the state-changing line", view)
				}
				plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{Merge: true, ProgramNumber: 88})
				_, ticket := plan.Review()
				if paths, err := ticket.Write(true, false); err == nil || len(paths) != 0 || !plan.Risky() {
					t.Fatal("ordinary approval of state change", paths, mid)
				}
				if !strings.Contains(plan.Outputs()[0].Content, block) || !strings.HasPrefix(src, p.Original(1)+p.Original(2)) {
					t.Fatal("state word changed or moved", mid)
				}
				paths, err := ticket.Write(true, true)
				if err != nil || len(paths) != 2 {
					t.Fatal(paths, err)
				}
				data, err := os.ReadFile(paths[1])
				if err != nil || string(data) != plan.Outputs()[0].Content || strings.Count(string(data), block) != 1 {
					t.Fatal("risk-approved merge lost the original block", mid, err)
				}
				q := analyze(t, "reread", string(data), d)
				requireRisk(t, q, 2, "预选刀不明确")
			}
		}
		checkFiveChanges(t, d, replaceOnce(t, base, secondChange, "T2\nT02\nM6"), "T2\nT02\nM6")
	}
}

func TestV105G80AtChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		idle := replaceOnce(t, base, "M05\n"+secondChange, "G80 M05\n"+secondChange)
		for _, mid := range []string{"G80", "N21g80 G40 G49", "T02G49g80"} {
			block := "T2\n" + mid + "\nM6"
			src := replaceOnce(t, idle, secondChange, block)
			p := analyze(t, "idle", src, d)
			before, _ := p.BeforeLine(18)
			after, _ := p.BeforeLine(19)
			if before != after || before.Motion != "" || before.Cycle != "G80" {
				t.Fatal(mid, before, after)
			}
			checkFiveChanges(t, d, src, block)
		}
		for _, mid := range []string{"G80", "G80 G40 G49", "T02G80"} {
			p := analyze(t, "clear", replaceOnce(t, base, secondChange, "T2\n"+mid+"\nM6"), d)
			a, _ := p.BeforeLine(18)
			b, _ := p.BeforeLine(19)
			if a.Motion != "G0" || b.Motion != "" {
				t.Fatal(a, b)
			}
			requireRisk(t, p, 1, "预选刀至段末")
			requireRisk(t, p, 2, "预选刀不明确")
		}
		for _, mid := range []string{"G00\nG80", "G80 G18\nG17", "G80X0", "G80M05", "G80 M01"} {
			p := analyze(t, "change", replaceOnce(t, idle, secondChange, "T2\n"+mid+"\nM6"), d)
			requireRisk(t, p, 1, "预选刀至段末")
			requireRisk(t, p, 2, "预选刀不明确")
		}
		p := analyze(t, "skip", replaceOnce(t, idle, secondChange, "T2\n/G80\nM6"), d)
		if len(p.Cards()) != 1 || !p.Cards()[0].Locked {
			t.Fatal(p.Cards())
		}
		requireRisk(t, p, 1, "条件跳段")
	}
}
