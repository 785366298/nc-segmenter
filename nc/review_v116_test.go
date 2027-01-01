package nc

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func plan02(t *testing.T, dir, src string, n int, opt Options) *Preview {
	t.Helper()
	p := slotProgram(t, n, src)
	plan := prep(t, dir, []Selection{{&p, []int{2}}}, opt)
	if out := plan.Outputs(); len(out) != 1 || !strings.Contains(out[0].Content, p.Original(2)) {
		t.Fatal("selected bytes changed")
	}
	return plan
}

func reviewOK(t *testing.T, p *Preview, display bool) (string, Ticket) {
	t.Helper()
	var text string
	var k Ticket
	if display {
		var err error
		k, err = p.ReviewForDisplay(checkRawLine, func(s string) error { text = s; return nil })
		if err != nil {
			t.Fatal(err)
		}
	} else {
		text, k = p.Review()
	}
	if k == (Ticket{}) || text == "" {
		t.Fatal("missing review or ticket")
	}
	return text, k
}

// Check the actual files, then free both names so O_EXCL can't mask a replay.
func verifyCommit(t *testing.T, dir string, k Ticket, want Output, shown, raw string) {
	t.Helper()
	if paths, err := k.Write(false, true); err == nil || len(paths) != 0 {
		t.Fatal("write without final confirmation", paths, err)
	}
	requireNoWrites(t, dir)
	paths, err := k.Write(true, false)
	if err != nil || len(paths) != 2 || paths[0] != filepath.Join(dir, "刀序通_确认.json") || paths[1] != filepath.Join(dir, want.Name) {
		t.Fatal(paths, err)
	}
	body, err := os.ReadFile(paths[1])
	if err != nil || string(body) != want.Content {
		t.Fatal("wrong NC bytes", err)
	}
	var record struct {
		Version, Review string
		Base            []byte            `json:"review_base64"`
		Hashes          map[string]string `json:"sha256"`
		Confirmed       bool              `json:"preview_confirmed"`
		Risk            bool              `json:"risk_accepted"`
	}
	data, err := os.ReadFile(paths[0])
	if err != nil || json.Unmarshal(data, &record) != nil || record.Version != Version || !record.Confirmed || record.Risk ||
		record.Review != shown || len(record.Hashes) != 1 || record.Hashes[want.Name] != fmt.Sprintf("%x", sha256.Sum256(body)) ||
		(shown == raw && record.Base != nil) || (shown != raw && string(record.Base) != raw) {
		t.Fatal("record does not match the reviewed plan", err, string(data))
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	requireNoWrites(t, dir, k)
}

func TestV116ReplacePreview(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		next := replaceOnce(t, replaceOnce(t, src, "S900 M3", "S1900 M3"), "D02 X8", "D02 X18")
		for _, copyFirst := range []bool{true, false} {
			for _, tc := range []struct {
				name                      string
				display, failDisplay, nul bool
			}{
				{"raw-new", false, false, false},
				{"display-new", true, false, false},
				{"raw-fail", false, true, false},
				{"display-fail", true, true, false},
				{"raw-NUL", false, false, true},
				{"display-NUL", true, true, true},
			} {
				t.Run(fmt.Sprintf("copy=%t/%s", copyFirst, tc.name), func(t *testing.T) {
					dir := t.TempDir()
					a := plan02(t, dir, src, n, opt)
					if copyFirst {
						slot := *a
						a = &slot
					}
					shown, old := reviewOK(t, a, tc.display)
					replacement := next
					if tc.nul {
						replacement = replaceOnce(t, next, "D02 X18", "D02 X18 (P\x00Q)")
					}
					b := plan02(t, dir, replacement, n, opt)
					want := b.Outputs()[0]
					if !strings.Contains(shown, "S900 M3") || a.Outputs()[0].Name != want.Name ||
						!strings.Contains(want.Content, "D02 X18") || b.Risky() != tc.nul {
						t.Fatal("unexpected replacement fixture")
					}
					*a = *b
					if tc.failDisplay {
						failLine24(t, a, dir, tc.nul)
					}
					requireNoWrites(t, dir, old)
					if tc.nul {
						_, raw := a.Review()
						if raw != (Ticket{}) {
							t.Fatal("NUL authorized")
						}
						requireNoWrites(t, dir, old, raw)
						return
					}
					text, fresh := reviewOK(t, a, tc.failDisplay || tc.display)
					if !strings.Contains(text, "S1900 M3") {
						t.Fatal(text)
					}
					requireNoWrites(t, dir, old)
					verifyCommit(t, dir, fresh, want, text, text)
				})
			}
		}
	})
}

func failLine24(t *testing.T, p *Preview, dir string, nul bool) {
	t.Helper()
	fault := errors.New("synthetic decoder error")
	failed, err := p.ReviewForDisplay(func(s, _ string) (string, error) {
		if s == "G41 D02 X18" {
			return "", fault
		}
		return s, nil
	}, func(string) error {
		t.Fatal("failed preflight reached display")
		return nil
	})
	_, raw := p.Review()
	if err == nil || !strings.Contains(err.Error(), "L24") || failed != (Ticket{}) || raw != (Ticket{}) ||
		(nul && !strings.Contains(err.Error(), "NUL")) || (!nul && !errors.Is(err, fault)) {
		t.Fatal("expected L24 error and no tickets", err)
	}
	requireNoWrites(t, dir, failed, raw)
}

