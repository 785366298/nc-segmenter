package nc

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// v1.0.6 regression coverage for program-head ownership after a merge and
// readback. Every case is synthetic and exercises both supported dialects.
func TestV106HeadAuxiliaryWordsKeepStopWithSecondTool(t *testing.T) {
	// The audit baseline re-establishes absolute Z after G49.
	a := strings.NewReplacer("O1234", "O444", "T1M6", "N9T2M6", "H1", "H2", "M30", "M02").Replace(validBase)
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, work := range []string{"G54", "G55"} {
			for _, tc := range []struct {
				name, prefix, after string
			}{
				{"start-before-cancel", "M00 (MARK)", "S900M3\nG90 G40 G49 G80\nF120M8"},
				{"start-inline-cancel", "M00 (MARK)", "G90 G40 G49 G80 S900M3F120M8"},
				{"cooling-before-stop", "M08 (COOL)\nM00 (MARK)", "G90 G40 G49 G80 S900M3F120M8"},
				{"cooling-before-reverse", "M08 (COOL)\nM00 (MARK)", "N26g94g40g49g80 s920m4f105"},
				{"register-between", "M00 (MARK)", "H1\nG90 G40 G49 G80\nS900M3F120M8"},
				{"register-inline", "M00 (MARK)", "G40 D8 S00900.0\nM04 F120 M07\nG49 H01 G80"},
				{"reverse-first", "M00 (MARK)", "S900\nM4\nF120M8\nG40\n(note T2M6)\nG49G80"},
				{"speed-first", "M00 (MARK)", "S900\nG90 G40 G49 G80\nM3F120M8"},
				{"comment", "M00 (MARK)", "(S900M3)\nG90 G40 G49 G80\nS900M3F120M8"},
			} {
				for _, stop := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/stop=%t", d, work, tc.name, stop), func(t *testing.T) {
						b := replaceOnce(t, validBase, " G40 G49 G80", "")
						b = replaceOnce(t, b, "G54", work)
						b = replaceOnce(t, b, "T1M6\nS900M3F120M8", tc.prefix+"\nT1M6\n"+tc.after)
						p := analyze(t, "a", a, d)
						r := analyze(t, "b", b, d)
						plan := prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, Options{
							ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop,
						})
						q, mergedView := writeAndRead(t, plan, d)
						if len(q.Cards()) != 2 || q.Cards()[0].Red() || q.Cards()[1].Red() || !strings.Contains(mergedView, "M00 (MARK)") {
							t.Fatal(q.Cards())
						}
						tail := strings.Join(p.tailAt("40"), "\n") + "\n"
						if stop {
							tail += "M01\n"
						}
						if !strings.HasSuffix(q.Original(1), tail) || strings.Contains(q.Original(1), "(MARK)") {
							t.Fatal("misplaced join", q.Original(1))
						}
						for i, c := range q.Cards() {
							if c.Locked || c.End.Work != []string{"G54", work}[i] || c.End.Z != (Axis{40, true}) {
								t.Fatal(c)
							}
						}
						second := q.Original(2)
						if strings.Count(second, "M00 (MARK)") != 1 || q.Original(1)+second != plan.Outputs()[0].Content {
							t.Fatalf("second card lost stop or cooling\n%s", second)
						}
						// N renumbering inserts a label before each executable line.
						// Compare each source block and the exact stop/coolant text.
						start := q.Cards()[1].First - 1
						for i, want := range r.lines[2 : len(r.lines)-2] {
							got := q.lines[start+i]
							if blockText(got) != blockText(want) || !stop && got.Raw != want.Raw || stop && !want.any("N") && !strings.HasSuffix(got.Raw, want.Raw) {
								t.Fatal("changed B block", got.Raw, want.Raw)
							}
						}
						if strings.Contains(tc.prefix, "M08") && (!strings.Contains(second, "M08 (COOL)") || strings.Index(second, "M08") > strings.Index(second, "M00")) {
							t.Fatalf("cooling order changed\n%s", second)
						}
						requireSameCut(t, p, 0, q, 0)
						requireSameCut(t, r, 0, q, 1)
						single := prep(t, t.TempDir(), []Selection{{q, []int{2}}}, Options{ProgramNumber: 9})
						one, view := writeAndRead(t, single, d)
						head, _, ok := strings.Cut(second, "G0X0Y0")
						if !ok || !strings.Contains(view, head) || strings.Count(view, "M00 (MARK)") != 1 || len(one.Cards()) != 1 || one.Original(1) != "%\nO0009\n"+second {
							t.Fatalf("single second-tool export lost stop or changed setup\n%s\n%s", view, one.Original(1))
						}
						requireSameCut(t, r, 0, one, 0)
					})
				}
			}
		}
	}
}

