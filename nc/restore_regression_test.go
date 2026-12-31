package nc

import (
	"os"
	"strings"
	"testing"
)

// Keep the original reproduction as well as a control where H6 has been
// resolved, so a warning about Z cannot hide a faulty restoration.
func fiveFixture(t *testing.T, d Dialect, original bool) string {
	t.Helper()
	src := sample(t, string(d)+"_five")
	if original {
		src = strings.ReplaceAll(src, "G49 M09\nG00 Z25\nM05", "G49 M09\nM05")
	}
	return src
}

func leaveRunning(t *testing.T, src, next string, original bool) string {
	t.Helper()
	z := "\nG00 Z25"
	if original {
		z = ""
	}
	return replaceOnce(t, src, "G49 M09"+z+"\nM05\n"+next, "G49"+z+"\n"+next)
}

func requireSameCut(t *testing.T, p *Program, index int, q *Program, other int) {
	t.Helper()
	a := firstCut(t, p, p.segments[index])
	b := firstCut(t, q, q.segments[other])
	if !a.radiusOn() && !b.radiusOn() {
		a.D, b.D = "", ""
	}
	if a != b {
		t.Fatalf("cut changed from %+v to %+v\n%s", a, b, q.Original(other+1))
	}
}

func TestH1SpeedAtGeneratedStart(t *testing.T) {
	for _, original := range []bool{true, false} {
		raw := fiveFixture(t, Fanuc, original)
		for _, tc := range []struct {
			next, before, after, speed string
			selection                  []int
		}{
			{"N20", "G55 S900 M3", "G55 S900", "S1200 M3", []int{2}},
			{"N30", "G54 S1350 M03", "G54 S1350", "S900 M3", []int{1, 3}},
		} {
			src := leaveRunning(t, raw, tc.next, original)
			src = replaceOnce(t, src, tc.before, tc.after)
			p := analyze(t, "start", src, Fanuc)
			plan := prep(t, t.TempDir(), []Selection{{p, tc.selection}}, Options{ProgramNumber: 7, Merge: len(tc.selection) > 1})
			out := plan.Outputs()[0].Content
			if pos := strings.Index(out, tc.speed+"\n"); pos < 0 || pos >= strings.Index(out, tc.after) {
				t.Fatal(out)
			}
			re := analyze(t, "re", out, Fanuc)
			last := len(tc.selection) - 1
			requireSameCut(t, p, tc.selection[last]-1, re, last)
			if strings.Contains(strings.Join(re.Cards()[last].Issues, "\n"), "启动主轴") || !original && (plan.Risky() || re.Cards()[last].Red()) {
				t.Fatal(re.Cards(), out)
			}
		}
	}
	raw := leaveRunning(t, sample(t, "fanuc_five"), "N20", false)
	raw = replaceOnce(t, raw, "G55 S900 M3", "G55 S900")
	p := analyze(t, "reverse", replaceOnce(t, raw, "S1200 M03", "S01200.00 M04"), Fanuc)
	out := prep(t, t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 7}).Outputs()[0].Content
	if !strings.Contains(out, "S01200.00 M4\n") {
		t.Fatal(out)
	}
	for _, bad := range []string{"M03", "S0 M03", "S1200 M03\nS0"} {
		p = analyze(t, "unknown", replaceOnce(t, raw, "S1200 M03", bad), Fanuc)
		plan := requireRisk(t, p, 2, "恢复主轴首次启动时转速不确定")
		for _, l := range Parse([]byte(plan.Outputs()[0].Content)) {
			if l.has('M', 3) || l.has('M', 4) {
				t.Fatal("inserted an uncertain start", l)
			}
		}
	}
}