func TestV116SameSummary(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		for _, display := range []bool{false, true} {
			for _, sameBytes := range []bool{false, true} {
				t.Run(fmt.Sprintf("display=%t/sameBytes=%t", display, sameBytes), func(t *testing.T) {
					dir := t.TempDir()
					a := plan02(t, dir, src, n, opt)
					text, old := reviewOK(t, a, display)
					before := a.Outputs()[0]
					next := src
					if !sameBytes {
						next = replaceOnce(t, src, "D02 X8", "D02 X18") // outside the summary
					}
					b := plan02(t, dir, next, n, opt)
					*a = *b
					requireNoWrites(t, dir, old)
					shown, fresh := reviewOK(t, a, display)
					want := b.Outputs()[0]
					if shown != text || (before == want) != sameBytes {
						t.Fatal("expected identical summaries")
					}
					requireNoWrites(t, dir, old)
					verifyCommit(t, dir, fresh, want, shown, shown)
				})
			}
		}
	})
}

func TestV116SharedPreviewState(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := replaceOnce(t, sample(t, string(d)+"_five"), "D02 X8", "D02 X18")
		dir := t.TempDir()
		a := plan02(t, dir, src, n, opt)
		alias := *a
		_, raw := reviewOK(t, &alias, false)
		_, first := reviewOK(t, a, true)
		requireNoWrites(t, dir, raw)
		saved := *a
		failLine24(t, &alias, dir, false)
		_, retry := saved.Review()
		if retry != (Ticket{}) {
			t.Fatal("copy bypassed display verification")
		}
		requireNoWrites(t, dir, first, raw, retry)
		text, fresh := reviewOK(t, &saved, true)
		requireNoWrites(t, dir, first, raw)
		verifyCommit(t, dir, fresh, a.Outputs()[0], text, text)
		if k, err := a.ReviewForDisplay(checkRawLine, func(string) error { return nil }); k != (Ticket{}) || err == nil {
			t.Fatal("submitted plan issued another display ticket")
		}
		requireNoWrites(t, dir, first, raw)
	})
}

func TestV116RawReplayAcrossCopies(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		dir := t.TempDir()
		a := plan02(t, dir, sample(t, string(d)+"_five"), n, opt)
		slot := *a
		text, ticket := reviewOK(t, &slot, false)
		_, other := reviewOK(t, a, false)
		verifyCommit(t, dir, ticket, a.Outputs()[0], text, text)
		_, retry := a.Review()
		if retry != (Ticket{}) {
			t.Fatal("copy reissued a ticket after submission")
		}
		requireNoWrites(t, dir, other, retry)
	})
}

func TestV116ReplaceDuringDisplay(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		const gbk = "\xb2\xe2\xca\xd4"
		src := sample(t, string(d)+"_five")
		next := replaceOnce(t, replaceOnce(t, src, "SLOT B", gbk), "S900 M3", "S1900 M3")
		for _, phase := range []string{"decode", "show"} {
			t.Run(phase, func(t *testing.T) {
				dir := t.TempDir()
				a, b := plan02(t, dir, src, n, opt), plan02(t, dir, next, n, opt)
				_, old := reviewOK(t, a, false)
				changed := false
				failed, err := a.ReviewForDisplay(func(s, enc string) (string, error) {
					if enc != "" {
						t.Fatal("switched source during preflight")
					}
					if phase == "decode" && s == "G41 D02 X8" {
						*a = *b
						changed = true
					}
					return s, nil
				}, func(s string) error {
					if phase != "show" || !strings.Contains(s, "S900 M3") {
						t.Fatal("displayed a replaced plan")
					}
					*a = *b
					changed = true
					return nil
				})
				if !changed || err == nil || failed != (Ticket{}) {
					t.Fatal("replaced preview issued a ticket", err)
				}
				requireNoWrites(t, dir, old, failed)
				base, raw := reviewOK(t, a, false)
				var shown string
				k, err := a.ReviewForDisplay(func(s, _ string) (string, error) {
					return strings.ReplaceAll(s, gbk, "测试"), nil
				}, func(s string) error { shown = s; return nil })
				if err != nil || !strings.Contains(shown, "S1900 M3") || !strings.Contains(shown, "测试") ||
					shown != strings.ReplaceAll(base, gbk, "测试") {
					t.Fatal("wrong replacement review", shown, err)
				}
				requireNoWrites(t, dir, old, failed, raw)
				verifyCommit(t, dir, k, b.Outputs()[0], shown, base)
			})
		}
	})
}

func TestV116ReassignPointer(t *testing.T) {
	snapshotCases(t, func(t *testing.T, d Dialect, n int, opt Options) {
		src := sample(t, string(d)+"_five")
		for _, display := range []bool{false, true} {
			dir := t.TempDir()
			a := plan02(t, dir, src, n, opt)
			want := a.Outputs()[0]
			text, ticket := reviewOK(t, a, display)
			b := plan02(t, dir, replaceOnce(t, src, "D02 X8", "D02 X18"), n, opt)
			a = b
			if display {
				failLine24(t, a, dir, false)
			}
			verifyCommit(t, dir, ticket, want, text, text)
		}
	})
}
