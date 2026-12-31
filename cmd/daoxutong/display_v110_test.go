package main

import (
	"nc-segmenter/nc"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

const gbkMe = "\xc3\xbb"

func sample936V110(src []byte, dst []uint16) int {
	s := strings.ReplaceAll(string(src), gbkTest, "测试")
	s = strings.ReplaceAll(s, gbkMe, "没")
	if !utf8.ValidString(s) {
		return 0
	}
	units := utf16.Encode([]rune(s))
	if dst == nil {
		return len(units)
	}
	return copy(dst, units)
}

func adjacentGBKModel(t *testing.T, sameLine bool) (model, *nc.Preview) {
	t.Helper()
	raw, err := os.ReadFile("../../samples/fanuc_five.nc")
	if err != nil {
		t.Fatal(err)
	}
	first, _, ok := strings.Cut(string(raw), "N20T2")
	if !ok {
		t.Fatal("missing second tool")
	}
	comments := "(" + gbkTest + ")\n(" + gbkMe + ") S1200 M03"
	if sameLine {
		comments = "(" + gbkTest + gbkMe + ") S1200 M03"
	}
	src := strings.Replace(first, "S1200 M03", comments, 1) + "M30\n%\n"
	m := model{config: nc.DefaultConfig()}
	if err := m.reload([]source{{"gbk-adjacent.nc", []byte(src), nc.Fanuc}}, "40"); err != nil {
		t.Fatal(err)
	}
	in, err := m.selection("40", func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	p, err := nc.Prepare(t.TempDir(), in, nc.Options{ProgramNumber: 4200})
	if err != nil {
		t.Fatal(err)
	}
	return m, p
}

func TestV110GBKEncodingIsUniformAcrossAdjacentLines(t *testing.T) {
	for _, sameLine := range []bool{false, true} {
		t.Run(map[bool]string{false: "adjacent", true: "same-line"}[sameLine], func(t *testing.T) {
			m, plan := adjacentGBKModel(t, sameLine)
			var detail, review memoryEdit
			if err := m.showDetail(0, sample936V110, &detail); err != nil {
				t.Fatal(err)
			}
			if _, err := m.selection("40", func(int) bool { return true }); err != nil {
				t.Fatal(err)
			}
			if _, err := showReview(plan, sample936V110, &review); err != nil {
				t.Fatal(err)
			}
			want := "(测试没) S1200 M03"
			if !sameLine {
				want = "(测试)\r\n(没) S1200 M03"
			}
			if !strings.Contains(detail.value(), want) || !strings.Contains(review.value(), want) {
				t.Fatalf("wrong display\ndetail=%q\nreview=%q", detail.value(), review.value())
			}
			if strings.Contains(detail.value(), "û") || strings.Contains(review.value(), "û") {
				t.Fatal("valid UTF-8 lookalike was selected instead of the file encoding")
			}
			rawLine := "(" + gbkTest + ")\n(" + gbkMe + ") S1200 M03"
			if sameLine {
				rawLine = "(" + gbkTest + gbkMe + ") S1200 M03"
			}
			if !strings.Contains(plan.Outputs()[0].Content, rawLine) {
				t.Fatalf("preview changed source bytes")
			}
		})
	}
}

func TestV110EncodingControlsRemainStable(t *testing.T) {
	for _, tc := range []struct {
		name, comment, want string
	}{
		{"utf8", "测试🔧B", "测试🔧B"},
		{"ascii", "testB", "testB"},
		{"gbk", gbkTest + "B", "测试B"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, plan, _ := displaySample(t, tc.comment)
			var detail, review memoryEdit
			if err := m.showDetail(0, sample936, &detail); err != nil {
				t.Fatal(err)
			}
			if _, err := showReview(plan, sample936, &review); err != nil {
				t.Fatal(err)
			}
			want := "(" + tc.want + ") S1200 M03"
			if !strings.Contains(detail.value(), want) || !strings.Contains(review.value(), want) {
				t.Fatal("encoding control changed", detail.value(), review.value())
			}
		})
	}
}
