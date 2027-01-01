package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"nc-segmenter/nc"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Deliberately reject every multibyte sequence outside the synthetic
// vocabulary. In particular a UTF-8 heading cannot pass through as GBK.
func fixture936(src []byte, dst []uint16) int {
	n := 0
	for len(src) > 0 {
		u := uint16(src[0])
		if u < 128 {
			src = src[1:]
		} else {
			if len(src) < 2 {
				return 0
			}
			switch string(src[:2]) {
			case gbkTest[:2]:
				u = '测'
			case gbkTest[2:]:
				u = '试'
			case gbkMe:
				u = '没'
			case "\x81S":
				u = '丼'
			case "\x81X":
				u = '乆'
			case "\x81G":
				u = '丟'
			case "\x81F":
				u = '丗'
			default:
				return 0
			}
			src = src[2:]
		}
		if dst != nil {
			if n >= len(dst) {
				return 0
			}
			dst[n] = u
		}
		n++
	}
	return n
}

func fiveSource(t *testing.T, d nc.Dialect) string {
	t.Helper()
	raw, err := os.ReadFile("../../samples/" + string(d) + "_five.nc")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func loadSources(t *testing.T, files ...source) model {
	t.Helper()
	m := model{config: nc.DefaultConfig()}
	if err := m.reload(files, "40"); err != nil {
		t.Fatal(err)
	}
	for i, p := range m.programs {
		var original strings.Builder
		for _, c := range p.Cards() {
			original.WriteString(p.Original(c.Number))
		}
		if original.String() != string(files[i].data) {
			t.Fatal("changed source bytes", files[i].path)
		}
	}
	return m
}

func prepareRows(t *testing.T, m *model, merge, stop bool, rows ...int) (*nc.Preview, string) {
	t.Helper()
	sel, err := m.selection("40", func(i int) bool { return slices.Contains(rows, i) })
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	plan, err := nc.Prepare(dir, sel, nc.Options{ProgramNumber: 4200, Merge: merge, OptionalStop: stop})
	if err != nil {
		t.Fatal(err)
	}
	return plan, dir
}

func emptyDir(t *testing.T, dir string) {
	t.Helper()
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected output", files, err)
	}
}

func requireBlockedDisplay(t *testing.T, ticket nc.Ticket, err error, edit *memoryEdit, dir string, reasons ...string) {
	t.Helper()
	if err == nil || ticket != (nc.Ticket{}) || edit.text != nil {
		t.Fatal("failure was not closed", err, ticket, edit.text)
	}
	for _, reason := range reasons {
		if !strings.Contains(err.Error(), reason) {
			t.Fatal("missing", reason, err)
		}
	}
	for _, risk := range []bool{false, true} {
		if paths, e := ticket.Write(true, risk); e == nil || len(paths) != 0 {
			t.Fatal("ticket usable", paths, e)
		}
	}
	emptyDir(t, dir)
}

