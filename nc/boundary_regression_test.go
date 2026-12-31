package nc

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The audit's synthetic single-tool program, and its positive control with a
// fresh absolute Z after cancellation. No controller data is used.
const auditBase = "%\nO1234\nG21 G90 G17 G94 G54 G40 G49 G80 G98\n" +
	"T1M6\nS900M3F120M8\nG0X0Y0\nG43H1Z10\nG1Z-1\nG0Z10\nG49M9\nM5\nM30\n%\n"

var validBase = strings.Replace(auditBase, "G49M9", "G49M9\nG0Z10", 1)

func replaceOnce(t *testing.T, src, old, new string) string {
	t.Helper()
	if !strings.Contains(src, old) {
		t.Fatalf("fixture lacks %q", old)
	}
	return strings.Replace(src, old, new, 1)
}

func requireRisk(t *testing.T, p *Program, n int, message string) *Preview {
	t.Helper()
	c := p.Cards()[n-1]
	if !c.Red() || !strings.Contains(strings.Join(c.Issues, "\n"), message) {
		t.Fatalf("want %q on red card %+v", message, c)
	}
	dir := t.TempDir()
	plan := prep(t, dir, []Selection{{p, []int{n}}}, Options{ProgramNumber: 1234})
	review, ticket := plan.Review()
	if !plan.Risky() || !strings.Contains(review, message) {
		t.Fatalf("missing risk on preview %s", review)
	}
	if paths, err := ticket.Write(true, false); err == nil || len(paths) != 0 {
		t.Fatalf("ordinary approval bypassed risk check %v %v", paths, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected writes", files, err)
	}
	return plan
}

func requireBlocked(t *testing.T, src, message string) {
	t.Helper()
	p := analyze(t, "blocked", src, Fanuc)
	c := p.Cards()[0]
	if !c.Red() || !strings.Contains(strings.Join(c.Issues, "\n"), message) || p.Original(1) != src {
		t.Fatal(c)
	}
	for _, merge := range []bool{false, true} {
		dir := t.TempDir()
		_, err := Prepare(dir, []Selection{selectAll(p)}, Options{ProgramNumber: 1, Merge: merge})
		if err == nil || !strings.Contains(err.Error(), message) {
			t.Fatalf("expected rejection with %s, got %v", message, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
}

func TestF1NoRoundedFramingWords(t *testing.T) {
	for _, word := range []string{"M30.0000000000000001", "m02.0000000000000001", "M29.99999999999999999", "M30.00001", "M30.000", "M30.", "M+30", "M2." + strings.Repeat("0", 500) + "1"} {
		l := Parse([]byte(word))[0]
		if !l.Bad || l.any("M") || l.Raw != word {
			t.Fatalf("rounded end %+v", l)
		}
		for _, base := range []string{auditBase, validBase} {
			src := replaceOnce(t, base, "M30", word+" (keep)")
			p := analyze(t, "fraction", src, Fanuc)
			if p.Original(1) != src {
				t.Fatal("lost original bytes")
			}
			plan := requireRisk(t, p, 1, "M 字不是有效整数")
			if !strings.HasPrefix(plan.Outputs()[0].Content, strings.TrimSuffix(src, "%\n")) {
				t.Fatal("invalid end removed", plan.Outputs())
			}
			_, ticket := plan.Review()
			paths, err := ticket.Write(true, true)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(paths[1])
			if err != nil || string(b) != plan.Outputs()[0].Content {
				t.Fatal("approved bytes changed", err)
			}
		}
	}
	for _, word := range []string{"O100.0000000000000001", "T1.0000000000000001", "N20.0000000000000001", "M6.0000000000000001", "H3.0000000000000001", "D2.0000000000000001", "G49.0000000000000001"} {
		if l := Parse([]byte(word))[0]; !l.Bad || len(l.Words) != 0 {
			t.Fatal(l)
		}
	}
	for _, word := range []string{"M02", "m030", "M30"} {
		if l := Parse([]byte(word))[0]; l.Bad || !framing(l.Words[0]) {
			t.Fatal(l)
		}
	}
}

func TestH3TailStages(t *testing.T) {
	for _, cancel := range []string{"G80 G40", "G40 G80"} {
		old := fmt.Sprintf(`"%s", "G90 G00 Z{safeZ}", "G49", "M09", "M05"`, cancel)
		for _, bad := range []string{
			`"M09", "M05", "G90 G00 Z{safeZ}", "G49", "G80 G40"`,
			`"G80 M09", "G90 G00 Z{safeZ}", "G49", "M05 G40"`,
			`"M05 G40", "G90 G00 Z{safeZ}", "G49", "G80 M09"`,
		} {
			_, err := LoadConfig([]byte(replaceOnce(t, string(defaults), old, bad)))
			if err == nil || !strings.Contains(err.Error(), "G80") || !strings.Contains(err.Error(), "G40") || !strings.Contains(err.Error(), "回退") {
				t.Fatal("unsafe or unexplained configuration", err)
			}
		}
	}
	good := replaceOnce(t, string(defaults), `"G80 G40", "G90 G00`, `"G40", "G80", "G90 G00`)
	if _, err := LoadConfig([]byte(good)); err != nil {
		t.Fatal(err)
	}
}

func TestH4ClosedCommentDoesNotLock(t *testing.T) {
	const comment = "(hi\n(T9M6) % G61.1\n)"
	for _, mid := range []string{comment + "\n", comment, "(hi\n\n(;T8M6\n)M30) ", "(a\n(inside)\n)\n;T9M6\n"} {
		src := "T1M6\n" + mid + "T2M6"
		p := analyze(t, "comments", src, Fanuc)
		if len(p.Cards()) != 2 || p.Cards()[1].Tool != 2 || p.Cards()[0].Locked || p.Original(1)+p.Original(2) != src {
			t.Fatal(src, p.Cards())
		}
		for _, c := range p.Cards() {
			ls := Parse([]byte(p.Original(c.Number)))
			if ls[len(ls)-1].openComment {
				t.Fatal("split inside comment", src)
			}
		}
	}
	src := replaceOnce(t, sample(t, "fanuc_five"), "M05\nN20", "M05\n"+comment+"\nN20")
	p := analyze(t, "closed", src, Unknown)
	if p.Dialect() != Fanuc || len(p.Cards()) != 5 {
		t.Fatal(p.Cards())
	}
	for _, c := range p.Cards() {
		if c.Red() || c.Locked {
			t.Fatal(c)
		}
	}
	requireBlocked(t, "T1M6\n(hi\n(T9M6)\nT2M6", "L2 注释未闭合")
}

func TestH5IncompleteFrame(t *testing.T) {
	for _, src := range []string{
		strings.TrimSuffix(auditBase, "M30\n%\n"), strings.Split(auditBase, "M9")[0],
		validBase[1:], strings.TrimPrefix(validBase, "%\n"), strings.TrimSuffix(validBase, "%\n"),
		replaceOnce(t, validBase, "M30\n%", "M3"), replaceOnce(t, validBase, "M30\n", ""),
		strings.TrimSuffix(sample(t, "fanuc_five"), "%\n"),
	} {
		p := analyze(t, "truncated", src, Fanuc)
		for _, c := range p.Cards() {
			requireRisk(t, p, c.Number, "边界")
		}
	}
	bare := strings.TrimSuffix(strings.TrimPrefix(validBase, "%\nO1234\n"), "M30\n%\n")
	for _, src := range []string{validBase, bare, "\n(comment)\n" + validBase + "\n", strings.TrimSuffix(validBase, "\n")} {
		p := analyze(t, "ok", src, Fanuc)
		plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1234})
		_, ticket := plan.Review()
		if _, err := ticket.Write(true, false); err != nil || plan.Risky() {
			t.Fatal(err, p.Cards())
		}
	}
}

func TestM1ConditionalFeatures(t *testing.T) {
	cfg := DefaultConfig()
	for _, src := range []string{"G05.1\n/G61.1", "/G05.1\nG61.1", "G61.1\n /1 N20M29", "G05.1\n/2 G84.2", "G05.1\nN1 /G61.1"} {
		if cfg.Detect([]byte(src)) != Unknown {
			t.Fatal("guessed", src)
		}
		if _, err := cfg.Analyze("conflict", []byte(src), Unknown, "40"); err == nil {
			t.Fatal("automatic choice", src)
		}
		for _, d := range []Dialect{Fanuc, Mitsubishi} {
			p := analyze(t, "manual", src, d)
			if p.Dialect() != d || !p.Cards()[0].Red() {
				t.Fatal(p.Cards())
			}
		}
	}
	if cfg.Detect([]byte("G05.1\n(/G61.1)")) != Fanuc {
		t.Fatal("comment treated as conditional feature")
	}
}

func TestM2InternalPercentCannotBeDeleted(t *testing.T) {
	for _, src := range []string{auditBase, validBase} {
		requireBlocked(t, replaceOnce(t, src, "G1Z-1", "%\nG1Z-1"), "L8 程序内部出现 %")
	}
	requireBlocked(t, "T1M6\n  % (boundary)\nT2M6\nM30", "L2 程序内部出现 %")
	requireBlocked(t, "T1M6\nG0X3%\nM30", "L2 程序边界")
}

func TestM3ToolConflictIsPending(t *testing.T) {
	for _, change := range []string{"T1T2M6", "M06 T3 T04", "T1M6T2", "T1T2\nM6", "M6\nT1T2"} {
		src := replaceOnce(t, validBase, "T1M6", change)
		p := analyze(t, "sample", src, Fanuc)
		c := p.Cards()[0]
		if c.Tool != 0 || c.Occurrence != 0 || c.ToolLabel() != "刀号待定" || c.End.Tool != 0 {
			t.Fatal(c)
		}
		plan := requireRisk(t, p, 1, "多个 T 字")
		out := plan.Outputs()[0]
		view, _ := plan.Review()
		if out.Name != "sample_01_刀号待定.nc" || !strings.Contains(view, "段01  刀号待定") || !strings.Contains(out.Content, change) {
			t.Fatal(view, out)
		}
	}
}

func TestL1RejectedInputHasLineNumber(t *testing.T) {
	for line, src := range []string{"\xff\xfe\x01\x02\x08\x80\r\n", "(header)\n\x00\xff", "\n;comment\nM30.0000000000000001"} {
		if _, err := DefaultConfig().Analyze("bad", []byte(src), Fanuc, "40"); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("L%d ", line+1)) {
			t.Fatal(err)
		}
	}
	requireBlocked(t, replaceOnce(t, auditBase, "G1Z-1", "O8888\nG1Z-1"), "L8 ")
	requireBlocked(t, replaceOnce(t, auditBase, "M30", "M30\nM30"), "L13 ")
	requireBlocked(t, replaceOnce(t, auditBase, "M30", "M30\nG0X0"), "L13 ")
	requireBlocked(t, "T1M6\nM02\n;just text\nM30", "L4 ")
	p := analyze(t, "bad", "T1M6\n@!", Fanuc)
	if _, err := Prepare(t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1, Renumber: true}); err == nil || !strings.Contains(err.Error(), "L2 ") {
		t.Fatal(err)
	}
}

