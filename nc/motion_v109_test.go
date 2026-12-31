package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestV109CyclePlaneBlocks(t *testing.T) {
	const original = "X10\nG80\n"
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		five := sample(t, string(d)+"_five")
		for _, tc := range []struct {
			name, blocks string
			lines        []int
		}{
			{"G18-back", "G18\nG17\nX10\nG80", []int{47}},
			{"G19-back", "G19\nG17\nX10\nG80", []int{47}},
			{"G18-cancel", "G18\nG80", []int{47}},
			{"both", "N470g018 (check)\nG19 F80\nG17\nG80", []int{47, 48}},
			{"next-hole", "G18\nX10\nG80", []int{47, 48}},
			{"same-block", "G19 X10\nG80", []int{47}},
			{"cancel-first", "X10\nG80\nG18", nil},
			{"stay-XY", "G17\nX10\nG80", nil},
		} {
			t.Run(string(d)+"/"+tc.name, func(t *testing.T) {
				src := replaceOnce(t, five, original, tc.blocks+"\n")
				p := analyze(t, "planes", src, Unknown)
				cards := p.Cards()
				if p.Dialect() != d || len(cards) != 5 || cards[3].End.Cycle != "G80" {
					t.Fatal(p.Dialect(), cards)
				}
				risky := len(tc.lines) > 0
				card := cards[3]
				if card.Red() != risky || len(card.Issues) != len(tc.lines) {
					t.Fatal(card.Issues)
				}
				body := "G99 G83 X6 Y6 Z-6 R2 Q1\n" + tc.blocks + "\n"
				if !strings.Contains(p.Original(4), body) {
					t.Fatal("source changed", p.Original(4))
				}
				for _, merge := range []bool{false, true} {
					sel := Selection{p, []int{4}}
					if merge {
						sel = selectAll(p)
					}
					dir := t.TempDir()
					plan := prep(t, dir, []Selection{sel}, Options{Merge: merge, ProgramNumber: 4200})
					review, ticket := plan.Review()
					if plan.Risky() != risky {
						t.Fatal(review)
					}
					for i, line := range tc.lines {
						want := fmt.Sprintf("L%d 非 XY 平面固定循环", line)
						if !strings.HasPrefix(card.Issues[i], want) || !strings.Contains(review, want) {
							t.Fatal(card.Issues, review)
						}
					}
					if risky {
						if paths, err := ticket.Write(true, false); err == nil || len(paths) != 0 {
							t.Fatal("ordinary approval bypassed risk review", paths, err)
						}
						if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
							t.Fatal(files, err)
						}
					}
					paths, err := ticket.Write(true, risky)
					if err != nil || len(paths) != 2 {
						t.Fatal(paths, err)
					}
					data, err := os.ReadFile(paths[1])
					if err != nil || string(data) != plan.Outputs()[0].Content || strings.Count(string(data), p.Original(4)) != 1 {
						t.Fatal("changed fourth tool", err, string(data))
					}
				}
			})
		}
	}
}
