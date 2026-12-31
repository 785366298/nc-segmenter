package nc

import (
	"strings"
	"testing"
)

func TestV110EncodingIsSelectedFromCompleteProgram(t *testing.T) {
	gbk := "%\nO1\nT1M6\n(" + "\xb2\xe2\xca\xd4" + ")\n(" + "\xc3\xbb" + ") S1200 M03\nG01 X1\nM30\n%\n"
	for _, tc := range []struct {
		name, data, want string
	}{
		{"gbk-adjacent", gbk, "GBK"},
		{"utf8-nonbmp", "%\nO1\nT1M6\n(测试🔧) S1200 M03\nG01 X1\nM30\n%\n", "UTF-8"},
		{"ascii", "%\nO1\nT1M6\n(TEST) S1200 M03\nG01 X1\nM30\n%\n", ""},
		{"ordinary-gbk", strings.ReplaceAll(gbk, "\n(\xc3\xbb) S1200 M03", "\n("+"\xb2\xe2\xca\xd4"+") S1200 M03"), "GBK"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := DefaultConfig().Analyze(tc.name, []byte(tc.data), Fanuc, "40")
			if err != nil {
				t.Fatal(err)
			}
			if p.Encoding() != tc.want || len(p.Cards()) != 1 || p.Cards()[0].Encoding != tc.want {
				t.Fatalf("encoding=%q card=%q", p.Encoding(), p.Cards()[0].Encoding)
			}
			if p.Original(1) != tc.data {
				t.Fatal("source bytes changed")
			}
		})
	}
}