// The previous safety tail supplies all cancellations in the running
// state. That alone must never make the next prologue self-contained.
func TestV106UnprovenHeadNeedsReview(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := analyze(t, "a", validBase, d)
		tail := strings.Join(base.tailAt("40"), "\n")
		a := strings.TrimSuffix(validBase, "M30\n%\n")
		b := "G21 G90 G17 G94 G54 G98\nM00 (CHECK)\nT2M6\n"
		_, body, _ := strings.Cut(validBase, "T1M6\n")
		for _, barrier := range []string{
			"G0X1", "G90 G40 G49 G80 Z10", "S900 M3 I1", "G43H2",
			"T3M6", "T3", "/S900", "M3", "G90G91", "G319", "M98P9", "#1=2",
		} {
			t.Run(string(d)+"/"+barrier, func(t *testing.T) {
				src := a + tail + "\nM01\n" + b + barrier + "\nG40 G49 G80\n" + body
				p := analyze(t, "uncertain", src, d)
				cuts := changes(p.lines)
				if at, setup := p.sourceHead(cuts[0].end+1, cuts[1], base.tailAt("40")); at != -1 || setup != noSetup {
					t.Fatal("borrowed a cancellation across", barrier)
				}
				requireRisk(t, p, 1, "程序头归属不确定")
				if barrier == "M98P9" || barrier == "#1=2" || barrier == "T3" {
					if len(p.Cards()) != 1 || !p.Cards()[0].Locked || p.Original(1) != src {
						t.Fatal(p.Cards())
					}
					if barrier == "T3" && p.Cards()[0].Tool != 0 {
						t.Fatal("conflicting selection must be unresolved", p.Cards())
					}
					return
				}
				if !strings.HasSuffix(p.Original(1), "M00 (CHECK)\n") || !strings.HasPrefix(p.Original(2), "T2M6\n") {
					t.Fatal("barrier crossed", p.Original(1), p.Original(2))
				}
				unproven := requireRisk(t, p, 2, "程序头归属不确定")
				if review, _ := unproven.Review(); !strings.Contains(review, "L20 M00") {
					t.Fatal("missing original stop location", review)
				}
			})
		}
		// A nonmatching safety height cannot prove the join either.
		src := a + strings.Replace(tail, "Z40", "Z35", 1) + "\n" + b + "G40 G49 G80\n" + body
		requireRisk(t, analyze(t, "height", src, d), 2, "程序头归属不确定")
	}
}

