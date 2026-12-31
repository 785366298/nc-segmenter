package nc

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Keep the feature at L4 and replace the first tool's cut with one hole.
func singleTap(t *testing.T, block string) string {
	t.Helper()
	first, _, ok := strings.Cut(sample(t, "fanuc_five"), secondChange)
	if !ok {
		t.Fatal("missing second tool")
	}
	return replaceOnce(t, first, "G01 Z-1.5\nX12.5", block+"\nG80") + "M30\n%\n"
}

func writeReviewedCycle(t *testing.T, sel Selection, block, issue string) string {
	t.Helper()
	merge := len(sel.Numbers) > 1
	dir := t.TempDir()
	plan := prep(t, dir, []Selection{sel}, Options{
		Merge: merge, OptionalStop: merge, Renumber: merge, ProgramNumber: 88,
	})
	view, ticket := plan.Review()
	if !plan.Risky() || !strings.Contains(view, issue) || !strings.Contains(view, block) {
		t.Fatalf("missing cycle review %q\n%s", issue, view)
	}
	if paths, err := ticket.Write(true, false); err == nil || len(paths) != 0 {
		t.Fatal("ordinary approval bypassed review", paths, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	paths, err := ticket.Write(true, true)
	if err != nil || len(paths) != 2 {
		t.Fatal(paths, err)
	}
	data, err := os.ReadFile(paths[1])
	out := plan.Outputs()[0]
	if err != nil || string(data) != out.Content || strings.Count(out.Content, block+"\n") != 1 {
		t.Fatal("changed cycle bytes", err, out.Content)
	}
	var log struct {
		Version   string
		Confirmed bool              `json:"preview_confirmed"`
		Risk      bool              `json:"risk_accepted"`
		Hashes    map[string]string `json:"sha256"`
	}
	record, err := os.ReadFile(paths[0])
	if err != nil || json.Unmarshal(record, &log) != nil || !log.Confirmed || !log.Risk ||
		log.Version != Version || log.Hashes[out.Name] != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatal("invalid risk confirmation", err, string(record))
	}
	if merge && (strings.Count(out.Content, "\nM01\n") != 4 || !strings.Contains(out.Content, "\nN10 ")) {
		t.Fatal("missing M01 or N renumbering", out.Content)
	}
	return out.Content
}

func TestV107ConflictingRigidCycle(t *testing.T) {
	cfg := DefaultConfig()
	const hole = "G99 G84.2 X6 Y6 Z-6 R2"
	five := replaceOnce(t, sample(t, "fanuc_five"), "G99 G83 X6 Y6 Z-6 R2 Q1", hole)
	const tap = "G84.2Z-4R2"
	const lower = "n81g084.20Z-4R2"
	for _, tc := range []struct {
		name, src, block  string
		count, card, line int
		merge             bool
	}{
		{"fourth", five, hole, 5, 4, 46, false},
		{"all", five, hole, 5, 4, 46, true},
		{"single", singleTap(t, tap), tap, 1, 1, 11, false},
		{"compact", replaceOnce(t, singleTap(t, lower), "G05.1 Q0", "g5.1q0"), lower, 1, 1, 11, false},
	} {
		for _, d := range []Dialect{Fanuc, Mitsubishi} {
			t.Run(tc.name+"/"+string(d), func(t *testing.T) {
				if _, err := cfg.Analyze("both.nc", []byte(tc.src), Unknown, "40"); err == nil || cfg.Detect([]byte(tc.src)) != Unknown {
					t.Fatal("guessed a dialect")
				}
				p := analyze(t, "both", tc.src, d)
				cards := p.Cards()
				if len(cards) != tc.count || !strings.Contains(p.Original(tc.card), tc.block+"\n") {
					t.Fatal(cards)
				}
				const rigid = "刚性攻丝须复核同步"
				reason := rigid
				if d == Fanuc {
					reason = "G84.2，须复核方言"
					for _, c := range cards {
						if c.Red() != (c.Number == tc.card) {
							t.Fatalf("unexpected risk distribution: %+v", cards)
						}
					}
				}
				var issue string
				for _, msg := range cards[tc.card-1].Issues {
					if strings.HasPrefix(msg, fmt.Sprintf("L%d ", tc.line)) && strings.Contains(msg, reason) {
						issue = msg
						break
					}
				}
				if issue == "" {
					t.Fatal("missing cycle warning on source line", tc.line, cards[tc.card-1].Issues)
				}
				sel := Selection{p, []int{tc.card}}
				if tc.merge {
					sel = selectAll(p)
				}
				data := writeReviewedCycle(t, sel, tc.block, issue)
				// The isolated fourth tool no longer contains G05.1. A
				// unique Mitsubishi feature must still reject Fanuc.
				if tc.count == 5 && !tc.merge {
					if _, err := cfg.Analyze("one.nc", []byte(data), Fanuc, "40"); err == nil || !strings.Contains(err.Error(), "所选系统与特征冲突") {
						t.Fatal("accepted conflicting choice", err)
					}
					q := analyze(t, "one", data, Unknown)
					if q.Dialect() != Mitsubishi || len(q.Cards()) != 1 {
						t.Fatal(q.Dialect(), q.Cards())
					}
					requireRisk(t, q, 1, rigid)
				} else {
					if cfg.Detect([]byte(data)) != Unknown {
						t.Fatal("lost a feature on export", data)
					}
					q := analyze(t, "again", data, d)
					if len(q.Cards()) != tc.count {
						t.Fatal(q.Cards())
					}
					requireRisk(t, q, tc.card, reason)
				}
			})
		}
	}
}

func TestV107SpecialCodeRules(t *testing.T) {
	for _, code := range []string{"G84.1", "G73.5", "G83.2", "G89.3"} {
		p := analyze(t, "variant", singleTap(t, code+"Z-4R2"), Fanuc)
		requireRisk(t, p, 1, "未支持的固定循环变体 "+code+"，须复核方言")
	}
	// A declared rigid word earlier on the same line cannot authorize
	// a different word. Nor does a detection feature grant rigid support.
	p := analyze(t, "mixed", singleTap(t, "M29G84.2Z-4R2"), Fanuc)
	requireRisk(t, p, 1, "G84.2，须复核方言")
	requireRisk(t, p, 1, "刚性攻丝须复核同步")
	opposite := replaceOnce(t, singleTap(t, "M29\nG84Z-4R2"), "G05.1 Q0", "G61.1")
	requireRisk(t, analyze(t, "opposite", opposite, Mitsubishi), 1, "未知 M 指令 M29")
	requireRisk(t, analyze(t, "opposite", opposite, Fanuc), 1, "刚性攻丝须复核同步")

	custom := replaceOnce(t, string(defaults), `"rigid": ["G84.2"]`, `"rigid": ["g074.30", "G84"]`)
	cfg, err := LoadConfig([]byte(custom))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code string
		d    Dialect
		want string
	}{
		{"G84.2", Mitsubishi, "未支持的固定循环变体 G84.2"},
		{"G74.3", Mitsubishi, "刚性攻丝须复核同步"},
		{"G74.3", Fanuc, "G74.3，须复核方言"},
		{"G84", Fanuc, "G84，须复核方言"},
	} {
		src := replaceOnce(t, singleTap(t, tc.code+"Z-4R2"), "G05.1 Q0\n", "")
		p, err := cfg.Analyze("custom.nc", []byte(src), tc.d, "40")
		if err != nil {
			t.Fatal(err)
		}
		requireRisk(t, p, 1, tc.want)
	}
}
