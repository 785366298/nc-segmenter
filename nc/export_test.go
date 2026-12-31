package nc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func selectAll(p *Program) Selection {
	s := Selection{Program: p}
	for _, c := range p.Cards() {
		s.Numbers = append(s.Numbers, c.Number)
	}
	return s
}
func prep(t *testing.T, dir string, inputs []Selection, opt Options) *Preview {
	t.Helper()
	plan, e := Prepare(dir, inputs, opt)
	if e != nil {
		t.Fatal(e)
	}
	return plan
}
func TestRoundTripAndIndependentHeaders(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		p := analyze(t, "PART", src, d)
		dir := t.TempDir()
		all := []Selection{{p, []int{5, 2, 1, 4, 3}}}
		out := prep(t, dir, all, Options{Merge: true, ProgramNumber: 4200}).Outputs()[0]
		// Compare every physical body line (including modal-only lines, comments
		// and formatting). The only extension is the explicit final safety tail.
		tail := strings.Join(p.tail(p.segments[4]), "\n") + "\n"
		if strings.Replace(out.Content, tail+"M30", "M30", 1) != src {
			t.Fatalf("round trip\n%s", out.Content)
		}
		re := analyze(t, "re", out.Content, d)
		for i, l := range p.lines[:len(p.lines)-2] {
			if l.Raw != re.lines[i].Raw || p.steps[i+1].before != re.steps[i+1].before {
				t.Errorf("line %d changed", i+1)
			}
		}
		plan := prep(t, dir, all, Options{ProgramNumber: 500})
		if plan.Risky() {
			t.Fatal("unexpected warning")
		}
		summary, _ := plan.Review()
		if strings.Count(summary, "段首") != 5 || strings.Count(summary, "安全尾") != 5 {
			t.Fatal(summary)
		}
		for i, out := range plan.Outputs() {
			if out.Name != []string{"PART_01_T01.nc", "PART_02_T02.nc", "PART_03_T01.nc", "PART_04_T03.nc", "PART_05_T02.nc"}[i] {
				t.Fatal(out.Name)
			}
			if !strings.Contains(out.Content, "G90 G00 Z40") || !strings.HasSuffix(out.Content, "G49\nM09\nM05\nM30\n%\n") {
				t.Fatal(out.Content)
			}
			one := analyze(t, "one", out.Content, d)
			if len(one.Cards()) != 1 || one.Cards()[0].Red() {
				t.Fatalf("%s: %v", out.Content, one.Cards())
			}
			cut := p.segments[i]
			if i > 0 && one.steps[one.segments[0].firstChange.start].before.Work != cut.Start.Work {
				t.Fatal("wrong inherited work")
			}
			tool, spindle := 0, 0
			for _, l := range one.lines {
				if l.has('M', 6) {
					tool++
				}
				if l.has('M', 3) || l.has('M', 4) {
					spindle++
				}
			}
			if tool != 1 || spindle != 1 {
				t.Fatal("duplicate spindle or tool", out.Content)
			}
			// Assert the effective header at the first cutting motion against
			// all active fields at that line in the original program.
			a := firstCut(t, p, cut)
			b := firstCut(t, one, one.segments[0])
			if !a.radiusOn() {
				a.D = ""
				b.D = ""
			} // an inactive register cannot be inferred
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("%d\nwant %+v\ngot  %+v\n%s", i, a, b, out.Content)
			}
		}
	}
}
func firstCut(t *testing.T, p *Program, s segment) State {
	for i := s.First - 1; i < s.Last; i++ {
		a := p.steps[i+1].before
		if a.cycleOn() || p.lines[i].any("XYZ") && a.Motion == "G1" {
			return a
		}
	}
	t.Fatal("missing first cut")
	return State{}
}

