package nc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestV117DetailReplacement(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		lines := strings.Split(src, "\n")[16:29]
		original := slotProgram(t, n, src)
		other := strings.NewReplacer("SLOT B", "OTHER", "S900 M3", "S1900 M3", "D02 X8", "D02 X18").Replace(src)
		b := slotProgram(t, n, other)
		first, _, _ := strings.Cut(src, "N20T2")
		short := slotProgram(t, n, first+"M30\n%\n")
		if len(short.Cards()) != 1 || !strings.Contains(b.Original(2), "S1900 M3") || !strings.Contains(b.Original(2), "D02 X18") {
			t.Fatal("unexpected replacement fixture")
		}
		t.Run("control", func(t *testing.T) {
			checkDetailReplacement(t, original, lines, opt, 0, nil, false)
		})
		for _, tc := range []struct {
			name        string
			next        *Program
			pointerOnly bool
		}{
			{"pointer", &b, true},
			{"value", &b, false},
			{"short", &short, false},
			{"zero", &Program{}, false},
		} {
			for _, at := range []int{17, 23, 29} {
				t.Run(fmt.Sprintf("%s/L%d", tc.name, at), func(t *testing.T) {
					checkDetailReplacement(t, original, lines, opt, at, tc.next, tc.pointerOnly)
				})
			}
		}
	})
}

func checkDetailReplacement(t *testing.T, slot Program, lines []string, opt Options, at int, b *Program, pointerOnly bool) {
	t.Helper()
	a := &slot
	want := strings.Join(lines, "\n") + "\n"
	dir := t.TempDir()
	plan := prep(t, dir, []Selection{{a, []int{2}}}, opt)
	output := plan.Outputs()[0]
	if a.Original(2) != want || !strings.Contains(output.Content, want) {
		t.Fatal("prepared bytes differ from original L17–29")
	}
	calls := 0
	got, err := a.DisplaySegment(2, func(raw, enc string) (string, error) {
		if calls >= len(lines) || raw != lines[calls] || enc != "" {
			t.Fatalf("L%d: unexpected decoder input %q (%s)", 17+calls, raw, enc)
		}
		if 17+calls == at {
			if pointerOnly {
				a = b
			} else {
				*a = *b
			}
		}
		calls++
		return raw, nil
	})
	if err != nil || got != want || calls != len(lines) {
		t.Fatalf("detail after %d calls: %q, %v", calls, got, err)
	}
	// The next read must see the caller's assignment, even if segment 02 is gone.
	next := want
	if b != nil {
		next = b.Original(2)
	}
	if pointerOnly && (a != b || slot.Original(2) != want) {
		t.Fatal("pointer assignment changed the original")
	}
	if again, err := a.DisplaySegment(2, checkRawLine); again != next || (err != nil) != (next == "") {
		t.Fatal("unexpected second read", again, err)
	}
	requireNoWrites(t, dir)
	shown, k := reviewOK(t, plan, true)
	if !strings.Contains(shown, "SLOT B") || !strings.Contains(shown, "S900 M3") || strings.Contains(shown, "S1900 M3") {
		t.Fatal("wrong plan displayed", shown)
	}
	verifyCommit(t, dir, k, output, shown, shown)
}

func TestV117NestedDetailEncoding(t *testing.T) {
	const gbk = "\xb2\xe2\xca\xd4"
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		t.Run(string(d), func(t *testing.T) {
			src := sample(t, string(d)+"_five")
			crlf := strings.ReplaceAll(src, "\n", "\r\n")
			a := analyze(t, "first", replaceOnce(t, crlf, "D02 X8", "D02 X8 ("+gbk+")"), d)
			b := analyze(t, "second", replaceOnce(t, src, "SLOT B", "另一份"), d)
			original := a.Original(2)
			changed := false
			got, err := a.DisplaySegment(2, func(raw, enc string) (string, error) {
				if enc != "GBK" {
					t.Fatal("outer call switched encoding", enc)
				}
				if !changed {
					*a = *b
					changed = true
					inner, err := a.DisplaySegment(2, func(line, encoding string) (string, error) {
						if encoding != "UTF-8" {
							t.Fatal("nested call kept old encoding", encoding)
						}
						return line, nil
					})
					if err != nil || inner != b.Original(2) {
						t.Fatal("wrong nested detail", inner, err)
					}
				}
				return strings.ReplaceAll(raw, gbk, "测试"), nil
			})
			if !changed || err != nil || got != strings.ReplaceAll(original, gbk, "测试") || !strings.Contains(got, "D02 X8 (测试)\r\n") {
				t.Fatal("wrong outer detail", got, err)
			}
		})
	}
}

