package main

import (
	"nc-segmenter/nc"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

const gbkTest = "\xb2\xe2\xca\xd4"

// Model the only CP936 characters in the fixture. The production size,
// conversion, coverage and control readback checks all run on Linux.
func sample936(src []byte, dst []uint16) int {
	s := strings.ReplaceAll(string(src), gbkTest, "测试")
	if !utf8.ValidString(s) {
		return 0
	}
	units := utf16.Encode([]rune(s))
	if dst == nil {
		return len(units)
	}
	return copy(dst, units)
}

type memoryEdit struct {
	text  []uint16
	fault string
}

func (e *memoryEdit) setText(buf []uint16) bool {
	if e.fault == "set" {
		return false
	}
	e.text = slices.Clone(buf)
	if e.fault == "wrong-content" {
		e.text[0]++
	}
	return true
}
func (e *memoryEdit) length() int {
	if e.fault == "length" {
		return len(e.text) - 2
	}
	return len(e.text) - 1
}
func (e *memoryEdit) getText(buf []uint16) int {
	n := copy(buf, e.text) - 1
	if e.fault == "short-read" {
		return n - 1
	}
	return n
}
func (e *memoryEdit) value() string {
	return string(utf16.Decode(e.text[:len(e.text)-1]))
}

func displaySample(t *testing.T, comment string) (model, *nc.Preview, string) {
	t.Helper()
	raw, err := os.ReadFile("../../samples/fanuc_five.nc")
	if err != nil {
		t.Fatal(err)
	}
	first, _, ok := strings.Cut(string(raw), "N20T2")
	if !ok {
		t.Fatal("missing second tool")
	}
	src := strings.Replace(first, "S1200 M03", "("+comment+") S1200 M03", 1) + "M30\n%\n"
	m := model{config: nc.DefaultConfig()}
	if err := m.reload([]source{{"demo.nc", []byte(src), nc.Fanuc}}, "40"); err != nil || len(m.rows) != 1 {
		t.Fatal(err, m.rows)
	}
	in, err := m.selection("40", func(int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p, err := nc.Prepare(dir, in, nc.Options{ProgramNumber: 4200})
	if err != nil || m.programs[0].Original(1) != src {
		t.Fatal(err, "lost original")
	}
	return m, p, dir
}

func TestV109DisplaySpindle(t *testing.T) {
	for _, tc := range []struct{ name, comment, shown string }{
		{"GBK-NUL", gbkTest + "\x00B", ""},
		{"GBK-multiple", "A\x00" + gbkTest + "\x00B", ""},
		{"UTF8-NUL", "测试\x00B", ""},
		{"ASCII-NUL", "test\x00B", ""},
		{"GBK", gbkTest + "B", "测试B"},
		{"UTF8", "测试🔧B", "测试🔧B"},
		{"ASCII", "testB", "testB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, plan, dir := displaySample(t, tc.comment)
			rawLine := "(" + tc.comment + ") S1200 M03\n"
			summary, _ := plan.Review()
			block := tc.shown == ""
			if !strings.Contains(summary, rawLine) || !strings.Contains(m.detail(0), rawLine) ||
				!strings.Contains(plan.Outputs()[0].Content, rawLine) || plan.Risky() != block ||
				m.rows[0].card.Red() != block || m.rows[0].checkedByDefault() == block {
				t.Fatal("source, review or default selection", m.rows, summary)
			}
			var detail, review memoryEdit
			detailErr := m.showDetail(0, sample936, &detail)
			_, selectErr := m.selection("40", func(int) bool { return true })
			ticket, err := showReview(plan, sample936, &review)
			if block {
				for _, e := range []error{detailErr, selectErr, err} {
					if e == nil || !strings.Contains(e.Error(), "NUL") {
						t.Fatal("missing reason", e)
					}
				}
				if ticket != (nc.Ticket{}) || detail.text != nil || review.text != nil {
					t.Fatal("partial display or usable ticket")
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatal(files, err)
				}
				return
			}
			if err != nil || detailErr != nil || selectErr != nil {
				t.Fatal(err, detailErr, selectErr)
			}
			want := "(" + tc.shown + ") S1200 M03\r\n"
			if !strings.Contains(detail.value(), want) || !strings.Contains(review.value(), want) {
				t.Fatal("lost spindle instruction", detail.value(), review.value())
			}
			if _, err := ticket.Write(false, false); err == nil {
				t.Fatal("missing final confirmation")
			}
			paths, err := ticket.Write(true, false)
			if err != nil || len(paths) != 2 {
				t.Fatal(paths, err)
			}
			data, err := os.ReadFile(paths[1])
			if err != nil || string(data) != plan.Outputs()[0].Content || !strings.Contains(string(data), rawLine) {
				t.Fatal("changed original bytes", err)
			}
		})
	}
}

// Target the speed digit by instruction, even when the buffer also
// contains generated framing, additional comments and the safety tail.
func corruptSpeed(t *testing.T, dst []uint16) {
	t.Helper()
	before := string(utf16.Decode(dst))
	if strings.Count(before, "S1200 M03") != 1 {
		t.Fatal("missing or ambiguous speed target", before)
	}
	offset := strings.Index(before, "S1200 M03")
	dst[len(utf16.Encode([]rune(before[:offset])))+1] = '9'
	if after := string(utf16.Decode(dst)); after != strings.Replace(before, "S1200 M03", "S9200 M03", 1) {
		t.Fatal("wrong mutation", after)
	}
}

func TestV109ConversionFailures(t *testing.T) {
	m, plan, dir := displaySample(t, gbkTest)
	for _, fault := range []string{"query", "convert", "short", "short-both", "embedded-zero", "changed-speed", "invalid-UTF16"} {
		t.Run(fault, func(t *testing.T) {
			shortBoth, changed := 0, 0
			var returns []int
			convert := func(src []byte, dst []uint16) int {
				n := sample936(src, dst)
				if fault == "short-both" {
					// Deliberately return the same short length for the
					// nil query and the destination copy. This exercises
					// complete936 after the two-call lengths compare equal.
					if dst == nil {
						shortBoth = n - 1
					}
					returns = append(returns, shortBoth)
					return shortBoth
				}
				if dst == nil {
					if fault == "query" {
						return 0
					}
					return n
				}
				switch fault {
				case "convert":
					return 0
				case "short":
					return n - 1
				case "embedded-zero":
					dst[2] = 0
				case "changed-speed":
					corruptSpeed(t, dst)
					changed++
				case "invalid-UTF16":
					dst[1] = 0xd800
				}
				return n
			}
			var edit memoryEdit
			if err := m.showDetail(0, convert, &edit); err == nil || !strings.Contains(err.Error(), "CP936") {
				t.Fatal("detail did not explain failure", err)
			}
			ticket, err := showReview(plan, convert, &edit)
			if err == nil || !strings.Contains(err.Error(), "CP936") || ticket != (nc.Ticket{}) || edit.text != nil {
				t.Fatal("incomplete conversion accepted", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("conversion failure wrote files", files, err)
			}
			if fault == "changed-speed" && changed != 2 {
				t.Fatal("expected both detail and selected original to change", changed)
			}
			if fault == "short-both" && (len(returns) < 2 || returns[0] != 13 || returns[1] != 13) {
				t.Fatal("original equal-short probe was not 13,13", returns)
			}
		})
	}
}

func TestV110EqualShortConversionVariant(t *testing.T) {
	m, plan, dir := displaySample(t, gbkTest+"AB")
	short := 0
	var calls []int
	convert := func(src []byte, dst []uint16) int {
		if dst == nil {
			short = sample936(src, nil) - 2
			calls = append(calls, short)
			return short
		}
		full := sample936(src, nil)
		fullText := make([]uint16, full)
		sample936(src, fullText)
		copy(dst, fullText)
		calls = append(calls, short)
		return short
	}
	var detail, review memoryEdit
	if err := m.showDetail(0, convert, &detail); err == nil || !strings.Contains(err.Error(), "CP936") {
		t.Fatal("equal short detail accepted", err)
	}
	ticket, err := showReview(plan, convert, &review)
	if err == nil || !strings.Contains(err.Error(), "CP936") || ticket != (nc.Ticket{}) {
		t.Fatal("equal short preview accepted", err)
	}
	if len(calls) < 4 || calls[0] != calls[1] || calls[2] != calls[3] || calls[0] <= 0 || calls[2] <= 0 {
		t.Fatal("short lengths were not equal", calls)
	}
	if detail.text != nil || review.text != nil {
		t.Fatal("partial text accepted")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("equal short conversion wrote files", files, err)
	}
}

func TestV109ControlReadback(t *testing.T) {
	m, plan, _ := displaySample(t, gbkTest)
	for _, fault := range []string{"set", "length", "short-read", "wrong-content"} {
		t.Run(fault, func(t *testing.T) {
			edit := &memoryEdit{fault: fault}
			if err := m.showDetail(0, sample936, edit); err == nil {
				t.Fatal("invalid detail display")
			}
			if _, err := m.selection("40", func(int) bool { return true }); err == nil {
				t.Fatal("selected unreadable detail")
			}
			if ticket, err := showReview(plan, sample936, edit); err == nil || ticket != (nc.Ticket{}) {
				t.Fatal("control mismatch accepted", err)
			}
			edit.fault = ""
			if err := m.showDetail(0, sample936, edit); err != nil {
				t.Fatal(err)
			}
			if _, err := m.selection("40", func(int) bool { return true }); err != nil {
				t.Fatal("successful retry still blocked", err)
			}
		})
	}
}

func TestV109NULOutsideReview(t *testing.T) {
	raw, err := os.ReadFile("../../samples/fanuc_five.nc")
	if err != nil {
		t.Fatal(err)
	}
	// L12 follows the first cut, so this line is absent from the summary.
	src := strings.Replace(string(raw), "X12.5", "("+gbkTest+"\x00B) X12.5", 1)
	m := model{config: nc.DefaultConfig()}
	if err := m.reload([]source{{"demo.nc", []byte(src), nc.Fanuc}}, "40"); err != nil {
		t.Fatal(err)
	}
	for _, merge := range []bool{false, true} {
		in := []nc.Selection{{Program: m.programs[0], Numbers: []int{1, 2}}}
		p, err := nc.Prepare(t.TempDir(), in, nc.Options{Merge: merge, ProgramNumber: 4200})
		if err != nil {
			t.Fatal(err)
		}
		summary, _ := p.Review()
		if strings.Contains(summary, "\x00") || !strings.Contains(p.Outputs()[0].Content, "\x00") {
			t.Fatal("invalid fixture")
		}
		if ticket, err := showReview(p, sample936, &memoryEdit{}); err == nil || !strings.Contains(err.Error(), "NUL") || ticket != (nc.Ticket{}) {
			t.Fatal("unreadable body accepted", err)
		}
	}
}
