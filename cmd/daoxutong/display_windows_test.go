//go:build windows && amd64

package main

import (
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
