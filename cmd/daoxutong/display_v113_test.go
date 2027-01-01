package main

import (
	"fmt"
	"nc-segmenter/nc"
	"path/filepath"
	"strings"
	"testing"
)

func TestV113SameNameDetail(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		first, _, ok := strings.Cut(fiveSource(t, d), "N20T2")
		if !ok {
			t.Fatal("missing second tool")
		}
		base := strings.Replace(first, "S1200 M03", "("+gbkTest+") S1200 M03", 1) + "M30\n%\n"
		for _, tc := range []struct {
			name string
			bad  [2]bool
		}{
			{"normal", [2]bool{false, false}},
			{"both-mixed", [2]bool{true, true}},
			{"first-mixed", [2]bool{true, false}},
			{"second-mixed", [2]bool{false, true}},
		} {
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/merge=%t", d, tc.name, merge), func(t *testing.T) {
					checkSameNameDetail(t, base, tc.bad, merge)
				})
			}
		}
	}
}

func checkSameNameDetail(t *testing.T, base string, bad [2]bool, merge bool) {
	t.Helper()
	// Load B before A. Only the load order can distinguish two failed
	// details when neither source has a second card to check its path.
	var files []source
	for i, dir := range []string{"folder-B", "folder-A"} {
		src := base
		if bad[i] {
			src = strings.Replace(base, "X12.5", "(中) X12.5", 1)
		}
		files = append(files, source{filepath.Join(dir, "same.nc"), []byte(src), nc.Unknown})
	}
	m := loadSources(t, files...)
	if len(m.rows) != 2 {
		t.Fatal("expected two cards", m.rows)
	}
	// Also exercise preflight without relying on a previously opened detail.
	plan, dir := prepareRows(t, &m, merge, false, 0, 1)
	var review memoryEdit
	ticket, reviewErr := showReview(plan, fixture936, &review)
	var firstErr error
	for i, r := range m.rows {
		label := fmt.Sprintf("文件 %02d", i+1)
		if describeCard(r, true).file != label || r.card.Number != 1 || !r.checkedByDefault() {
			t.Fatal("wrong card", r)
		}
		var detail memoryEdit
		err := m.showDetail(i, fixture936, &detail)
		sel, selectErr := m.selection("40", func(j int) bool { return i == j })
		if !bad[i] {
			if err != nil || selectErr != nil || len(sel) != 1 || sel[0].Program != m.programs[i] ||
				!strings.HasPrefix(detail.value(), files[i].path+"\r\n") ||
				strings.Contains(detail.value(), files[1-i].path) || !strings.Contains(detail.value(), "(测试) S1200 M03") {
				t.Fatal("wrong detail or selection", label, err, selectErr)
			}
			continue
		}
		message := label + "  same.nc  段01  L12  GBK（CP936）转换失败"
		if err == nil || !strings.HasPrefix(err.Error(), message) || strings.Contains(err.Error(), "folder-") ||
			!strings.Contains(err.Error(), "已阻止该段进入确认") || detail.text != nil || selectErr != err || len(sel) != 0 {
			t.Fatal("ambiguous detail or selection allowed", label, err, selectErr)
		}
		if firstErr == nil {
			firstErr = err
			requireBlockedDisplay(t, ticket, reviewErr, &review, dir, message)
			if strings.Contains(reviewErr.Error(), "folder-") {
				t.Fatal("source directory leaked", reviewErr)
			}
		}
	}
	all, err := m.selection("40", func(int) bool { return true })
	if firstErr != nil {
		_, retry := plan.Review()
		if err != firstErr || len(all) != 0 || retry != (nc.Ticket{}) {
			t.Fatal("failed detail bypassed", err)
		}
		emptyDir(t, dir)
		return
	}
	if err != nil || len(all) != 2 || reviewErr != nil || ticket == (nc.Ticket{}) {
		t.Fatal("normal selection blocked", err, reviewErr)
	}
	emptyDir(t, dir)
	body := verifyWrite(t, plan, ticket, review.value(), false)
	_, raw, ok := strings.Cut(base, "O4200\n")
	if !ok || strings.Count(body, strings.TrimSuffix(raw, "M30\n%\n")) != 2 {
		t.Fatal("source bytes changed", body)
	}
}