// Run real writes, including the confirmation log. Raw review bytes can
// have mixed line endings. Windows EDIT uses CRLF for all of them.
func verifyWrite(t *testing.T, plan *nc.Preview, ticket nc.Ticket, view string, risk bool) string {
	t.Helper()
	if plan.Risky() != risk {
		t.Fatal("unexpected risk", view)
	}
	if _, err := ticket.Write(false, risk); err == nil {
		t.Fatal("wrote without final confirmation")
	}
	paths, err := ticket.Write(true, risk)
	if err != nil || len(paths) != len(plan.Outputs())+1 {
		t.Fatal(paths, err)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var log struct {
		Version, Review string
		Raw             []byte            `json:"review_base64"`
		Encoding        string            `json:"review_encoding"`
		Risk            bool              `json:"risk_accepted"`
		Hashes          map[string]string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &log); err != nil {
		t.Fatal(err)
	}
	normalize := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if log.Version != "v1.0.14" || log.Risk != risk || normalize(log.Review) != normalize(view) {
		t.Fatalf("record differs from EDIT: %s\n%q", raw, view)
	}
	summary, _ := plan.Review()
	if summary != log.Review && (string(log.Raw) != summary || !strings.Contains(log.Encoding, "GBK")) {
		t.Fatal("missing raw review or source encoding", string(raw))
	}
	var data strings.Builder
	for i, out := range plan.Outputs() {
		body, err := os.ReadFile(paths[i+1])
		if err != nil || filepath.Base(paths[i+1]) != out.Name || string(body) != out.Content ||
			log.Hashes[out.Name] != fmt.Sprintf("%x", sha256.Sum256(body)) {
			t.Fatal("changed NC or digest", out.Name, err)
		}
		data.Write(body)
	}
	return data.String()
}

func TestV111SelectedOriginal(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := strings.Replace(fiveSource(t, d), "S1200 M03", "("+gbkTest+") S1200 M03", 1)
		for _, where := range []struct {
			code string
			line int
		}{{"G55 S900 M3", 19}, {"G41 D02 X8", 24}} {
			for _, fault := range []string{"mixed", "query", "equal-short", "ok"} {
				comment := gbkMe
				if fault == "mixed" {
					comment = "中"
				}
				target := "(" + comment + ") " + where.code
				src := strings.Replace(base, where.code, target, 1)
				for _, all := range []bool{false, true} {
					for _, merge := range []bool{false, true} {
						for _, opened := range []bool{false, true} {
							name := fmt.Sprintf("%s/L%d/%s/all=%t/merge=%t/detail=%t", d, where.line, fault, all, merge, opened)
							t.Run(name, func(t *testing.T) {
								checkSelectedOriginal(t, d, src, target, where.code, where.line, fault, all, merge, opened)
							})
						}
					}
				}
			}
		}
	}
}

