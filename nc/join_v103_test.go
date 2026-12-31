package nc

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Use the existing synthetic single-tool control for the first two tools.
// Only the second selects the return mode needed by the third.
func drillingSource(t *testing.T, d Dialect, first, inherited, header, holes string) string {
	t.Helper()
	body, _, ok := strings.Cut(validBase, "M30")
	if !ok {
		t.Fatal("missing end of fixture")
	}
	_, second, ok := strings.Cut(body, "T1M6\n")
	if !ok {
		t.Fatal("missing tool change")
	}
	second = replaceOnce(t, second, "H1", "H2")
	cancel := map[Dialect]string{Fanuc: "G80 G40", Mitsubishi: "G40 G80"}[d]
	return replaceOnce(t, body, "G98", first) + "T2M6\n" + inherited + " " + second +
		cancel + "\nG90 G00 Z40\nG49\nM09\nM05\n" +
		"G21 G90 G17 G94 G55 G40 G49 G80" + header + "\nT3M6\nS900M3F120M8\nG0X0Y0\nG43H3Z10\n" +
		holes + "\nG80\nG0Z10\nG49M9\nG0Z10\nM5\nM30\n%\n"
}

func holeReturns(p *Program) []string {
	var modes []string
	for i, l := range p.lines {
		st := p.steps[i+1].before
		if st.cycleOn() && l.any("XYZ") {
			modes = append(modes, st.Return)
		}
	}
	return modes
}

func TestV103DrillingReturns(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, tc := range []struct {
			name, first, inherited, header, holes string
			want                                  []string
		}{
			{"implicit98", "G99", "G98", "", "G83Z-4R2Q1\nX5", []string{"G98", "G98"}},
			{"implicit99", "G98", "G99", "", "G81Z-4R2\nY5", []string{"G99", "G99"}},
			{"explicit98", "G99", "G98", " G98", "G83Z-4R2Q1\nX5", []string{"G98", "G98"}},
			{"explicit99", "G98", "G98", "\nG99 M09", "G81Z-4R2\nX5", []string{"G99", "G99"}},
			{"switch", "G99", "G98", "\nM05", "G83Z-4R2Q1\nX5\nG99Y7\nG98X9", []string{"G98", "G98", "G99", "G98"}},
		} {
			src := drillingSource(t, d, tc.first, tc.inherited, tc.header, tc.holes)
			p, other := analyze(t, "one", src, d), analyze(t, "other", src, d)
			for _, mode := range []string{"direct", "stop", "files", "filesStop", "alone", "adjacent", "adjacentStop"} {
				t.Run(fmt.Sprintf("%s/%s/%s", d, tc.name, mode), func(t *testing.T) {
					if len(p.segments) != 3 || !slices.Equal(holeReturns(p), tc.want) || p.Original(1)+p.Original(2)+p.Original(3) != src {
						t.Fatal("source", p.Cards())
					}
					for _, c := range p.Cards() {
						if c.Red() {
							t.Fatal(c.Issues)
						}
					}
					stop := mode == "stop" || strings.HasSuffix(mode, "Stop")
					opt := Options{ProgramNumber: 42, Merge: mode != "alone", OptionalStop: stop, Renumber: stop}
					in := []Selection{{p, []int{1, 3}}}
					n := 2
					switch mode {
					case "files", "filesStop":
						in = []Selection{{p, []int{1}}, {other, []int{3}}}
					case "alone":
						in, n = []Selection{{p, []int{3}}}, 1
					case "adjacent", "adjacentStop":
						in, n = []Selection{selectAll(p)}, 3
					}
					plan := prep(t, t.TempDir(), in, opt)
					q, view := writeAndRead(t, plan, d)
					if got := holeReturns(q); !slices.Equal(got, tc.want) || len(q.segments) != n {
						t.Fatalf("holes %v, want %v\n%s", got, tc.want, plan.Outputs()[0].Content)
					}
					requireSameCut(t, p, 2, q, n-1)
					if !strings.Contains(view, "固定循环返回方式 "+tc.want[0]) || !strings.Contains(q.Original(n), "G55") {
						t.Fatal(view, q.Original(n))
					}
					if tc.name == "switch" && (!strings.Contains(view, "L35 固定循环返回方式 G99") || !strings.Contains(view, "L36 固定循环返回方式 G98")) {
						t.Fatal("missing return changes in review", view)
					}
					if mode == "adjacent" && !strings.Contains(plan.Outputs()[0].Content, strings.TrimSuffix(strings.TrimPrefix(src, "%\nO1234\n"), "M30\n%\n")) {
						t.Fatal("changed continuous body")
					}
					if mode == "alone" && tc.header == " G98" && strings.Count(q.Original(1), "G98") != 1 {
						t.Fatal("duplicated explicit return", q.Original(1))
					}
				})
			}
		}
	}
}

