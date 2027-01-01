package nc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

const testGBK = "\xb2\xe2\xca\xd4"

var errStrictGBK = errors.New("strict fixture decoder")

// Only the GBK pairs used by these samples are mapped. Neither policy calls
// the library's structural check. Both can return nonempty text on bad input.
func fixtureDecoder(strict bool) TextDecoder {
	return func(raw, enc string) (string, error) {
		if enc != "GBK" {
			return raw, nil
		}
		s := strings.ReplaceAll(raw, testGBK, "测试")
		s = strings.ReplaceAll(s, "\x81S", "丼")
		if strict && !utf8.ValidString(s) {
			return "partial", errStrictGBK
		}
		s = strings.ReplaceAll(s, "\xff", "?")
		return strings.ToValidUTF8(s, "\uFFFD"), nil
	}
}

type badGBKLine struct {
	name, line  string
	segment, at int
}

func TestV118InvalidGBK(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		for _, tc := range []badGBKLine{
			{"ff", "G41 D02 X8 (\xff)", 2, 24},
			{"orphan", "G41 D02 X8 (\x81)", 2, 24},
			{"summary", "G55 S900 M3 (\x81\x7f)", 2, 19},
			{"segment-end", "M05 ;\x81", 2, 29},
			{"file-end", "% ;\xfe", 5, 65},
		} {
			lines := strings.Split(src, "\n")
			lines[tc.at-1] = tc.line
			if tc.at == 65 {
				lines = lines[:65] // no final newline
			}
			p := slotProgram(t, n, strings.Join(lines, "\n"))
			if p.Encoding() != "GBK" || !strings.Contains(p.Original(tc.segment), tc.line) {
				t.Fatal("wrong source bytes or segment", tc.name)
			}
			for _, strict := range []bool{false, true} {
				for _, defaults := range []bool{false, true} {
					name := fmt.Sprintf("%s/strict=%t/defaults=%t", tc.name, strict, defaults)
					t.Run(name, func(t *testing.T) {
						tc.check(t, &p, n, opt, strict, defaults)
					})
				}
			}
		}
	})
}

func (tc badGBKLine) check(t *testing.T, p *Program, n int, opt Options, strict, defaults bool) {
	t.Helper()
	decode := fixtureDecoder(strict)
	sel := Selection{Program: p}
	if defaults {
		// No prior detail or raw Review on this plan.
		for _, c := range p.Cards() {
			if !c.Red() {
				sel.Numbers = append(sel.Numbers, c.Number)
			}
		}
		if len(sel.Numbers) != 5 {
			t.Fatal("expected five default selections", sel.Numbers)
		}
	} else {
		sel.Numbers = []int{tc.segment}
	}
	dir := t.TempDir()
	plan := prep(t, dir, []Selection{sel}, opt)
	if plan.Risky() {
		t.Fatal("expected an ordinary plan")
	}
	location := fmt.Sprintf("same.nc  段%02d  L%d  ", tc.segment, tc.at)
	if !defaults {
		summary, raw := plan.Review()
		if raw != (Ticket{}) || strings.Contains(summary, tc.line) != (tc.at == 19) {
			t.Fatal("unexpected raw ticket or summary", summary)
		}
		requireNoWrites(t, dir, raw)
		detail, err := p.DisplaySegment(tc.segment, decode)
		if detail != "" {
			t.Fatalf("returned partial detail %q", detail)
		}
		requireGBKError(t, err, n, location, strict)
	}
	failed, err := plan.ReviewForDisplay(decode, unexpectedDisplay(t))
	requireGBKError(t, err, max(n, 1), location, strict)
	_, retry := plan.Review()
	if failed != (Ticket{}) || retry != (Ticket{}) {
		t.Fatal("invalid source authorized")
	}
	requireNoWrites(t, dir, failed, retry)
}

func requireGBKError(t *testing.T, err error, n int, location string, strict bool) {
	t.Helper()
	if n > 0 {
		location = fmt.Sprintf("文件 %02d  %s", n, location)
	}
	if err == nil || !strings.HasPrefix(err.Error(), location) || errors.Is(err, errStrictGBK) != strict ||
		(!strict && !strings.Contains(err.Error(), "GBK（CP936）")) {
		t.Fatal("expected source and decoding error", location, err)
	}
}

func unexpectedDisplay(t *testing.T) func(string) error {
	return func(string) error {
		t.Fatal("invalid input reached the display")
		return nil
	}
}

