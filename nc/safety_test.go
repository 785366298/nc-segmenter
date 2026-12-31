package nc

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCommentAndFrameOffsets(t *testing.T) {
	src := "(99% done)%\nO42(OP: test)\nN30T1M6\n(continued\n T50 M06 G61.1 M30\n)\nG0X1\nN70M30 (end)\n(x%y)%"
	p := analyze(t, "percent", src, Fanuc)
	if len(p.Cards()) != 1 || !p.Cards()[0].Red() || p.Original(1) != src || DefaultConfig().Detect([]byte(src)) != Unknown {
		t.Fatal(p.Cards())
	}
	out := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 42}).Outputs()[0].Content
	for _, keep := range []string{"(99% done)\n(OP: test)", "(continued\n T50 M06 G61.1 M30\n)", "N70 (end)\n(x%y)"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("comment or label damaged: %q", out)
		}
	}
	for _, end := range []string{"/M30", "M30 M2", "M30\nG0X2", "O2", "(unclosed", "M30 (open", "G90%"} {
		q := analyze(t, "bad", "O1\nT1M6\n"+end, Fanuc)
		if _, err := Prepare(t.TempDir(), []Selection{selectAll(q)}, Options{ProgramNumber: 1}); err == nil || !q.Cards()[0].Red() {
			t.Error(end)
		}
	}
}

func TestUnprovenCancellationAndMacroLocks(t *testing.T) {
	for _, mid := range []string{"G81 Z-1 R1\n/G80", "G83 Z-1 R1 G80", "G41D1\n/G40", "G43H1\n/G49", "G66.1P10", "M198P10", "/T4M6"} {
		src := "T1M6\n" + mid + "\nT2M6\nG80 G49 G40"
		p := analyze(t, "lock", src, Fanuc)
		if cards := p.Cards(); len(cards) != 1 || !cards[0].Locked || !cards[0].Red() || p.Original(1) != src {
			t.Errorf("%s: %+v", mid, cards)
		}
	}
}