func checkSelectedOriginal(t *testing.T, d nc.Dialect, src, target, code string, lineNumber int, fault string, all, merge, opened bool) {
	t.Helper()
	m := loadSources(t, source{"mixed.nc", []byte(src), d})
	if len(m.rows) != 5 || m.programs[0].Encoding() != "GBK" || !utf8.ValidString(m.programs[0].Original(2)) {
		t.Fatal("bad encoding fixture")
	}
	if err := m.showDetail(0, fixture936, &memoryEdit{}); err != nil {
		t.Fatal(err)
	}
	choose := func(i int) bool { return !all && i == 1 || all && m.rows[i].checkedByDefault() }
	sel, err := m.selection("40", choose)
	want := []int{2}
	if all {
		want = []int{1, 2, 3, 4, 5}
	}
	if err != nil || len(sel) != 1 || !slices.Equal(sel[0].Numbers, want) {
		t.Fatal(err, sel)
	}
	dir := t.TempDir()
	plan, err := nc.Prepare(dir, sel, nc.Options{ProgramNumber: 4200, Merge: merge})
	if err != nil || plan.Risky() {
		t.Fatal("wrong fixture", err)
	}
	summary, _ := plan.Review()
	if strings.Contains(summary, target) != (lineNumber == 19) {
		t.Fatal("wrong summary fixture", summary)
	}
	var calls []int
	convert := func(src []byte, dst []uint16) int {
		if string(src) != target {
			return fixture936(src, dst)
		}
		n := fixture936(src, nil)
		switch fault {
		case "query":
			n = 0
		case "equal-short":
			buf := make([]uint16, n)
			fixture936(src, buf)
			n--
			copy(dst, buf[:n])
		default:
			n = fixture936(src, dst)
		}
		calls = append(calls, n)
		return n
	}
	checkCalls := func() {
		t.Helper()
		n := fixture936([]byte(target), nil)
		switch fault {
		case "query", "mixed":
			if !slices.Equal(calls, []int{0}) {
				t.Fatal("query not reached", calls)
			}
		case "equal-short":
			if n <= 1 || !slices.Equal(calls, []int{n - 1, n - 1}) {
				t.Fatal("not equal-short", calls)
			}
		default:
			if len(calls) < 2 || calls[0] != n || calls[1] != n {
				t.Fatal("source conversion skipped", calls)
			}
		}
		calls = nil
	}
	line := fmt.Sprintf("L%d", lineNumber)
	if opened {
		var detail memoryEdit
		e := m.showDetail(1, convert, &detail)
		checkCalls()
		_, se := m.selection("40", choose)
		if fault == "ok" {
			if e != nil || se != nil || !strings.Contains(detail.value(), "(没) "+code) {
				t.Fatal(e, se)
			}
		} else {
			if e == nil || se == nil || !strings.Contains(e.Error(), line) || !strings.Contains(se.Error(), "CP936") || detail.text != nil {
				t.Fatal(e, se)
			}
			emptyDir(t, dir)
		}
	}
	// Even a plan captured before a failed detail must independently fail.
	var review memoryEdit
	ticket, err := showReview(plan, convert, &review)
	checkCalls()
	if fault != "ok" {
		requireBlockedDisplay(t, ticket, err, &review, dir, "CP936", "mixed.nc", "段02", line)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if data := verifyWrite(t, plan, ticket, review.value(), false); strings.Count(data, target) != 1 {
		t.Fatal("lost selected line", data)
	}
}

func TestV111SpeedFaultAtEachStage(t *testing.T) {
	for _, suffix := range []string{"", "AB"} {
		for _, stage := range []string{"detail", "output", "summary"} {
			t.Run(stage+"/"+suffix, func(t *testing.T) {
				m, plan, dir := displaySample(t, gbkTest+suffix)
				output := plan.Outputs()[0].Content
				spindle := "(" + gbkTest + suffix + ") S1200 M03"
				changed, bodySeen := 0, false
				convert := func(src []byte, dst []uint16) int {
					n := fixture936(src, dst)
					if dst == nil {
						return n
					}
					raw := string(src)
					if raw == output {
						bodySeen = true
					}
					if stage == "detail" && raw == spindle && !bodySeen ||
						stage == "output" && raw == output ||
						stage == "summary" && raw == spindle && bodySeen {
						corruptSpeed(t, dst)
						changed++
					}
					return n
				}
				var edit memoryEdit
				var ticket nc.Ticket
				var err error
				if stage == "detail" {
					err = m.showDetail(0, convert, &edit)
					if _, e := m.selection("40", func(int) bool { return true }); e == nil || !strings.Contains(e.Error(), "CP936") {
						t.Fatal("detail still selectable", e)
					}
				} else {
					ticket, err = showReview(plan, convert, &edit)
				}
				if changed != 1 || bodySeen != (stage != "detail") {
					t.Fatal("wrong stage", stage, changed, bodySeen)
				}
				reason := map[string]string{"detail": "详情", "output": "拟输出正文", "summary": "预览摘要"}[stage]
				requireBlockedDisplay(t, ticket, err, &edit, dir, "CP936", reason)
			})
		}
	}
}

func TestV111ContinuousHeadings(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := strings.Replace(fiveSource(t, d), "G49 M09\nG00 Z25", "G49 M09\nG00 X12.5 Z25", 1)
		for _, tc := range []struct{ name, comment, want string }{
			{"GBK", gbkTest, "测试"}, {"GBK-both", gbkTest + gbkMe, "测试没"},
			{"UTF8", "测试🔧", "测试🔧"}, {"ASCII", "test", "test"},
		} {
			src := strings.Replace(base, "S1200 M03", "("+tc.comment+") S1200 M03", 1)
			for _, mode := range []string{"independent", "merge", "M01"} {
				t.Run(string(d)+"/"+tc.name+"/"+mode, func(t *testing.T) {
					m := loadSources(t, source{"段首（含原有起刀行）🔧.nc", []byte(src), d})
					for _, i := range []int{0, 1} {
						if err := m.showDetail(i, fixture936, &memoryEdit{}); err != nil {
							t.Fatal(err)
						}
					}
					plan, _ := prepareRows(t, &m, mode != "independent", mode == "M01", 0, 1)
					var review memoryEdit
					ticket, err := showReview(plan, fixture936, &review)
					if err != nil {
						t.Fatal(err)
					}
					text := review.value()
					if !strings.Contains(text, "段02  T02") || !strings.Contains(text, "("+tc.want+") S1200 M03") ||
						!strings.Contains(text, "G55 S900 M3") || strings.Contains(text, "\r\nM01\r\n") != (mode == "M01") ||
						strings.Contains(text, "连续原段") != (mode != "independent") {
						t.Fatal(text)
					}
					if first, _, _ := strings.Cut(text, "段02  T02"); strings.Contains(first, "可能重复") {
						t.Fatal("unexpected boundary marker", text)
					}
					data := verifyWrite(t, plan, ticket, text, false)
					if !strings.Contains(data, "("+tc.comment+") S1200 M03\n") || strings.Contains(data, "\nM01\n") != (mode == "M01") {
						t.Fatal(data)
					}
				})
			}
		}
	}
}