func TestV103ReturnVerification(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := drillingSource(t, d, "G99", "G98", "", "G83Z-4R2Q1\nX5\nG98Y7")
		p := analyze(t, "verify", src, d)
		// Simulate a missing restoration. It must be caught before the
		// final G98 can mask the error, even with a known previous G99.
		p.segments[2].head = nil
		for _, nums := range [][]int{{3}, {1, 3}} {
			dir := t.TempDir()
			plan, err := Prepare(dir, []Selection{{p, nums}}, Options{Merge: true, ProgramNumber: 3})
			if plan != nil || err == nil || !strings.Contains(err.Error(), "返回方式") || !strings.Contains(err.Error(), "G98") {
				t.Fatal("missed return mismatch", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		}
		// A wrong mode affecting just one hole must also fail the check.
		body := "G98\n" + p.Original(3)
		for _, tc := range []struct{ old, wrong, line string }{
			{"G83Z", "G99G83Z", "L32 "}, {"X5", "G99X5", "L33 "}, {"M30", "G99\nM30", "L41 "},
		} {
			err := (part{p, p.segments[2]}).verifyModes(replaceOnce(t, body, tc.old, tc.wrong), &State{})
			if err == nil || !strings.Contains(err.Error(), tc.line) || !strings.Contains(err.Error(), "返回方式") {
				t.Fatal(tc, err)
			}
		}
		unknown := strings.NewReplacer("G99", "", "G98", "").Replace(src)
		requireRisk(t, analyze(t, "missing", unknown, d), 3, "固定循环返回方式未知")
	}
}

func TestV103AuxiliaryPrologue(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		a := strings.NewReplacer("O1234", "O444", "T1M6", "N9T2M6", "H1", "H2", "M30", "M02").Replace(validBase)
		p := analyze(t, "one", a, d)
		for _, aux := range []string{"G98\nM09", "G98\nM05", "G98 M09", "G98\nN11M5\nM9", "G98\nM09\nM05"} {
			b := replaceOnce(t, validBase, "G54 G40 G49 G80 G98", "G55 G40 G49 G80 "+aux)
			r := analyze(t, "two", b, d)
			for _, stop := range []bool{false, true} {
				opt := Options{ProgramNumber: 88, Merge: true, OptionalStop: stop, Renumber: stop}
				plan := prep(t, t.TempDir(), []Selection{selectAll(p), selectAll(r)}, opt)
				q, _ := writeAndRead(t, plan, d)
				if len(q.segments) != 2 || q.Cards()[0].End.Work != "G54" || q.Cards()[0].End.Z != (Axis{40, true}) ||
					q.Cards()[1].End.Work != "G55" || q.Cards()[1].End.Z != (Axis{40, true}) || !strings.Contains(q.Original(2), "G55") {
					t.Fatal(aux, q.Cards())
				}
				requireSameCut(t, p, 0, q, 0)
				requireSameCut(t, r, 0, q, 1)
				// Match executable words in order, ignoring only the requested N labels.
				start := q.Cards()[1].First - 1
				for j, line := range r.lines[2 : len(r.lines)-2] {
					got := q.lines[start+j]
					if blockText(line) != blockText(got) || !stop && got.Raw != line.Raw {
						t.Fatal("reordered second file", line.Raw, got.Raw)
					}
				}
				one, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{{q, []int{2}}}, Options{ProgramNumber: 9}), d)
				requireSameCut(t, r, 0, one, 0)
				if strings.Contains(one.Original(1), "G54") {
					t.Fatal("restored unrelated work offset", one.Original(1))
				}
			}
		}
	}
}
