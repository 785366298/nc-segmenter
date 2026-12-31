package nc

import (
	"strings"
	"testing"
)

const secondChange = "N20T2 (OP: SLOT B)\nM6"

func TestV104SameLineTools(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		for _, block := range []string{
			"N20T02T2M6", "T2 T02\nM6", "T002M06T02", "M6\nT2T002",
			"T2\nN20t02t2t002M06", "T2T02\nG17\nT002M6", "T2\nN20T02M6",
		} {
			t.Run(string(d)+"/"+strings.ReplaceAll(block, "\n", "_"), func(t *testing.T) {
				raw := replaceOnce(t, src, secondChange, block)
				checkFiveChanges(t, d, raw, block)
				p := analyze(t, "five", raw, d)
				if p.Cards()[4].ToolLabel() != "T02 第2次" {
					t.Fatal(p.Cards())
				}
				if strings.HasPrefix(block, "T2 T02\n") {
					before, _ := p.BeforeLine(18)
					if before.Tool != 1 || before.Pending != 2 || before.Uncertain {
						t.Fatal(before)
					}
				}
			})
		}
		for _, block := range []string{
			"N20T02T3M6", "T2 T3 T02\nM6", "T2T02\nT3M6", "/T02T2\nM6",
			"IF[#1]THENT2T02\nM6", "T2T+02M6", "T0T0M6",
		} {
			p := analyze(t, "conflict", replaceOnce(t, src, secondChange, block), d)
			if c := p.Cards()[0]; !c.Locked || c.Tool != 0 || !strings.Contains(p.Original(1), block) {
				t.Fatal(block, c)
			}
			requireRisk(t, p, 1, "换刀或预选刀不明确")
		}
	}
}

func TestV104UnchangedModesAtChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		for _, mid := range []string{
			"G40", "G49", "G40G49", "G00", "G90G17", "N3g40g00\n(note)\nG49 G17",
		} {
			t.Run(string(d)+"/"+strings.ReplaceAll(mid, "\n", "_"), func(t *testing.T) {
				block := "T2\n" + mid + "\nM6"
				checkFiveChanges(t, d, replaceOnce(t, src, secondChange, block), block)
			})
		}
		for _, mid := range []string{
			"G1", "G1\nG00", "G18\nG17", "G43H1\nG49", "G41D2\nG40",
			"G00Z25", "G49X12.5", "G40M9", "G00M01", "G40\nM05", "/G00", "G80",
		} {
			// G80 also clears the current motion mode in this state.
			p := analyze(t, "preselect", replaceOnce(t, src, secondChange, "T2\n"+mid+"\nM6"), d)
			requireRisk(t, p, 1, "预选刀至段末")
			requireRisk(t, p, 2, "预选刀不明确")
		}
		for _, mid := range []string{"/G40", "N5/2G49"} {
			p := analyze(t, "skip", replaceOnce(t, src, secondChange, "T2\n"+mid+"\nM6"), d)
			if len(p.Cards()) != 1 || !p.Cards()[0].Locked {
				t.Fatal(mid, p.Cards())
			}
			requireRisk(t, p, 1, "条件跳段")
		}
	}
}