func TestV111AddressBytes(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := fiveSource(t, d)
		for _, tc := range []struct{ name, old, raw, want string }{
			{"S", "S1200 M03", "\x81S1200 M03", "[0x81]S1200 M03"},
			{"X", "G00 X0 Y0", "G00 \x81X0 Y0", "G00 [0x81]X0 Y0"},
			{"G", "G43 H01 Z25", "\x81G43 H01 Z25", "[0x81]G43 H01 Z25"},
			{"F", "M08 F150.00", "M08 \x81F150.00", "M08 [0x81]F150.00"},
			{"comment-X", "G00 X0 Y0", "(" + gbkTest + gbkMe + ") G00 \x81X0 Y0", "(测试没) G00 [0x81]X0 Y0"},
			{"two", "G00 X0 Y0", "(\x81S) \x81G00 \x81X0 Y0", "(丼) [0x81]G00 [0x81]X0 Y0"},
		} {
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/merge=%t", d, tc.name, merge), func(t *testing.T) {
					src := strings.Replace(base, tc.old, tc.raw, 1)
					m := loadSources(t, source{"address.nc", []byte(src), d})
					if !m.rows[0].card.Red() || m.rows[0].checkedByDefault() {
						t.Fatal("lost red card")
					}
					words := nc.Parse([]byte(tc.raw))[0].Words
					for _, w := range words {
						if !strings.Contains(tc.want, tc.raw[w.Start:w.End]) {
							t.Fatal("bad test expectation", w, tc.want)
						}
					}
					var detail, review memoryEdit
					if err := m.showDetail(0, fixture936, &detail); err != nil {
						t.Fatal(err)
					}
					plan, dir := prepareRows(t, &m, merge, false, 0)
					ticket, err := showReview(plan, fixture936, &review)
					if err != nil {
						t.Fatal(err)
					}
					for _, text := range []string{detail.value(), review.value()} {
						if !strings.Contains(text, "\r\n"+tc.want+"\r\n") || !strings.Contains(text, "指令地址前有异常字节") {
							t.Fatal(text)
						}
					}
					if paths, e := ticket.Write(true, false); e == nil || len(paths) > 0 {
						t.Fatal("ordinary approval", paths, e)
					}
					emptyDir(t, dir)
					if data := verifyWrite(t, plan, ticket, review.value(), true); strings.Count(data, tc.raw+"\n") != 1 || strings.Contains(data, "[0x81]") {
						t.Fatal("altered address bytes", data)
					}
				})
			}
		}
	}
}

// The GBK evidence lives entirely in the unselected second tool.
func ambiguousThird(src string) string {
	src = strings.Replace(src, "SLOT B", gbkTest, 1)
	src = strings.Replace(src, "FACE C", gbkMe, 1)
	return strings.Replace(src, "G54 S1350 M03", "("+gbkMe+") G54 S1350 M03", 1)
}

