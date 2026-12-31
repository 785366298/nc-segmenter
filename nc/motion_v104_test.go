package nc

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestV104CycleHeightAfterFrameChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, tc := range []struct {
			holes string
			line  int
		}{
			{"G83Z-4R2Q1\nG43H2X5", 9},
			{"G83Z-4R2Q1\nH02\nX5", 10},
			{"G83Z-4R2Q1\nG44H1X5", 9},
			{"G83Z-4R2Q1\nG55X5Y1", 9},
			{"G83Z-4R2Q1\nG49\nG43H001\nX5", 11},
			{"G99G81Z-4R2\nX2\nG55\nG54\nG98X5Y1", 12},
			{"G83Z-4R2Q1\nH02\nH1\nX5Z-2", 11},
			{"G99G83Z-4R2Q1\nX3\nG55\nX5Y1", 11},
		} {
			t.Run(string(d)+"/"+strings.ReplaceAll(tc.holes, "\n", "_"), func(t *testing.T) {
				body := tc.holes + "\nG80"
				src := replaceOnce(t, validBase, "G1Z-1", body)
				p := analyze(t, "holes", src, d)
				if c := p.Cards()[0]; !c.End.Z.Known || c.ZKnown || c.TimeKnown {
					t.Fatal("later absolute Z must not prove a hole's starting height", c)
				}
				message := fmt.Sprintf("L%d 固定循环续孔起始高度", tc.line)
				plan := requireRisk(t, p, 1, message)
				_, ticket := plan.Review()
				paths, err := ticket.Write(true, true)
				if err != nil || len(paths) != 2 {
					t.Fatal(paths, err)
				}
				var audit struct {
					Accepted bool `json:"risk_accepted"`
				}
				record, err := os.ReadFile(paths[0])
				if err != nil || json.Unmarshal(record, &audit) != nil || !audit.Accepted {
					t.Fatal("missing risk confirmation", err)
				}
				data, err := os.ReadFile(paths[1])
				if err != nil || string(data) != plan.Outputs()[0].Content || !strings.Contains(string(data), body) {
					t.Fatal("changed cycle blocks", err)
				}
				requireRisk(t, analyze(t, "again", string(data), d), 1, message)
			})
		}
	}
}

func TestV104CycleHeightControls(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, next := range []string{
			"G43H001X5\nH01\nG54Y1",
			"G99X5\nG98Y1",
			"G80\nG90G0G43H02Z10\nG83Z-4R2Q1\nX5",
			"G80\nG55G90G0X1Y2\nG44H1Z12\nG81Z-3R2\nX5",
			"H2", // No continuation before cancellation.
		} {
			body := "G83Z-4R2Q1\n" + next + "\nG80"
			p := analyze(t, "holes", replaceOnce(t, validBase, "G1Z-1", body), d)
			q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 9}), d)
			if !strings.Contains(q.Original(1), body) {
				t.Fatal(q.Original(1))
			}
		}
		p := analyze(t, "noZ", replaceOnce(t, validBase, "G1Z-1", "G83Z-4R2Q1\nG80\nG43H2\nG83Z-4R2Q1\nG80"), d)
		requireRisk(t, p, 1, "L11 固定循环起始高度未知")
	}
}
