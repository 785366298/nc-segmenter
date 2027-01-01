package main

import (
	"fmt"
	"nc-segmenter/nc"
	"path/filepath"
	"strings"
	"testing"
)

type fragmentCase struct {
	name, opener, raw, shown string
	tail, risk, renumber     bool
}

func TestV112CommentFragments(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		first, _, found := strings.Cut(fiveSource(t, d), "N20T2")
		if !found {
			t.Fatal("unexpected first tool")
		}
		cancel := "G80 G40"
		if d == nc.Mitsubishi {
			cancel = "G40 G80"
		}
		for _, tc := range []fragmentCase{
			{"after-close", " (abc\n", "; note) \x81G00 Z25", "; note) [0x81]G00 Z25", false, true, false},
			{"inside", " (abc\n", "\x81S1200) G00 Z25", "丼1200) G00 Z25", false, false, false},
			{"original-tail", "(abc\n", "\x81X0) " + cancel, "乆0) " + cancel, true, false, false},
			{"same-line", "\n", "(\x81S1200) G00 Z25", "(丼1200) G00 Z25", false, false, false},
			{"nested", " (a (b\n", "\x81X0) ; note) \x81G00 Z25", "乆0) ; note) [0x81]G00 Z25", false, true, false},
			{"nested-tail-N", "(a (b\n", "\x81X0) \x81S1200) " + cancel, "乆0) 丼1200) " + cancel, true, false, true},
		} {
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/merge=%t", d, tc.name, merge), func(t *testing.T) {
					checkCommentFragment(t, d, first, cancel, tc, merge)
				})
			}
		}
	}
}

func checkCommentFragment(t *testing.T, d nc.Dialect, first, cancel string, tc fragmentCase, merge bool) {
	t.Helper()
	const end = "G49 M09\nG00 Z25\nM05\n"
	const rest = "\nG90 G00 Z40\nG49\nM09\nM05\n"
	prefix, ok := strings.CutSuffix(first, end)
	if !ok {
		t.Fatal("missing last retract")
	}
	body := prefix + "G49 M09" + tc.opener + tc.raw + "\nM05\n"
	wantBody := body + cancel + rest
	if tc.tail {
		body = first + tc.opener + tc.raw + rest
		wantBody = body
	}
	eol := "\n"
	if strings.HasPrefix(tc.name, "nested") {
		eol = "\r\n"
	}
	lines := func(s string) string { return strings.ReplaceAll(s, "\n", eol) }
	src := lines(body + "M30\n%\n")
	m := loadSources(t, source{"fragment.nc", []byte(src), d})
	if len(m.rows) != 1 || m.rows[0].card.Red() != tc.risk || m.rows[0].checkedByDefault() == tc.risk {
		t.Fatal("wrong risk or default selection", m.rows)
	}
	var detail, review memoryEdit
	if err := m.showDetail(0, fixture936, &detail); err != nil {
		t.Fatal(err)
	}
	in, err := m.selection("40", func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	plan, err := nc.Prepare(dir, in, nc.Options{Merge: merge, ProgramNumber: 4200, Renumber: tc.renumber})
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := showReview(plan, fixture936, &review)
	if err != nil {
		t.Fatal(err)
	}
	wantReview, wantRaw := tc.shown, tc.raw
	if tc.renumber {
		// First 13 code lines precede the tail. The new N word
		// belongs after both close parentheses, outside the comment.
		wantReview = strings.Replace(wantReview, cancel, "N140 "+cancel, 1)
		wantRaw = strings.Replace(wantRaw, cancel, "N140 "+cancel, 1)
	}
	for _, check := range []struct{ text, want string }{
		{detail.value(), tc.shown}, {review.value(), wantReview},
	} {
		if !strings.Contains(check.text, "\r\n"+check.want+"\r\n") ||
			strings.Contains(check.text, "指令地址前有异常字节") != tc.risk ||
			strings.Count(check.text, "[0x81]") != strings.Count(check.want, "[0x81]") {
			t.Fatalf("want line %q, got %q", check.want, check.text)
		}
	}
	if strings.Contains(review.value(), "安全尾（沿用原文") != tc.tail ||
		!tc.tail && !strings.Contains(review.value(), "可能重复，全部保留，请核对原文 L15\r\n"+wantReview) {
		t.Fatal("wrong summary section", review.value())
	}
	raw, _ := plan.Review()
	if !strings.Contains(raw, wantRaw) || strings.Contains(raw, "[0x81]") {
		t.Fatal("altered raw review", raw)
	}
	if tc.risk {
		if paths, e := ticket.Write(true, false); e == nil || len(paths) != 0 {
			t.Fatal("ordinary confirmation allowed", paths, e)
		}
		emptyDir(t, dir)
	}
	data := verifyWrite(t, plan, ticket, review.value(), tc.risk)
	if strings.Count(data, lines(tc.opener+wantRaw+"\n")) != 1 || strings.Contains(data, "[0x81]") ||
		strings.Count(data, "G90 G00 Z40") != 1 || !tc.renumber && data != lines(wantBody+"M30\n%\n") {
		t.Fatal("changed NC bytes or repeated tail", data)
	}
}

func TestV112SameNamePreflight(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := strings.Replace(fiveSource(t, d), "S1200 M03", "("+gbkTest+") S1200 M03", 1)
		for _, merge := range []bool{false, true} {
			for bad := range 2 {
				for _, single := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/merge=%t/bad=%d/single=%t", d, merge, bad+1, single), func(t *testing.T) {
						checkSameNamePreflight(t, d, base, merge, bad, single)
					})
				}
			}
		}
	}
}