func TestH2OriginalSetupAfterRapids(t *testing.T) {
	for _, original := range []bool{true, false} {
		raw := leaveRunning(t, fiveFixture(t, Fanuc, original), "N20", original)
		for _, late := range []string{
			"G55\nG00 X5 Y5\nS900 M3 M08 F100",
			"G55\nG00 X5\nY5\nS00900.0\nM04\nM07\nF0100.0",
			"G55\nX5 Y5\nS900 M3 M08 F100",
		} {
			src := replaceOnce(t, raw, "G55 S900 M3\nM08 F100\nG00 X5 Y5", late)
			p := analyze(t, "late", src, Fanuc)
			plan := prep(t, t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 51})
			out := plan.Outputs()[0].Content
			if !strings.Contains(out, late) || strings.Contains(out, "S1200") || strings.Contains(out, "F150.00") {
				t.Fatal(out)
			}
			starts, coolant := 0, 0
			for _, l := range Parse([]byte(out)) {
				if l.has('M', 3) || l.has('M', 4) {
					starts++
				}
				if l.has('M', 7) || l.has('M', 8) {
					coolant++
				}
			}
			re := analyze(t, "re", out, Fanuc)
			if starts != 1 || coolant != 1 || !original && (plan.Risky() || re.Cards()[0].Red()) {
				t.Fatal(out, re.Cards())
			}
			requireSameCut(t, p, 1, re, 0)
		}
	}
	src := leaveRunning(t, sample(t, "fanuc_five"), "N20", false)
	src = replaceOnce(t, src, "G55 S900 M3\nM08 F100\nG00 X5 Y5", "G55\nG00 X5 Y5\n/S900 M3 M08 F100")
	requireRisk(t, analyze(t, "conditional", src, Fanuc), 2, "条件跳段")
}

func TestH6RetractRequiresCurrentZ(t *testing.T) {
	for _, change := range []string{"", "G43H2\n", "G44H1\n", "H02\n", "G0Z10\n"} {
		raw := replaceOnce(t, auditBase, "G0Z10\nG49", change+"G49")
		p := analyze(t, "lost", raw, Fanuc)
		if p.Cards()[0].End.Z.Known {
			t.Fatal("stale reference", p.Cards())
		}
		requireRisk(t, p, 1, "缺少可核对的 Z")
		restored := replaceOnce(t, raw, "G49M9", "G49M9\nG90G0Z10")
		q := analyze(t, "again", restored, Fanuc)
		plan := prep(t, t.TempDir(), []Selection{selectAll(q)}, Options{ProgramNumber: 1})
		_, ticket := plan.Review()
		if _, err := ticket.Write(true, false); err != nil || q.Cards()[0].End.Z != (Axis{10, true}) {
			t.Fatal(q.Cards(), err)
		}
	}
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		p := analyze(t, "old", fiveFixture(t, d, true), d)
		for _, c := range p.Cards() {
			requireRisk(t, p, c.Number, "缺少可核对的 Z")
		}
	}
	gbk := replaceOnce(t, sample(t, "choose_gbk"), "G00Z20\r\nG49M09\r\nG0Z20\r\nG80 M05", "G0Z20\r\nG49M09\r\nM05")
	requireRisk(t, analyze(t, "oldGBK", gbk, Fanuc), 1, "缺少可核对的 Z")
	requireRisk(t, analyze(t, "increment", replaceOnce(t, gbk, "M30", "G91Z1\r\nM30"), Fanuc), 1, "轴位置未知")
}

func TestH7CompensationAndCutInOneBlock(t *testing.T) {
	for _, setup := range []string{
		"G0Z10\nG1G43H1Z-1", "G0Z10\nG43H1\nG1Z-1",
		"G43H1Z10\nG1G43H2Z-1", "G43H1Z10\nG43H2\nG1Z-1",
		"G43H1Z10\nG1H2Z-1", "G43H1Z10\nG44G1H1Z-1",
	} {
		src := replaceOnce(t, validBase, "G43H1Z10\nG1Z-1", setup)
		p := analyze(t, "cut", src, Fanuc)
		requireRisk(t, p, 1, "切削起点不完整")
		if c := p.Cards()[0]; c.TimeKnown || c.TimeText() != "未知" || !c.End.Z.Known {
			t.Fatal(c)
		}
	}
	good := replaceOnce(t, validBase, "G1Z-1", "G1G43H1Z-1")
	if c := analyze(t, "repeat", good, Fanuc).Cards()[0]; c.Red() || !c.TimeKnown || c.Minutes != 11.0/120 {
		t.Fatal(c)
	}
}