func TestV111MixedBatch(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := fiveSource(t, d)
		a := source{"A.nc", []byte(ambiguousThird(base)), d}
		for _, other := range []string{"ASCII", "UTF8🔧"} {
			b := source{"B.nc", []byte(strings.Replace(base, "FACE A", other, 1)), d}
			for _, reverse := range []bool{false, true} {
				for _, merge := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/reverse=%t/merge=%t", d, other, reverse, merge), func(t *testing.T) {
						files, ai, bi := []source{a, b}, 2, 5
						if reverse {
							files, ai, bi = []source{b, a}, 7, 0
						}
						m := loadSources(t, files...)
						var detail, review memoryEdit
						if err := m.showDetail(ai, fixture936, &detail); err != nil {
							t.Fatal(err)
						}
						if operationText(m.rows[ai].card, fixture936) != "没" || !strings.Contains(detail.value(), "(没) G54 S1350 M03") {
							t.Fatal(detail.value())
						}
						if merge && other != "ASCII" {
							in, err := m.selection("40", func(i int) bool { return i == ai || i == bi })
							if err != nil {
								t.Fatal(err)
							}
							dir := t.TempDir()
							if _, err := nc.Prepare(dir, in, nc.Options{ProgramNumber: 4200, Merge: true}); err == nil || !strings.Contains(err.Error(), "编码不一致") {
								t.Fatal(err)
							}
							emptyDir(t, dir)
							return
						}
						plan, _ := prepareRows(t, &m, merge, false, ai, bi)
						if merge && plan.OutputEncoding(plan.Outputs()[0].Name) != "GBK" {
							t.Fatal("merged encoding depends on order")
						}
						ticket, err := showReview(plan, fixture936, &review)
						if err != nil {
							t.Fatal(err)
						}
						text := review.value()
						for _, want := range []string{"(OP: 没)", "(没) G54 S1350 M03", "G00 X4 Y4", "G43 H01 Z25", "(OP: " + other + ")", "S1200 M03", "G00 X0 Y0"} {
							if !strings.Contains(text, want) {
								t.Fatal(want, text)
							}
						}
						if strings.Contains(text, "û") || (strings.Index(text, "S1200 M03") < strings.Index(text, "S1350 M03")) != reverse {
							t.Fatal(text)
						}
						data := verifyWrite(t, plan, ticket, text, false)
						for _, want := range []string{"(OP: " + gbkMe + ")", "(" + gbkMe + ") G54 S1350 M03", "G00 X4 Y4", "(OP: " + other + ")", "S1200 M03"} {
							if !strings.Contains(data, want) {
								t.Fatal(want, data)
							}
						}
					})
				}
			}
		}
	}
}

func TestV111OriginalTailAndRetraction(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		first, _, _ := strings.Cut(fiveSource(t, d), "N20T2")
		first = strings.Replace(first, "S1200 M03", "("+gbkTest+") S1200 M03", 1)
		cancel := "G80 G40"
		if d == nc.Mitsubishi {
			cancel = "G40 G80"
		}
		for _, existing := range []bool{false, true} {
			code := "G00 Z25"
			if existing {
				code = "G90 G00 Z40"
			}
			raw := code + " (" + gbkMe + ")"
			src := strings.Replace(first, "G49 M09\nG00 Z25\nM05\n", "G49 M09\n"+raw+"\nM05\n", 1)
			if existing {
				src = first + cancel + "\n" + raw + "\nG49\nM09\nM05\n"
			}
			src += "M30\n%\n"
			for _, merge := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/tail=%t/merge=%t", d, existing, merge), func(t *testing.T) {
					m := loadSources(t, source{"tail.nc", []byte(src), d})
					plan, _ := prepareRows(t, &m, merge, false, 0)
					var review memoryEdit
					ticket, err := showReview(plan, fixture936, &review)
					if err != nil {
						t.Fatal(err)
					}
					text := review.value()
					if strings.Contains(text, "沿用原文") != existing || !existing && !strings.Contains(text, "可能重复") ||
						strings.Contains(text, "û") || !strings.Contains(text, code+" (没)") || !strings.Contains(text, "(测试) S1200 M03") {
						t.Fatal(text)
					}
					data := verifyWrite(t, plan, ticket, text, false)
					if strings.Count(data, raw+"\n") != 1 || strings.Count(data, "G90 G00 Z40") != 1 {
						t.Fatal(data)
					}
				})
			}
		}
	}
}