func TestV118ValidEncodings(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, "choose_gbk")
		opt.ProgramNumber = 5123 // retain the sample's original O number
		for _, tc := range []struct{ raw, shown, enc string }{
			{testGBK, "测试", "GBK"},
			{"测试🔧", "测试🔧", "UTF-8"},
			{"TEST", "TEST", ""},
		} {
			data := replaceOnce(t, src, testGBK, tc.raw)
			p, err := DefaultConfig().AnalyzeFile(n, "choose_gbk.nc", []byte(data), d, "40")
			if err != nil || p.Encoding() != tc.enc || p.Original(1) != data {
				t.Fatal("unexpected source", err)
			}
			for _, strict := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/strict=%t", tc.shown, strict), func(t *testing.T) {
					decode := fixtureDecoder(strict)
					detail, err := p.DisplaySegment(1, decode)
					if err != nil || detail != strings.ReplaceAll(data, tc.raw, tc.shown) {
						t.Fatal("wrong detail", detail, err)
					}
					dir := t.TempDir()
					plan := prep(t, dir, []Selection{selectAll(p)}, opt)
					raw, old := plan.Review()
					out := plan.Outputs()[0]
					if old == (Ticket{}) || plan.Risky() || !strings.Contains(raw, tc.raw+" T9 M6") ||
						!strings.HasPrefix(out.Content, strings.TrimSuffix(data, "M30\r\n%")) ||
						!strings.HasSuffix(out.Content, "M30\r\n%") {
						t.Fatal("source missing or blocked", raw)
					}
					var shown string
					k, err := plan.ReviewForDisplay(decode, func(s string) error { shown = s; return nil })
					if err != nil || shown != strings.ReplaceAll(raw, tc.raw, tc.shown) {
						t.Fatal("wrong display", shown, err)
					}
					requireNoWrites(t, dir, old)
					verifyCommit(t, dir, k, out, shown, raw)
				})
			}
		}
	})
}

// An unshown L24 can change without changing the summary. A valid ticket
// from the previous plan must not authorize the replacement.
func TestV118InvalidPlanReplacement(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		bad := replaceOnce(t, src, "D02 X8", "D02 X8 (\xff)")
		for _, display := range []bool{false, true} {
			t.Run(fmt.Sprintf("display=%t", display), func(t *testing.T) {
				dir := t.TempDir()
				slot := plan02(t, dir, src, n, opt)
				shown, old := reviewOK(t, slot, display)
				*slot = *plan02(t, dir, bad, n, opt)
				summary, raw := slot.Review()
				if summary != shown || raw != (Ticket{}) {
					t.Fatal("expected identical summary and no new ticket")
				}
				failed, err := slot.ReviewForDisplay(fixtureDecoder(false), unexpectedDisplay(t))
				requireGBKError(t, err, max(n, 1), "same.nc  段02  L24  ", false)
				requireNoWrites(t, dir, old, raw, failed)
			})
		}
	})
}

func TestV118AddressChecks(t *testing.T) {
	const raw, marked = "G55 \x81S900 M3", "G55 [0x81]S900 M3"
	fault := errors.New("marked address conversion failed")
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		for _, tc := range []struct {
			name, suffix, reason  string
			rawCalls, markedCalls int
		}{
			{"invalid", " (\xff)", "GBK（CP936）", 1, 0},
			{"nul", " (\x00)", "含 NUL", 0, 0},
			{"second-decode", "", fault.Error(), 1, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p := slotProgram(t, n, replaceOnce(t, src, "G55 S900 M3", raw+tc.suffix))
				dir := t.TempDir()
				plan := prep(t, dir, []Selection{{&p, []int{2}}}, opt)
				_, original := plan.Review()
				if !plan.Risky() || (original != (Ticket{})) != (tc.suffix == "") {
					t.Fatal("unexpected address risk or raw ticket")
				}
				var old Ticket
				if tc.suffix == "" {
					var shown string
					var err error
					old, err = plan.ReviewForDisplay(fixtureDecoder(false), func(s string) error { shown = s; return nil })
					if err != nil || old == (Ticket{}) || !strings.Contains(shown, marked) {
						t.Fatal("missing address in display", shown, err)
					}
				}
				rawCalls, markedCalls := 0, 0
				decode := func(s, enc string) (string, error) {
					if s == raw+tc.suffix {
						rawCalls++
					}
					if s == marked+tc.suffix {
						markedCalls++
						return s, fault
					}
					return fixtureDecoder(false)(s, enc)
				}
				check := func(err error) {
					t.Helper()
					if err == nil || !strings.Contains(err.Error(), "same.nc  段02  L19  "+tc.reason) ||
						errors.Is(err, fault) != (tc.markedCalls == 1) || rawCalls != tc.rawCalls || markedCalls != tc.markedCalls {
						t.Fatal("wrong address check", rawCalls, markedCalls, err)
					}
					rawCalls, markedCalls = 0, 0
				}
				detail, err := p.DisplaySegment(2, decode)
				check(err)
				if detail != "" {
					t.Fatal("partial address detail", detail)
				}
				failed, err := plan.ReviewForDisplay(decode, unexpectedDisplay(t))
				check(err)
				_, retry := plan.Review()
				if failed != (Ticket{}) || retry != (Ticket{}) {
					t.Fatal("failed conversion authorized")
				}
				requireNoWrites(t, dir, original, old, failed, retry)
			})
		}
	})
}
