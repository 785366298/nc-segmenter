package nc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkFiveChanges(t *testing.T, d Dialect, src, block string) {
	t.Helper()
	p := analyze(t, "five", src, d)
	check := func(q *Program) {
		t.Helper()
		cards := q.Cards()
		if len(cards) != 5 {
			t.Fatalf("%q: got %d cards, first issues %v", block, len(cards), cards[0].Issues)
		}
		for i, c := range cards {
			if c.Red() || c.Locked || c.Tool != []int{1, 2, 1, 3, 2}[i] || c.Occurrence != []int{1, 1, 2, 1, 2}[i] || c.End.Pending != 0 {
				t.Fatalf("%q: %+v", block, c)
			}
		}
		if !strings.HasPrefix(q.Original(2), block) {
			t.Fatal("split change", q.Original(2))
		}
	}
	check(p)
	var raw strings.Builder
	for i := 1; i <= 5; i++ {
		raw.WriteString(p.Original(i))
	}
	if raw.String() != src {
		t.Fatal("changed source bytes")
	}
	q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{Merge: true, ProgramNumber: 22}), d)
	check(q)
	one, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 22}), d)
	requireSameCut(t, p, 1, one, 0)
	if !strings.Contains(one.Original(1), block) {
		t.Fatal("lost original selection", one.Original(1))
	}
}

func TestV103RepeatedTool(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		const original = "N20T2 (OP: SLOT B)\nM6"
		for _, block := range []string{
			"T2\n" + original, "T02\nT002\n" + original, "T2\nN20T02\nM06",
			"T2\n(T3)\nM6T02", "N10T02\nT2M06", "T02\nG90\nT2\nM6", "T02G90\nT2\nM6",
		} {
			checkFiveChanges(t, d, replaceOnce(t, src, original, block), block)
		}
		for _, block := range []string{"T3\n" + original, "T2\nT3\n" + original, "T2\nT3M6", "T3\nT03\nT2M6"} {
			p := analyze(t, "conflict", replaceOnce(t, src, original, block), d)
			c := p.Cards()[0]
			if !c.Locked || c.Tool != 0 || c.Occurrence != 0 {
				t.Fatal(block, c)
			}
			requireRisk(t, p, 1, "T 字冲突")
		}
	}
}

func TestV103CompactToolCondition(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, block := range []string{
			"T1\nIF[#1EQ1]THENT2\nM6", "T1\nIF[#1EQ1]THEN T2\nM6",
			"N1T1\nN2if[#1]thent02\nM06", "T1\nIF[#1]THENT1\nM6", "IF[#1]THENT2\nT1M6",
			"T1\nIF[#1]THENT2\nT1\nM6", "/T1\nT1M6", "T1\nIF[#1]THENT1ELSET2\nM6",
		} {
			src := replaceOnce(t, validBase, "T1M6", block)
			p := analyze(t, "mock", src, d)
			c := p.Cards()[0]
			if c.Tool != 0 || c.Occurrence != 0 || c.End.Tool != 0 || c.ToolLabel() != "刀号待定" || p.Original(1) != src {
				t.Fatalf("%q: %+v", block, c)
			}
			plan := requireRisk(t, p, 1, "换刀或预选刀不明确")
			view, ticket := plan.Review()
			out := plan.Outputs()[0]
			if !strings.Contains(view, "段01  刀号待定") || strings.Contains(view, "第1次") || out.Name != "mock_01_刀号待定.nc" {
				t.Fatal(view, out.Name)
			}
			paths, err := ticket.Write(true, true)
			if err != nil || len(paths) != 2 || filepath.Base(paths[1]) != out.Name {
				t.Fatal(paths, err)
			}
			got, err := os.ReadFile(paths[1])
			if err != nil || string(got) != out.Content || !strings.Contains(string(got), block) {
				t.Fatal("conditional changed", err)
			}
		}
	}
}

func TestV103RepeatedModesAtChange(t *testing.T) {
	const start = "N20T2 (OP: SLOT B)\n"
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		for _, mid := range []string{"G90", "G90 G17", "N30g17g90", "(T7)\nG90\nN77\nG17", "G21G94G54G98"} {
			block := start + mid + "\nM6"
			checkFiveChanges(t, d, replaceOnce(t, src, start+"M6", block), block)
		}
		for _, mid := range []string{"G91", "G18", "G90X2", "G0X1\nG90", "G1X3", "/G90", "M09", "G91\nG90"} {
			p := analyze(t, "preselect", replaceOnce(t, src, start, start+mid+"\n"), d)
			requireRisk(t, p, 1, "预选刀至段末")
			requireRisk(t, p, 2, "预选刀不明确")
		}
	}
}