func TestV111OperationEncoding(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := fiveSource(t, d)
		for _, tc := range []struct{ label, evidence, op, want string }{
			{"ascii", "SLOT B", "", "未命名"},
			{"gbk", gbkTest, "", "未命名"},
			{"blank", gbkTest, " (OP:  )", "未命名"},
			{"real-gbk", gbkTest, " (OP: " + gbkMe + ")", "没"},
			{"real-utf8", "SLOT B", " (OP: 工序🔧)", "工序🔧"},
			{"comment", gbkTest, " (" + gbkTest + ")", "测试"},
		} {
			t.Run(string(d)+"/"+tc.label, func(t *testing.T) {
				src := strings.Replace(base, "SLOT B", tc.evidence, 1)
				src = strings.Replace(src, " (OP: DRILL D)", tc.op, 1)
				m := loadSources(t, source{"card.nc", []byte(src), d})
				c := m.rows[3].card
				calls := 0
				convert := func(src []byte, dst []uint16) int { calls++; return fixture936(src, dst) }
				if got := operationText(c, convert); got != tc.want {
					t.Fatal(got, tc.want, c)
				}
				if c.Encoding != m.programs[0].Encoding() || tc.want == "未命名" && (c.OperationEncoding != "UTF-8" || calls != 0) ||
					tc.want != "未命名" && c.OperationEncoding != c.Encoding {
					t.Fatal("wrong operation origin", c, calls)
				}
			})
		}
	}
}

func TestV111ConfirmedTextAndBytes(t *testing.T) {
	for _, which := range []string{"adjacent", "same-line", "third-only", "third-CRLF"} {
		t.Run(which, func(t *testing.T) {
			var plan *nc.Preview
			var rawLine, want string
			if strings.HasPrefix(which, "third") {
				src := ambiguousThird(fiveSource(t, nc.Fanuc))
				if which == "third-CRLF" {
					src = strings.ReplaceAll(src, "\n", "\r\n")
				}
				m := loadSources(t, source{"solo.nc", []byte(src), nc.Fanuc})
				plan, _ = prepareRows(t, &m, false, false, 2)
				rawLine, want = "("+gbkMe+") G54 S1350 M03", "(没) G54 S1350 M03"
			} else {
				_, plan = adjacentGBKModel(t, which == "same-line")
				rawLine, want = gbkMe+") S1200 M03", "没) S1200 M03"
			}
			summary, _ := plan.Review()
			if utf8.ValidString(summary) != strings.HasPrefix(which, "third") {
				t.Fatal("unexpected byte fixture")
			}
			var review memoryEdit
			ticket, err := showReview(plan, fixture936, &review)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(review.value(), want) || strings.Contains(review.value(), "û") {
				t.Fatal(review.value())
			}
			data := verifyWrite(t, plan, ticket, review.value(), false)
			if !strings.Contains(data, rawLine) || !strings.Contains(summary, rawLine) {
				t.Fatal("missing original bytes")
			}
		})
	}
}

func TestV111BatchFailureAndUnselectedControl(t *testing.T) {
	base := fiveSource(t, nc.Fanuc)
	bad := strings.Replace(base, "SLOT B", gbkTest, 1)
	bad = strings.Replace(bad, "Y16", "(中) Y16", 1)
	for _, merge := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			files := []source{{"good.nc", []byte(base), nc.Fanuc}, {"bad.nc", []byte(bad), nc.Fanuc}}
			if reverse {
				slices.Reverse(files)
			}
			m := loadSources(t, files...)
			badIndex := 7
			if reverse {
				badIndex = 2
			}
			plan, dir := prepareRows(t, &m, merge, true, 0, 5, badIndex)
			var edit memoryEdit
			ticket, err := showReview(plan, fixture936, &edit)
			requireBlockedDisplay(t, ticket, err, &edit, dir, "bad.nc", "段03", "L36", "CP936")
			// An unselected broken comment must not stop the remaining tools.
			ok, _ := prepareRows(t, &m, merge, true, 0, 5)
			ticket, err = showReview(ok, fixture936, &edit)
			if err != nil {
				t.Fatal(err)
			}
			data := verifyWrite(t, ok, ticket, edit.value(), false)
			if strings.Contains(data, "(中)") || strings.Count(data, "S1200 M03") != 2 {
				t.Fatal(data)
			}
		}
	}
}
