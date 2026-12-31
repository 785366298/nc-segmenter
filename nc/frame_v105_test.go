package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestV105MixedPercent(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		check := func(src string, n int) {
			t.Helper()
			p := analyze(t, "mixed", src, d)
			l := p.lines[n-1]
			msg := fmt.Sprintf("L%d 程序边界", n)
			if !l.Bad || !l.Percent || len(l.Words) == 0 || !p.Cards()[0].Red() ||
				!strings.Contains(strings.Join(p.Cards()[0].Issues, "\n"), msg) || p.Original(1) != src {
				t.Fatalf("%s %q: %+v", d, src, p.Cards())
			}
			dir := t.TempDir()
			for _, merge := range []bool{false, true} {
				for _, renumber := range []bool{false, true} {
					opt := Options{ProgramNumber: 88, Merge: merge, Renumber: renumber}
					plan, err := Prepare(dir, []Selection{selectAll(p)}, opt)
					if plan != nil || err == nil || !strings.Contains(err.Error(), msg) ||
						!strings.Contains(err.Error(), "混写") || !strings.Contains(err.Error(), "重编") {
						t.Fatal(d, opt, src, err)
					}
				}
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		}
		for _, end := range []string{"M30", "M02"} {
			for _, mixed := range []string{"%G0X12 (n\n)", "G0X12% (n\n)", "N7g0z12% (a\n(b)\n)", "%G0X12 (n)"} {
				check(replaceOnce(t, validBase, "M30\n%", end+"\n"+mixed), 14)
			}
		}
		check(replaceOnce(t, validBase, "%\n", "%M30 (n\n)\n"), 1)
		check(replaceOnce(t, validBase, "%\nO1234", "%O1234 (n\n)"), 1)
		check(replaceOnce(t, validBase, "%\n", "(outer\n)%M02 (n\n)\n"), 2)
	}
}

func TestV105CommentOnlyPercent(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, note := range []string{"(n\n)", "(% O8888\n(T99M6 M30)\nG0X12 %)"} {
			src := replaceOnce(t, validBase, "%\n", "% "+note+"\n")
			src = replaceOnce(t, src, "M30\n%", "M30\n% "+note)
			p := analyze(t, "notes", src, d)
			if p.Original(1) != src {
				t.Fatal("lost source comments")
			}
			for _, renumber := range []bool{false, true} {
				q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 88, Renumber: renumber}), d)
				if len(q.Cards()) != 1 || strings.Count(q.Original(1), note) != 2 {
					t.Fatal(q.Original(1))
				}
				requireSameCut(t, p, 0, q, 0)
			}
		}
	}
}
