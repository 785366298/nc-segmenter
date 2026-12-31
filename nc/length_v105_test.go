package nc

import (
	"os"
	"strings"
	"testing"
)

func TestV105LengthPlaceholder(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		base := sample(t, string(d)+"_five")
		p := analyze(t, "length", base, d)
		if len(p.Cards()) != 5 {
			t.Fatal(p.Cards())
		}
		for _, c := range p.Cards() {
			plan := prep(t, t.TempDir(), []Selection{{p, []int{c.Number}}}, Options{ProgramNumber: 77})
			body := plan.Outputs()[0].Content
			if plan.Risky() || c.Number > 1 && c.Start.Length != "G49" ||
				strings.Count(body, "G43") != 1 || strings.Count(body, " H") != 1 || strings.Contains(body, "{length}") {
				t.Fatal(c, body)
			}
		}
		// An active length offset prevents a cut. A stale H from the
		// previous tool must never be substituted for a missing register.
		q := analyze(t, "active", replaceOnce(t, base, "G49 M09", "M09"), d)
		if c := q.Cards()[0]; !c.Locked || c.Last != 29 || !strings.Contains(q.Original(1), secondChange) {
			t.Fatal(c)
		}
		requireRisk(t, q, 1, "换刀时循环或补偿未明确关闭")
		for _, offset := range []string{"G43", "G44"} {
			q := analyze(t, "missing", replaceOnce(t, base, "G43 H02", offset), d)
			plan := requireRisk(t, q, 2, "本刀未明确有效刀长补偿 H")
			body := plan.Outputs()[0].Content
			if !strings.Contains(body, offset+" Z25") {
				t.Fatal("missing source offset", body)
			}
			for _, l := range Parse([]byte(body)) {
				if l.any("H") {
					t.Fatal("invented H", l.Raw)
				}
			}
		}
	}
	for _, bad := range []string{"", `"{length}", "{length}", `} {
		src := replaceOnce(t, string(defaults), `"{length}", `, bad)
		if _, err := LoadConfig([]byte(src)); err == nil {
			t.Fatal("accepted invalid length placeholder count")
		}
	}
}

func TestV105LengthDocumentation(t *testing.T) {
	doc, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "## 编辑方言")
	section, _, _ = strings.Cut(section, "\n## ")
	if !ok || !strings.Contains(section, "{length}") || !strings.Contains(section, "预留") ||
		!strings.Contains(section, "不会自动补") || !strings.Contains(section, "标红") ||
		strings.Contains(section, "按需恢复转速、主轴、刀长") {
		t.Fatal("document the reserved slot and missing-H behavior in the template instructions")
	}
}
