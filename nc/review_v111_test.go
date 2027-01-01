package nc

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestV111RawReviewUsesSourceEncoding(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := replaceOnce(t, sample(t, string(d)+"_five"), "SLOT B", "\xb2\xe2\xca\xd4")
		for _, tc := range []struct {
			name, comment string
			valid         bool
		}{
			{"ambiguous", "\xc3\xbb", true}, {"mixed", "中", false}, {"orphan", "\x81", false}, {"nul", "\x00", false},
		} {
			t.Run(string(d)+"/"+tc.name, func(t *testing.T) {
				src := replaceOnce(t, base, "G54 S1350 M03", "("+tc.comment+") G54 S1350 M03")
				p := analyze(t, "source", src, d)
				dir := t.TempDir()
				plan := prep(t, dir, []Selection{{p, []int{3}}}, Options{ProgramNumber: 4200})
				summary, ticket := plan.Review()
				if !strings.Contains(summary, "("+tc.comment+") G54 S1350 M03") {
					t.Fatal("changed review bytes", summary)
				}
				paths, err := ticket.Write(true, !tc.valid)
				if !tc.valid {
					if ticket != (Ticket{}) || err == nil || len(paths) != 0 {
						t.Fatal("bad byte sequence accepted", err, paths)
					}
					if files, e := os.ReadDir(dir); e != nil || len(files) != 0 {
						t.Fatal(files, e)
					}
					return
				}
				if err != nil || len(paths) != 2 {
					t.Fatal(paths, err)
				}
				raw, err := os.ReadFile(paths[0])
				if err != nil {
					t.Fatal(err)
				}
				var record struct {
					Review   string
					Encoding string `json:"review_encoding"`
					Raw      []byte `json:"review_base64"`
				}
				if err := json.Unmarshal(raw, &record); err != nil || !strings.Contains(record.Encoding, "GBK") || !strings.Contains(record.Review, "(\\xC3\\xBB) G54 S1350 M03") ||
					strings.Contains(record.Review, "û") || string(record.Raw) != summary {
					t.Fatal(err, string(raw))
				}
			})
		}
	}
}

func TestV111FailedDisplayRevokesTickets(t *testing.T) {
	p := analyze(t, "source", sample(t, "fanuc_five"), Fanuc)
	dir := t.TempDir()
	plan := prep(t, dir, []Selection{selectAll(p)}, Options{ProgramNumber: 4200})
	_, raw := plan.Review()
	show := func(string) error { return nil }
	good, err := plan.ReviewForDisplay(checkRawLine, show)
	if err != nil || good == (Ticket{}) || raw == (Ticket{}) {
		t.Fatal(err)
	}
	failed, err := plan.ReviewForDisplay(checkRawLine, func(string) error { return errors.New("readback") })
	_, retry := plan.Review()
	if err == nil || failed != (Ticket{}) || retry != (Ticket{}) {
		t.Fatal("display bypassed", err)
	}
	for _, ticket := range []Ticket{raw, good, failed, retry} {
		if paths, err := ticket.Write(true, true); err == nil || len(paths) > 0 {
			t.Fatal(err, paths)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(err, files)
	}
	fresh, err := plan.ReviewForDisplay(checkRawLine, show)
	if err != nil {
		t.Fatal(err)
	}
	if paths, err := fresh.Write(true, false); err != nil || len(paths) != 6 {
		t.Fatal(err, paths)
	}
}