func TestV117DetailErrors(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		b, err := DefaultConfig().AnalyzeFile(88, "other.nc", []byte(src), d, "40")
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, line24, reason  string
			swapAt, failAt, calls int
		}{
			{"decoder", "", "synthetic decoder failure", 17, 24, 8},
			{"last", "", "synthetic decoder failure", 29, 29, 13},
			{"nul", nulLine, "含 NUL", 23, 24, 7},
			{"gbk", "G41 D02 X8 (\xff)", "GBK（CP936）", 17, 24, 8},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// Inject a decoder error on valid input or let the original
				// bytes fail the NUL/GBK checks without help from the caller.
				input := src
				var fault error
				if tc.line24 == "" {
					fault = errors.New(tc.reason)
				} else {
					input = replaceOnce(t, src, "G41 D02 X8", tc.line24)
				}
				a := slotProgram(t, n, input)
				label := "same.nc"
				if n > 0 {
					label = fmt.Sprintf("文件 %02d  same.nc", n)
				}
				dir := t.TempDir()
				plan := prep(t, dir, []Selection{{&a, []int{2}}}, opt)
				calls := 0
				decode := func(raw, enc string) (string, error) {
					line := 17 + calls
					calls++
					if line == tc.failAt && fault != nil {
						return raw, fault
					}
					return checkRawLine(raw, enc)
				}
				got, err := a.DisplaySegment(2, func(raw, enc string) (string, error) {
					if 17+calls == tc.swapAt {
						a = *b
					}
					return decode(raw, enc)
				})
				prefix := fmt.Sprintf("%s  段02  L%d  %s", label, tc.failAt, tc.reason)
				if got != "" || calls != tc.calls || a.Name() != b.Name() || err == nil || !strings.HasPrefix(err.Error(), prefix) ||
					(fault != nil && !errors.Is(err, fault)) {
					t.Fatal("expected original source error", prefix, got, calls, err)
				}
				_, raw := plan.Review()
				if (raw != (Ticket{})) != (fault != nil) {
					t.Fatal("unexpected raw authorization")
				}
				calls = 0
				failed, err := plan.ReviewForDisplay(decode, func(string) error {
					t.Fatal("failed preflight reached display")
					return nil
				})
				_, retry := plan.Review()
				prefix = fmt.Sprintf("文件 %02d  same.nc  段02  L%d  %s", max(n, 1), tc.failAt, tc.reason)
				if err == nil || !strings.HasPrefix(err.Error(), prefix) || calls != tc.calls || failed != (Ticket{}) || retry != (Ticket{}) {
					t.Fatal("preflight failed to block original", calls, err)
				}
				requireNoWrites(t, dir, raw, failed, retry)
			})
		}
	})
}

func TestV117DetailInvalidInput(t *testing.T) {
	p := analyze(t, "five", sample(t, "fanuc_five"), Fanuc)
	decode := func(raw, enc string) (string, error) {
		t.Fatal("invalid request reached decoder")
		return raw, nil
	}
	for _, tc := range []struct {
		p      *Program
		n      int
		decode TextDecoder
	}{
		{nil, 2, decode}, {&Program{}, 2, decode}, {p, 0, decode}, {p, 6, decode}, {p, 2, nil},
	} {
		if got, err := tc.p.DisplaySegment(tc.n, tc.decode); got != "" || err == nil {
			t.Fatal("invalid request accepted", tc.n, got, err)
		}
	}
}
