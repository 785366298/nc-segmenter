package main

import "testing"

func TestRejectTruncatedOrFakePE(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("MZ"), make([]byte, 64), make([]byte, 68)} {
		if len(b) >= 64 {
			copy(b, "MZ")
			b[60] = 64
			copy(b[64:], "PE\x00\x00")
		}
		if _, err := check(b); err == nil {
			t.Fatal("false positive")
		}
	}
}
