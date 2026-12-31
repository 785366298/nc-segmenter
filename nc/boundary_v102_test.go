package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestV102JoinedCommentAtToolChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		for _, tc := range []struct {
			prefix string
			joined bool
			close  int
		}{
			{"M05 (note\n)", true, 17},
			{"M05 (note\n(T99 M06)\n) ", true, 18},
			{"M05\n(note\n(T99 M06)\n) ", false, 19},
			{"M05 (note\nT99M06)\n", false, 18},
		} {
			src := replaceOnce(t, base, "M05\nN20", tc.prefix+"N20")
			p := analyze(t, "bridge", src, d)
			cards := p.Cards()
			var raw strings.Builder
			for _, c := range cards {
				raw.WriteString(p.Original(c.Number))
				lines := Parse([]byte(p.Original(c.Number)))
				if lines[len(lines)-1].openComment {
					t.Fatal("cut in comment", c)
				}
			}
			if raw.String() != src || len(changes(p.lines)) != 5 {
				t.Fatal("lost lines or real change", cards)
			}
			if tc.joined {
				first := cards[0]
				if len(cards) != 4 || !first.Red() || !first.Locked || !strings.Contains(p.Original(1), "N20T2") {
					t.Fatal(cards)
				}
				for _, part := range []string{"L16", fmt.Sprintf("L%d", tc.close), "跨行注释", "完整行", "T02"} {
					if !strings.Contains(strings.Join(first.Issues, "\n"), part) {
						t.Fatal(first.Issues)
					}
				}
				requireRisk(t, p, 1, "跨行注释")
			} else {
				if len(cards) != 5 || cards[1].Tool != 2 || cards[0].Locked || cards[1].Locked {
					t.Fatal(cards)
				}
				q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 9, Renumber: true}), d)
				requireSameCut(t, p, 1, q, 0)
			}
		}
	}
}

func TestV102MacroFeatureConflict(t *testing.T) {
	cfg := DefaultConfig()
	for _, src := range []string{
		"G05.1 Q0\nIF[#1 EQ 1] THEN G61.1",
		"G61.1\nIF[#1 EQ 1] THEN G05.1",
		"G61.1\nG05.1 Q#1",
		"G05.1 Q0\n/IF[#3] G84.2",
		"IF[#1] G61.1\nIF[#2] M29",
		"G05.1 Q0\nIF[#1EQ1]THENG61.1",
		"G61.1\nif[#2]thenm29",
	} {
		if cfg.Detect([]byte(src)) != Unknown {
			t.Fatal("auto-detected", src)
		}
		if _, e := cfg.Analyze("unknown", []byte(src), Unknown, "40"); e == nil {
			t.Fatal("auto accepted", src)
		}
		for _, d := range []Dialect{Fanuc, Mitsubishi} {
			p := analyze(t, "macro", src, d)
			if p.Dialect() != d || !p.Cards()[0].Red() || p.Original(1) != src {
				t.Fatal(p.Cards())
			}
		}
	}
	if cfg.Detect([]byte("G05.1 Q0\nIF[#1] (G61.1) ;G84.2")) != Fanuc ||
		cfg.Detect([]byte("G61.1\n( IF[#2] THEN\n(G05.1) M29 )")) != Mitsubishi ||
		cfg.Detect([]byte("IF[#1] G61.1")) != Unknown {
		t.Fatal("macro-only or commented feature")
	}
}

func TestV102UncertainToolAcrossLines(t *testing.T) {
	for _, change := range []string{"T1\nT2\nM6", "T1\nM6T2", "T1\n(fake T9)\nT02\nM06", "/T1\nM6", "N10 /2T1\nM6", "M6\n/T1", "T1\n/T2\nM6"} {
		src := replaceOnce(t, validBase, "T1M6", change)
		p := analyze(t, "mock", src, Fanuc)
		c := p.Cards()[0]
		if c.Tool != 0 || c.Occurrence != 0 || c.End.Tool != 0 || c.ToolLabel() != "刀号待定" || p.Original(1) != src {
			t.Fatal(change, c)
		}
		plan := requireRisk(t, p, 1, "换刀或预选刀不明确")
		view, ticket := plan.Review()
		out := plan.Outputs()[0]
		if !strings.Contains(view, "段01  刀号待定") || strings.Contains(view, "第1次") || out.Name != "mock_01_刀号待定.nc" || !strings.Contains(out.Content, change) {
			t.Fatal(out, view)
		}
		paths, e := ticket.Write(true, true)
		if e != nil || len(paths) != 2 || !strings.HasSuffix(paths[1], out.Name) {
			t.Fatal(paths, e)
		}
		data, e := os.ReadFile(paths[1])
		if e != nil || string(data) != out.Content {
			t.Fatal("conflict loss", e)
		}
	}
}

func TestV102UnclosedCommentStart(t *testing.T) {
	for _, tc := range []struct {
		insert string
		n      int
	}{
		{"(closed\n) (unclosed\n", 9},
		{"(first\n) (next\n) (third\n", 10},
		{"(first\n(nested)\n) (next (nested)\n", 10},
		{"(first\n)\n(next\n", 10},
	} {
		requireBlocked(t, replaceOnce(t, validBase, "G1Z-1", tc.insert+"G1Z-1"), fmt.Sprintf("L%d 注释未闭合", tc.n))
	}
}

func TestV102PhysicalDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		before, after, warning string
		lines                  []string
	}{
		{"G49M9", "M9", "刀长补偿未取消", []string{"L7 ", "L14"}},
		{"G1Z-1", "G1G41D1Z-1", "半径补偿未取消", []string{"L8 ", "L14"}},
		{"G1Z-1", "G1Z-1\nG42D1", "半径补偿未取消", []string{"L9 ", "L15"}},
		{"T1M6", "T1\nT2\nM6", "换刀或预选刀不明确", []string{"L4", "L5", "L6"}},
		{"T1M6", "T1\nM6T2", "换刀或预选刀不明确", []string{"L4", "L5"}},
	} {
		p := analyze(t, "diagnostic", replaceOnce(t, validBase, tc.before, tc.after), Fanuc)
		requireRisk(t, p, 1, tc.warning)
		for _, issue := range p.Cards()[0].Issues {
			if strings.Contains(issue, tc.warning) {
				for _, line := range tc.lines {
					if !strings.Contains(issue, line) {
						t.Fatal("missing physical line", issue)
					}
				}
			}
		}
	}
}