func TestM4GapRestoresWorkAfterChange(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, stop := range []bool{false, true} {
			p := analyze(t, "skip", sample(t, string(d)+"_five"), d)
			plan := prep(t, t.TempDir(), []Selection{{p, []int{3, 1}}}, Options{Merge: true, OptionalStop: stop, ProgramNumber: 1})
			out := plan.Outputs()[0].Content
			re := analyze(t, "merged", out, d)
			if plan.Risky() || len(re.Cards()) != 2 || re.Cards()[0].Red() || re.Cards()[1].Red() ||
				!re.Cards()[0].End.Z.Known || re.Cards()[0].End.Work != "G54" || !strings.HasPrefix(re.Original(2), "N30M06T1") ||
				!strings.Contains(re.Original(2), "G55") || strings.Contains(re.Original(1), "G55") {
				t.Fatal(re.Cards(), out)
			}
			requireSameCut(t, p, 0, re, 0)
			requireSameCut(t, p, 2, re, 1)
		}
	}
	// Source G codes on the change must never be superseded by a late head.
	raw := replaceOnce(t, sample(t, "fanuc_five"), "N30M06T1", "N30M06T1 G54")
	raw = replaceOnce(t, raw, "G54 S1350", "S1350")
	p := analyze(t, "inline", raw, Fanuc)
	out := prep(t, t.TempDir(), []Selection{{p, []int{1, 3}}}, Options{Merge: true, ProgramNumber: 10}).Outputs()[0].Content
	re := analyze(t, "merged", out, Fanuc)
	if len(re.Cards()) != 2 || re.Cards()[0].Red() || re.Cards()[1].Red() {
		t.Fatal(re.Cards(), out)
	}
	requireSameCut(t, p, 2, re, 1)
}

func TestM5FileRoundTripTails(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		dir := t.TempDir()
		p := analyze(t, "split", sample(t, string(d)+"_five"), d)
		independent := prep(t, dir, []Selection{selectAll(p)}, Options{ProgramNumber: 500})
		_, ticket := independent.Review()
		files, err := ticket.Write(true, false)
		if err != nil || len(files) != 6 {
			t.Fatal(err, files)
		}
		var inputs []Selection
		for _, path := range files[1:] {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			one := analyze(t, path, string(data), d)
			inputs = append(inputs, selectAll(one))
		}
		for _, stop := range []bool{false, true} {
			plan := prep(t, dir, inputs, Options{Merge: true, ProgramNumber: 4200, OptionalStop: stop, Renumber: stop})
			view, ticket := plan.Review()
			paths, err := ticket.Write(true, false)
			if err != nil || len(paths) != 2 || strings.Count(view, "沿用原文") != 5 {
				t.Fatal(view, err)
			}
			b, err := os.ReadFile(paths[1])
			if err != nil || strings.Count(string(b), "G90 G00 Z40") != 5 {
				t.Fatal(err, string(b))
			}
			re := analyze(t, "again", string(b), d)
			if len(re.Cards()) != 5 {
				t.Fatal(re.Cards())
			}
			for i, c := range re.Cards() {
				if c.Red() {
					t.Fatal(c, string(b))
				}
				requireSameCut(t, p, i, re, i)
			}
			separate := prep(t, dir, []Selection{selectAll(re)}, Options{ProgramNumber: 5})
			for _, item := range separate.Outputs() {
				one := analyze(t, "again", item.Content, d)
				if strings.Count(item.Content, "G90 G00 Z40") != 1 || one.Cards()[0].Red() {
					t.Fatal(item.Content, one.Cards())
				}
			}
			// Re-exporting the merged file must not add a sixth tail.
			resaved := prep(t, dir, []Selection{selectAll(re)}, Options{Merge: true, ProgramNumber: 4200})
			if strings.Count(resaved.Outputs()[0].Content, "G90 G00 Z40") != 5 {
				t.Fatal(resaved.Outputs())
			}
		}
	}
}

func TestM5RetainSourceActionsAndWarn(t *testing.T) {
	const tail = "G80 G40\nG90 G00 Z40\nG49\nM09\nM05\n"
	for _, before := range []string{tail + tail, strings.Replace(tail, "Z40", "Z35", 1), strings.Replace(tail, "G80 G40", "G40 G80", 1)} {
		src := replaceOnce(t, validBase, "M30", before+"M30")
		p := analyze(t, "actions", src, Fanuc)
		plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{Merge: true, ProgramNumber: 1234})
		view, _ := plan.Review()
		out := plan.Outputs()[0].Content
		if !strings.Contains(view, "可能重复") || !strings.Contains(out, before) || strings.Count(out, "G90 G00 Z") != 2 || !strings.HasSuffix(out, tail+"M30\n%\n") {
			t.Fatal(out, view)
		}
	}
	// Numbered and annotated source rows remain intact when reused.
	numbered := strings.ReplaceAll(tail, "G90 G00 Z40", "N8 G90 G00 Z40 (keep)")
	src := replaceOnce(t, validBase, "M30", numbered+"M30")
	p := analyze(t, "existing", src, Fanuc)
	plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1234})
	view, _ := plan.Review()
	if plan.Outputs()[0].Content != src || !strings.Contains(view, "N8 G90 G00 Z40 (keep)") {
		t.Fatal("changed original tail", plan.Outputs())
	}
}