func TestH4ResumeAndRenumberOutsideComments(t *testing.T) {
	raw := sample(t, "fanuc_five")
	raw = replaceOnce(t, raw, "G55 S900 M3\nM08 F100", "G55 M3\nM08")
	for _, close := range []string{")\nG55 M3", ")G55 M3"} {
		src := replaceOnce(t, raw, "M6\nG55 M3", "M6 (note\n(T9 M6)\n"+close)
		p := analyze(t, "comments", src, Fanuc)
		if len(p.Cards()) != 5 {
			t.Fatal(p.Cards())
		}
		plan, err := Prepare(t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 7})
		if close == ")G55 M3" {
			if err == nil || !strings.Contains(err.Error(), "L20 ") || !p.Cards()[1].Red() {
				t.Fatal("unsafe insertion after a start", err, p.Cards())
			}
			continue
		}
		if err != nil || plan.Risky() || !strings.Contains(plan.Outputs()[0].Content, ")\nS1200\nF150.00\nG55 M3") {
			t.Fatal("missing resume after closing parenthesis", err)
		}
	}
	src := replaceOnce(t, validBase, "T1M6", "(note\nT9M6\n)T1M6")
	p := analyze(t, "comment", src, Fanuc)
	out := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 7, Renumber: true}).Outputs()[0].Content
	if !strings.Contains(out, "(note\nT9M6\n)N20 T1M6") {
		t.Fatal(out)
	}
}