func TestV106RepeatedToolStateOnM06LineRequiresReview(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		for _, tc := range []struct {
			name, block, line string
		}{
			{"feed", "T2\nT02F321M6", "L18"},
			{"speed", "T2\nT02S810M6", "L18"},
			{"length", "T2\nT02H11M6", "L18"},
			{"radius", "T2\nT002D8M6", "L18"},
			{"compact", "T2T02F321M06", "L17"},
			{"compact-speed", "T2T02S810M06", "L17"},
			{"compact-length", "T2T02H11M06", "L17"},
			{"compact-radius", "T2T002D8M06", "L17"},
			{"label", "T2\n(note)\nN22t002g49f0321.0m06", "L19"},
			{"reverse", "T2\nM6T02S810", "L18"},
			{"after", "M6\nT2T02F321", "L18"},
			{"work", "T2\nT02G55M6", "L18"},
			{"coolant", "T2\nT02M08M6", "L18"},
		} {
			t.Run(fmt.Sprintf("%s/%s", d, tc.name), func(t *testing.T) {
				src := replaceOnce(t, base, secondChange, tc.block)
				p := analyze(t, "repeated", src, d)
				issue := tc.line + " 重申同号 T 夹带"
				if len(p.Cards()) != 5 || !p.Cards()[1].Red() || !strings.Contains(strings.Join(p.Cards()[1].Issues, "\n"), issue) {
					t.Fatalf("missing M06-line review %q: %+v", tc.block, p.Cards())
				}
				plan := requireRisk(t, p, 2, issue)
				if !strings.HasPrefix(p.Original(2), tc.block) || strings.Count(plan.Outputs()[0].Content, tc.block) != 1 {
					t.Fatal("source spelling changed", plan.Outputs()[0].Content)
				}
				view, ticket := plan.Review()
				if !strings.Contains(view, tc.block) {
					t.Fatal(view)
				}
				paths, err := ticket.Write(true, true)
				if err != nil || len(paths) != 2 {
					t.Fatal(paths, err)
				}
				data, err := os.ReadFile(paths[1])
				if err != nil || string(data) != plan.Outputs()[0].Content || !strings.Contains(string(data), tc.block) {
					t.Fatal(err, string(data))
				}
				record, err := os.ReadFile(paths[0])
				var accepted struct {
					Risk bool `json:"risk_accepted"`
				}
				if err != nil || json.Unmarshal(record, &accepted) != nil || !accepted.Risk {
					t.Fatal("missing risk acceptance", err)
				}
				requireRisk(t, analyze(t, "reread", string(data), d), 1, "重申同号 T 夹带")
				dir := t.TempDir()
				merged := prep(t, dir, []Selection{selectAll(p)}, Options{Merge: true, OptionalStop: true, Renumber: true, ProgramNumber: 88})
				review, all := merged.Review()
				if paths, err := all.Write(true, false); !merged.Risky() || !strings.Contains(review, issue) || err == nil || len(paths) != 0 {
					t.Fatal("ordinary merge bypassed risk", review, err)
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatal(files, err)
				}
			})
		}
		for _, word := range []string{"F321", "S810", "H11", "D8"} {
			split := "T2\nT02" + word + "\nM6"
			p := analyze(t, "split", replaceOnce(t, base, secondChange, split), d)
			requireRisk(t, p, 1, "预选刀至段末")
			requireRisk(t, p, 2, "核对 L18")
			// No repeated T on the setup line. It must remain usable.
			for _, block := range []string{"T02" + word + "M6", "T2\n" + word + "M6", "T2\nT02\n" + word + "M6"} {
				checkFiveChanges(t, d, replaceOnce(t, base, secondChange, block), block)
			}
		}
		for _, block := range []string{"T2T02M06", "T2\nT02M6", "T2\nT02G90G49M6"} {
			checkFiveChanges(t, d, replaceOnce(t, base, secondChange, block), block)
		}
	}
}

func TestV106OperationNameAcrossCommentLines(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, marker := range []struct {
			name, text, want string
		}{
			{"closing-line", "N20T2 (OP: SLOT B\n)", "SLOT B"},
			{"marker-split", "N20T2 (OP: SLOT\n B)", "SLOT B"},
			{"full-marker-split", "N20T2 (OP: SLOT B\n finish)", "SLOT B finish"},
			{"after-marker", "N20T2 (note) (op:\n SLOT B\n\tfinish)", "SLOT B finish"},
			{"inside-marker", "N20T2 (note) (o\nP\n: SLOT B)", "SLOT B"},
			{"nested", "N20T2 (OP: SLOT B  \n  (T9M6 ; % M30\n O123)\n\n finish) (other)", "SLOT B (T9M6 ; % M30 O123) finish"},
			{"repeated", "T02\nN20t2M6\nN31t002T2 (OP: SLOT B\nfinish)", "SLOT B finish"},
			{"gbk-crlf", "N20T2 (OP: \xb2\xe2\xca\xd4\n  SLOT B)", "\xb2\xe2\xca\xd4 SLOT B"},
		} {
			t.Run(fmt.Sprintf("%s/%s", d, marker.name), func(t *testing.T) {
				block := marker.text
				if marker.name != "repeated" {
					block += "\nM6"
				}
				src := replaceOnce(t, sample(t, string(d)+"_five"), secondChange, block)
				if marker.name == "gbk-crlf" {
					src = strings.ReplaceAll(src, "\n", "\r\n")
					block = strings.ReplaceAll(block, "\n", "\r\n")
				}
				checkFiveChanges(t, d, src, block)
				p := analyze(t, "comment", src, d)
				if len(p.Cards()) != 5 || p.Cards()[1].First != 17 || p.Cards()[1].Operation != marker.want {
					t.Fatalf("wrong card for %q: %+v", marker.text, p.Cards())
				}
				if !strings.Contains(p.Original(2), block) {
					t.Fatal("comment bytes changed", p.Original(2))
				}
				q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{Merge: true, ProgramNumber: 88}), d)
				if q.Cards()[1].Operation != marker.want || q.Original(2) != p.Original(2) {
					t.Fatalf("readback operation=%q\n%s", q.Cards()[1].Operation, q.Original(2))
				}
			})
		}
	}
}