func TestMissingSetupIsNeverAutoApproved(t *testing.T) {
	src := sample(t, "fanuc_five")
	for _, tc := range []struct {
		from, to string
		index    int
	}{
		{"G43 H02", "G43", 1}, {"G41 D02", "G41", 1},
		{"G43 H01 Z25", "G43 Z25\nH01", 0}, {"R2 Q1", "Q1", 3},
		{"G00 X0 Y0\nG43 H01 Z25\nG01 Z-1.5", "G01 G43 H01 X0 Y0 Z-1.5", 0},
		{"S1200 M03", "M03\nS1200", 0}, {"G05.1 Q0", "G05.1 Q1", 0},
		{"G90 G00 Z25", "G20 G90 G00 Z25", 4},
	} {
		p := analyze(t, "bad", strings.Replace(src, tc.from, tc.to, 1), Fanuc)
		cards := p.Cards()
		if len(cards) <= tc.index || !cards[tc.index].Red() {
			t.Errorf("%q not red: %+v", tc.to, cards)
			continue
		}
		dir := t.TempDir()
		plan := prep(t, dir, []Selection{{p, []int{tc.index + 1}}}, Options{ProgramNumber: 100})
		_, ticket := plan.Review()
		if _, err := ticket.Write(true, false); err == nil || !plan.Risky() {
			t.Fatal(tc)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
}

func TestInheritedSetupAtSpindleStartAndFirstCut(t *testing.T) {
	src := strings.Replace(sample(t, "fanuc_five"), "G55 S900 M3\nM08 F100", "G55 M3\nS00900.00 M08", 1)
	src = strings.Replace(src, "S1200", "S01200.00", 1)
	p := analyze(t, "inherit", src, Fanuc)
	plan := prep(t, t.TempDir(), []Selection{{p, []int{2}}}, Options{ProgramNumber: 1111})
	out := plan.Outputs()[0].Content
	if plan.Risky() || !strings.Contains(out, "M6\nS01200.00\nF150.00\nG55 M3\nS00900.00 M08") || strings.Count(out, "M3\n") != 1 {
		t.Fatal(out)
	}
	one := analyze(t, "again", out, Fanuc)
	if firstCut(t, p, p.segments[1]) != firstCut(t, one, one.segments[0]) || one.Cards()[0].Red() {
		t.Fatal(out, one.Cards())
	}
}

func TestDiscontinuousSelectionAndGuards(t *testing.T) {
	raw := sample(t, "fanuc_five")
	p := analyze(t, "A", raw, Fanuc)
	dir := t.TempDir()
	opt := Options{ProgramNumber: 100, Merge: true, OptionalStop: true}
	plan := prep(t, dir, []Selection{{p, []int{4, 1, 3}}}, opt)
	out := plan.Outputs()[0].Content
	review, _ := plan.Review()
	if strings.Count(out, "M01\n") != 2 || strings.Count(out, "G90 G00 Z40") != 2 || strings.Count(review, "段首") != 3 ||
		strings.Contains(out, "OP: SLOT") || !strings.Contains(out, "G21 G17 G90 G94 G55 G98") || strings.Index(out, "FACE A") > strings.Index(out, "FACE C") {
		t.Fatal(out, review)
	}
	if _, err := Prepare(dir, []Selection{{p, []int{4}}, {p, []int{1}}}, opt); err == nil {
		t.Fatal("reordering through duplicate selection")
	}
	if _, err := Prepare(dir, []Selection{selectAll(p)}, Options{ProgramNumber: 9999}); err == nil {
		t.Fatal("O number overflow")
	}
	gbk := analyze(t, "gbk", sample(t, "choose_gbk"), Fanuc)
	utf := analyze(t, "utf", strings.Replace(raw, "DEMO", "合成", 1), Fanuc)
	if _, err := Prepare(dir, []Selection{selectAll(gbk), selectAll(utf)}, opt); err == nil {
		t.Fatal("mixed encoding")
	}
	q := analyze(t, "inch", strings.Replace(raw, "G21", "G20", 1), Fanuc)
	plan = prep(t, dir, []Selection{selectAll(p), selectAll(q)}, opt)
	if !plan.Risky() {
		t.Fatal("shared height across different units")
	}
}

func TestConfigOrderAndStandaloneLineLabels(t *testing.T) {
	for _, pair := range [][2]string{
		{"{speed} {spindle}", "{spindle} {speed}"},
		{`"{distance}", "{preselect}"`, `"{distance} {preselect}"`},
		{`"G40 G49 G80", "{distance}"`, `"{distance}", "G40 G49 G80"`},
		{"G05.1", "(x)G05.1"},
	} {
		if _, err := LoadConfig([]byte(strings.Replace(string(defaults), pair[0], pair[1], 1))); err == nil {
			t.Fatal(pair)
		}
	}
	p := analyze(t, "labels", "N70 (N10)\nN30T3M6\nN80G0X8\nM30", Fanuc)
	out := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{Renumber: true, ProgramNumber: 9}).Outputs()[0]
	if !strings.Contains(out.Content, "N10 (N10)\nN20T3M6\nN30G0X8") {
		t.Fatal(out)
	}
}

func TestConservativeCycleArcAndRetract(t *testing.T) {
	p := analyze(t, "variant", "T1M6\nG84.1 Z-2 R1\nT2M6\nG80", Fanuc)
	if len(p.Cards()) != 1 || !p.Cards()[0].Locked || !p.Cards()[0].Red() {
		t.Fatal(p.Cards())
	}
	src := sample(t, "choose_gbk")
	p = analyze(t, "arc", strings.Replace(src, "G01Z-1", "G01Z-1\r\nG18G02I1K-8", 1), Fanuc)
	c := p.Cards()[0]
	if c.TimeText() != "未知" || c.ZText() != "未知" {
		t.Fatal(c)
	}
	for _, pair := range [][2]string{
		{"M05", "M05 G55"},
		{"G43H8Z20\r\nG01Z-1", "G43H8\r\nG98G81X1Y2Z-1R2\r\nG80"},
		{"G01Z-1", "G98G81X1Y2Z-1R2\r\nG80"},
	} {
		raw := strings.Replace(src, pair[0], pair[1], 1)
		// Replace only the post-cycle rapid in the last case.
		if pair[0] == "G01Z-1" {
			raw = strings.Replace(raw, "G0Z20", "", 1)
		}
		q := analyze(t, "frame", raw, Fanuc)
		if !q.Cards()[0].Red() {
			t.Fatal(pair, q.Cards())
		}
	}
	for _, height := range []string{"", "19.99", "-5"} {
		q, err := DefaultConfig().Analyze("low.nc", []byte(src), Fanuc, height)
		if err != nil || !q.Cards()[0].Red() {
			t.Fatal(height, err)
		}
	}
}

func TestSavedBytesMatchApprovedPlan(t *testing.T) {
	dir := t.TempDir()
	src := sample(t, "choose_gbk")
	p := analyze(t, "checked", src, Fanuc)
	plan := prep(t, dir, []Selection{selectAll(p)}, Options{ProgramNumber: 5123})
	view, ticket := plan.Review()
	if !strings.Contains(view, "G90 G00 Z40") || !strings.Contains(view, "G43H8Z20") || plan.Risky() {
		t.Fatal(view)
	}
	exposed := plan.Outputs()
	exposed[0].Content = "changed"
	paths, err := ticket.Write(true, false)
	if err != nil || len(paths) != 2 {
		t.Fatal(err, paths)
	}
	actual, err := os.ReadFile(paths[1])
	if err != nil || string(actual) != plan.Outputs()[0].Content || !strings.HasPrefix(string(actual), strings.TrimSuffix(src, "M30\r\n%")) {
		t.Fatalf("%q %v", actual, err)
	}
	record, err := os.ReadFile(paths[0])
	if err != nil || !strings.Contains(string(record), fmt.Sprintf("%x", sha256.Sum256(actual))) {
		t.Fatal(err, string(record))
	}
}