func TestGBKCRLFNoNewlineAndBOM(t *testing.T) {
	for _, raw := range []string{sample(t, "choose_gbk"), bom + strings.Replace(sample(t, "choose_gbk"), "\xb2\xe2\xca\xd4", "测试", 1)} {
		p := analyze(t, "raw", raw, Fanuc)
		if p.Original(1) != raw || len(p.Cards()) != 1 || p.Cards()[0].Red() {
			t.Fatal(p.Cards())
		}
		plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 5123})
		out := plan.Outputs()[0].Content
		if strings.HasSuffix(out, "\n") || strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") || !strings.HasPrefix(out, strings.TrimSuffix(raw, "M30\r\n%")) || strings.Count(out, bom) != strings.Count(raw, bom) {
			t.Fatalf("%q", out)
		}
	}
}
func TestFileMergeAndRenumber(t *testing.T) {
	a := analyze(t, "a", "%\nO34(A)\nN2T4M6\nN5G1X-7.00S098F10.0 (M30)\nM5M30 (end)\n%", Fanuc)
	b := analyze(t, "b", "%\nO55\nN1T7M6\nG0X8\nM02\n%\n", Fanuc)
	inputs := []Selection{selectAll(b), selectAll(a)}
	opts := Options{Merge: true, ProgramNumber: 233, OptionalStop: true, Renumber: true}
	plan := prep(t, t.TempDir(), inputs, opts)
	out := plan.Outputs()[0].Content
	for _, part := range []string{"%\nO0233\nN10T7M6\nN20 G0X8", "M01\n(A)\nN30T4M6\nN40G1X-7.00S098F10.0 (M30)\nN50 M5 (end)", "M30\n%"} {
		if !strings.Contains(out, part) {
			t.Fatal(out)
		}
	}
	if strings.Count(out, "%") != 2 || strings.Count(out, "M01") != 1 || strings.Contains(out, "M02") {
		t.Fatal(out)
	}
	opts.Renumber = false
	opts.OptionalStop = false
	out = prep(t, t.TempDir(), inputs, opts).Outputs()[0].Content
	if strings.Contains(out, "M01") || !strings.Contains(out, "N5G1X-7.00S098F10.0 (M30)") {
		t.Fatal(out)
	}
}
func TestApprovalCollisionAndAudit(t *testing.T) {
	dir := t.TempDir()
	data := sample(t, "choose_gbk")
	original := filepath.Join(dir, "orig.nc")
	existing := filepath.Join(dir, "orig_01_T08.nc")
	for _, path := range []string{original, existing} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := analyze(t, "orig", strings.Replace(data, "G90", "", 1), Fanuc)
	plan := prep(t, dir, []Selection{selectAll(p)}, Options{ProgramNumber: 1})
	if !plan.Risky() || plan.Outputs()[0].Name != "orig_01_T08_2.nc" {
		t.Fatal(plan)
	}
	if _, e := (Ticket{}).Write(true, true); e == nil {
		t.Fatal("bypassed preview")
	}
	review, ticket := plan.Review()
	if !strings.Contains(review, "！") {
		t.Fatal(review)
	}
	if _, e := ticket.Write(false, true); e == nil {
		t.Fatal("no confirmation")
	}
	if _, e := ticket.Write(true, false); e == nil {
		t.Fatal("unaccepted risk")
	}
	if all, _ := os.ReadDir(dir); len(all) != 2 {
		t.Fatal("writes before confirmation")
	}
	paths, err := ticket.Write(true, true)
	if err != nil || len(paths) != 2 {
		t.Fatal(paths, err)
	}
	if _, e := ticket.Write(true, true); e == nil {
		t.Fatal("ticket reused")
	}
	log, _ := os.ReadFile(paths[0])
	var audit map[string]any
	if json.Unmarshal(log, &audit) != nil || audit["risk_accepted"] != true || audit["preview_confirmed"] != true {
		t.Fatal(string(log))
	}
	for _, path := range []string{original, existing} {
		if got, e := os.ReadFile(path); e != nil || string(got) != data {
			t.Fatal("overwritten")
		}
	}
	plan = prep(t, dir, []Selection{selectAll(p)}, Options{ProgramNumber: 1})
	target := filepath.Join(dir, plan.Outputs()[0].Name)
	if err = os.WriteFile(target, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	_, ticket = plan.Review()
	if _, e := ticket.Write(true, true); e == nil {
		t.Fatal("collision after preview")
	}
	if raw, _ := os.ReadFile(target); string(raw) != "untouched" {
		t.Fatal("overwritten")
	}
}
func TestGuardedExports(t *testing.T) {
	p := analyze(t, "P", sample(t, "fanuc_five"), Fanuc)
	q := analyze(t, "Q", sample(t, "mitsubishi_five"), Mitsubishi)
	r := analyze(t, "R", "T1 M6\n#3=1", Fanuc)
	u := analyze(t, "U", "T1M6\nM30\nT3M6", Fanuc)
	z, _ := DefaultConfig().Analyze("Z", []byte("T1M6"), Fanuc, "")
	for _, sel := range [][]Selection{nil, {{p, nil}}, {{p, []int{1, 1}}}, {{p, []int{-1}}}, {selectAll(p), selectAll(q)}, {selectAll(r)}, {selectAll(u)}, {selectAll(z)}} {
		if _, e := Prepare(t.TempDir(), sel, Options{Merge: true, Renumber: true, ProgramNumber: 1}); e == nil {
			t.Error(sel)
		}
	}
}