func checkSameNamePreflight(t *testing.T, d nc.Dialect, base string, merge bool, bad int, single bool) {
	t.Helper()
	files := []source{
		{filepath.Join("folder-A", "same.nc"), []byte(base), d},
		{filepath.Join("folder-B", "same.nc"), []byte(base), d},
	}
	code, line, comment := "G41 D02 X8", "L24", "中"
	if single {
		// The second file must keep its card number even
		// when the entire first file was deselected.
		code, line, comment = "G55 S900 M3", "L19", gbkMe
	}
	target := "(" + comment + ") " + code
	files[bad].data = []byte(strings.Replace(base, code, target, 1))
	m := loadSources(t, files...)
	if len(m.rows) != 10 || m.programs[0].Encoding() != "GBK" || m.programs[1].Encoding() != "GBK" {
		t.Fatal("wrong batch")
	}
	if err := m.showDetail(0, fixture936, &memoryEdit{}); err != nil {
		t.Fatal(err)
	}
	rowIndex := bad*5 + 1
	choose := func(i int) bool { return m.rows[i].checkedByDefault() && (!single || i == rowIndex) }
	in, err := m.selection("40", choose)
	if err != nil || single && (len(in) != 1 || len(in[0].Numbers) != 1) ||
		!single && (len(in) != 2 || len(in[0].Numbers) != 5 || len(in[1].Numbers) != 5) {
		t.Fatal("wrong selection", in, err)
	}
	dir := t.TempDir()
	plan, err := nc.Prepare(dir, in, nc.Options{Merge: merge, ProgramNumber: 4200})
	if err != nil || plan.Risky() {
		t.Fatal("unexpected preparation result", err)
	}
	_, old := plan.Review()
	if (old != (nc.Ticket{})) != single {
		t.Fatal("unexpected raw ticket")
	}
	convert := func(src []byte, dst []uint16) int {
		if single && string(src) == target && dst != nil {
			return 0
		}
		return fixture936(src, dst)
	}
	var edit memoryEdit
	ticket, err := showReview(plan, convert, &edit)
	label := describeCard(m.rows[rowIndex], true).file
	other := describeCard(m.rows[(1-bad)*5+1], true).file
	requireBlockedDisplay(t, ticket, err, &edit, dir, label, "same.nc", "段02", line, "CP936")
	if strings.Contains(err.Error(), other) || strings.Contains(err.Error(), "folder-") {
		t.Fatal("ambiguous file or unnecessary path", err)
	}
	_, retry := plan.Review()
	if retry != (nc.Ticket{}) {
		t.Fatal("raw review bypass")
	}
	for _, risk := range []bool{false, true} {
		if paths, e := old.Write(true, risk); e == nil || len(paths) != 0 {
			t.Fatal("old ticket usable", paths, e)
		}
	}
	emptyDir(t, dir)
	// Looking up the identified card must report the same line and
	// keep the failed detail from entering a subsequent selection.
	detailErr := m.showDetail(rowIndex, convert, &memoryEdit{})
	_, selectionErr := m.selection("40", choose)
	if detailErr == nil || selectionErr != detailErr || !strings.Contains(detailErr.Error(), err.Error()) ||
		strings.Contains(detailErr.Error(), "folder-") {
		t.Fatal("inconsistent detail or selection", err, detailErr, selectionErr)
	}
}
