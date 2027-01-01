//go:build windows && amd64

package main

import (
	"nc-segmenter/nc"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// On Windows also exercise the real CP936 API and a hidden Unicode EDIT.
func TestV109WindowsReview(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	const style = 0x80000000 | 0x800 | 0x80 | 0x40 | 4 // popup, read-only multiline EDIT
	h, _, err := create.Call(0, uintptr(unsafe.Pointer(u("EDIT"))), 0, style,
		0, 0, 600, 400, 0, 0, instance, 0)
	if h == 0 {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	for _, comment := range []string{gbkTest, gbkTest + "\x00B"} {
		m, p, _ := displaySample(t, comment)
		detailErr := m.showDetail(0, windows936, winEdit(h))
		detail := read(h)
		_, reviewErr := showReview(p, windows936, winEdit(h))
		if comment == gbkTest {
			const want = "(测试) S1200 M03"
			if detailErr != nil || reviewErr != nil || !strings.Contains(detail, want) || !strings.Contains(read(h), want) {
				t.Fatal(detailErr, reviewErr, detail, read(h))
			}
		} else if detailErr == nil || reviewErr == nil {
			t.Fatal("NUL accepted", detailErr, reviewErr)
		}
	}
}

// Run the same paths with the native code page instead of the fixture
// vocabulary. This test can only be executed on Windows.
func TestV111WindowsSourceEncoding(t *testing.T) {
	for _, d := range []nc.Dialect{nc.Fanuc, nc.Mitsubishi} {
		base := strings.Replace(fiveSource(t, d), "S1200 M03", "("+gbkTest+") S1200 M03", 1)
		base = strings.Replace(base, "G49 M09\nG00 Z25", "G49 M09\nG00 X12.5 Z25", 1)
		for _, stop := range []bool{false, true} {
			m := loadSources(t, source{"连续.nc", []byte(base), d})
			plan, _ := prepareRows(t, &m, true, stop, 0, 1)
			var edit memoryEdit
			if _, err := showReview(plan, windows936, &edit); err != nil || !strings.Contains(edit.value(), "段02") || !strings.Contains(edit.value(), "(测试) S1200 M03") {
				t.Fatal(err, edit.text)
			}
		}
		src := strings.Replace(base, "G41 D02 X8", "(中) G41 D02 X8", 1)
		m := loadSources(t, source{"mixed.nc", []byte(src), d})
		plan, dir := prepareRows(t, &m, false, false, 1)
		var edit memoryEdit
		ticket, err := showReview(plan, windows936, &edit)
		requireBlockedDisplay(t, ticket, err, &edit, dir, "CP936", "段02", "L24")
		src = strings.Replace(base, "S1200 M03", "\x81S1200 M03", 1)
		m = loadSources(t, source{"address.nc", []byte(src), d})
		plan, _ = prepareRows(t, &m, false, false, 0)
		if _, err := showReview(plan, windows936, &edit); err != nil || !strings.Contains(edit.value(), "(测试) [0x81]S1200 M03") {
			t.Fatal(err, edit.text)
		}
	}
}
