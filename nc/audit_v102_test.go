package nc

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestV102AuditReviewEncoding(t *testing.T) {
	gbk := sample(t, "choose_gbk")
	const original = "\xb2\xe2\xca\xd4"
	const escaped = `\xB2\xE2\xCA\xD4`
	for _, tc := range []struct{ comment, shown string }{
		{original, escaped},
		{original + "\\A" + original, escaped + `\\A` + escaped},
		{"测试", "测试"},
		{"ABC", "ABC"},
	} {
		src := replaceOnce(t, gbk, original, tc.comment)
		p := analyze(t, "choose_gbk", src, Fanuc)
		plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 5123})
		view, ticket := plan.Review()
		paths, err := ticket.Write(true, false)
		if err != nil || len(paths) != 2 {
			t.Fatal(paths, err)
		}
		record, e := os.ReadFile(paths[0])
		if e != nil {
			t.Fatal(e)
		}
		var log struct {
			Version  string
			Review   string
			Encoding string            `json:"review_encoding"`
			Raw      []byte            `json:"review_base64"`
			Hashes   map[string]string `json:"sha256"`
		}
		if err := json.Unmarshal(record, &log); err != nil {
			t.Fatal(err)
		}
		if !utf8.Valid(record) || strings.ContainsRune(log.Review, utf8.RuneError) || !strings.Contains(log.Review, "("+tc.shown+" T9 M6)") || log.Version != "v1.0.16" {
			t.Fatal("lossy audit record", string(record))
		}
		if utf8.ValidString(view) {
			if log.Encoding != "UTF-8" || log.Review != view {
				t.Fatal(log)
			}
		} else if !strings.Contains(log.Encoding, "GBK") || !strings.Contains(log.Encoding, "UTF-8") || string(log.Raw) != view || !strings.Contains(view, tc.comment) {
			t.Fatal("missing raw preview or encoding", log)
		}
		data, err := os.ReadFile(paths[1])
		if err != nil || string(data) != plan.Outputs()[0].Content || !strings.HasPrefix(string(data), strings.TrimSuffix(src, "M30\r\n%")) ||
			log.Hashes[filepath.Base(paths[1])] != fmt.Sprintf("%x", sha256.Sum256(data)) {
			t.Fatal("NC content or hash changed", err)
		}
	}
}
