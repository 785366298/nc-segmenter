package nc

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Adjacent segments keep the original link. In this case the warning
// quotes the earlier of two retracts, not the final move before a new tail.
func TestV112RepeatedRetractOffsets(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		t.Run(string(d), func(t *testing.T) {
			const line = "\x81S1200) ; note) \x81G00 Z25"
			src := strings.Replace(sample(t, string(d)+"_five"), "G00 Z25\nG49 M09", "(a (b\n"+line+"\nG49 M09", 1)
			p := analyze(t, "repeat", src, d)
			want := p.lines[13]
			if want.Raw != line || len(want.Words) != 2 || want.commentDepth != 2 ||
				want.protectAddresses() != "\x81S1200) ; note) [0x81]G00 Z25" {
				t.Fatalf("unexpected source line %+v", want)
			}
			plan := prep(t, t.TempDir(), []Selection{{p, []int{1, 2}}}, Options{Merge: true, OptionalStop: true, ProgramNumber: 4200})
			seen := 0
			text, err := plan.renderReview(func(l Line, enc string) (string, error) {
				if l.Raw == line {
					seen++
					if enc != "GBK" || l.commentDepth != want.commentDepth || l.Bad != want.Bad ||
						!slices.Equal(l.Words, want.Words) || l.protectAddresses() != want.protectAddresses() {
						t.Fatalf("different address offsets for L14: %+v vs %+v", l, want)
					}
				}
				return l.Raw, nil
			})
			if err != nil || seen != 1 || !strings.Contains(text, "核对原文 L14\n"+line+"\n") || !strings.Contains(text, "连续原段") {
				t.Fatal(err, seen, text)
			}
		})
	}
}

// Non-UI callers can reuse both analyses in two plans with opposite
// input order. A later plan must not change an earlier plan's file labels.
func TestV112PlanFileNumbers(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := strings.Replace(sample(t, string(d)+"_five"), "S1200 M03", "(\xb2\xe2\xca\xd4) S1200 M03", 1)
		good := analyze(t, "folder-A/same", base, d)
		bad := analyze(t, "folder-B/same", strings.Replace(base, "G41 D02 X8", "(中) G41 D02 X8", 1), d)
		for _, merge := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/merge=%t", d, merge), func(t *testing.T) {
				dir := t.TempDir()
				opts := Options{Merge: merge, ProgramNumber: 4200}
				plans := []*Preview{
					prep(t, dir, []Selection{selectAll(bad), selectAll(good)}, opts),
					prep(t, dir, []Selection{selectAll(good), selectAll(bad)}, opts),
				}
				for i, plan := range plans {
					text, raw := plan.Review()
					ticket, err := plan.ReviewForDisplay(checkRawLine, func(string) error {
						t.Fatal("invalid source reached display")
						return nil
					})
					label := fmt.Sprintf("文件 %02d  same.nc", i+1)
					if err == nil || !strings.Contains(err.Error(), label+"  段02  L24  GBK（CP936）") ||
						!strings.Contains(text, label+"  ·  "+string(d)+"  ·  段02") ||
						strings.Contains(err.Error(), "folder-") || raw != (Ticket{}) || ticket != (Ticket{}) {
						t.Fatal("bad source or ticket", label, err, text)
					}
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatal(files, err)
				}
			})
		}
	}
}
