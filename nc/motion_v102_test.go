package nc

import (
	"strings"
	"testing"
)

func TestV102G83Peck(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := sample(t, string(d)+"_five")
		for _, q := range []string{"", "Q0", "Q-1", "Q.25", "Q1"} {
			p := analyze(t, "peck", replaceOnce(t, src, "R2 Q1", "R2 "+q), d)
			single := replaceOnce(t, validBase, "G1Z-1", "G83X1Y2Z-6R2"+q+"\nX3\nG80")
			r := analyze(t, "one", single, d)
			for i, x := range []*Program{p, r} {
				n := []int{4, 1}[i]
				if q != "Q.25" && q != "Q1" {
					requireRisk(t, x, n, "G83")
				} else {
					plan := prep(t, t.TempDir(), []Selection{{x, []int{n}}}, Options{ProgramNumber: 9})
					re, _ := writeAndRead(t, plan, d)
					requireSameCut(t, x, n-1, re, 0)
				}
			}
		}
		for _, bad := range []string{"X10Q0", "X10Q-2", "G80\nG0Z25\nG83Z-5R2"} {
			p := analyze(t, "repeat", replaceOnce(t, src, "X10\nG80", bad+"\nG80"), d)
			requireRisk(t, p, 4, "G83")
		}
	}
}

func TestV102ArcBasisByPlane(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, bad := range []string{
			"G2X5Y0R0", "G2X5Y0K1", "G3X5I0J0", "G2X5R2", "G18G3X5J1", "G19G2Y5I1",
			"G18\nG02X4K0", "G19G3Y4R-0.00", "G18\nG17G3X4K1", "G2X5R3\nX6K2",
			"G2X5I1", "G18G3Z6K-4", "G19G2Y4J3", "G2X5I2.5R3",
		} {
			p := analyze(t, "arc", replaceOnce(t, validBase, "G1Z-1", bad), d)
			requireRisk(t, p, 1, "圆弧")
		}
		for _, good := range []string{
			"G2X5Y0R3", "G2X5Y0R-3", "G3X5I2.5J0", "G2I1", "G18G3X4I2", "G18\nG2Z6K-2",
			"G19G2Y4J2", "G19G3Z6K-2", "G18G2I1K-8", "G19\nG17G3Y4J2", "G91G3X4I2\nG90",
			"G2X1Y1J1", "G18G3X3Z6R2.5", "G19G2Y3Z6R-2.5", "G3X2.2Y2.2Z-1I2.2",
			"G0X1000\nG2X1000.002I.001", "G0X1000\nG3X1000.004R.002",
		} {
			p := analyze(t, "arc", replaceOnce(t, validBase, "G1Z-1", good), d)
			plan := prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 9})
			re, _ := writeAndRead(t, plan, d)
			if !strings.Contains(re.Original(1), good) {
				t.Fatal(re.Original(1))
			}
		}
	}
}

func TestV102CompensationDepth(t *testing.T) {
	for _, change := range []string{
		"G1G43H2X1", "G1H2Z-1", "G1G44H1Z-1", "H02\nG1Z-1", "G44H1\nG1X1", "G1H2X1",
		"G2H2I1",
	} {
		p := analyze(t, "depth", replaceOnce(t, validBase, "G1Z-1", change), Fanuc)
		requireRisk(t, p, 1, "切削起点不完整")
		if c := p.Cards()[0]; c.ZKnown || c.ZText() != "未知" || c.TimeKnown {
			t.Fatal(change, c)
		}
	}
	// Absolute positioning after a change can establish the next start,
	// but cannot tell us the relative physical heights of the two cuts.
	for _, moves := range []string{"G1Z-1\nG0H2Z10\nG1Z-2", "G0Z-8\nG0H2Z10\nG1Z-2"} {
		p := analyze(t, "frames", replaceOnce(t, validBase, "G1Z-1", moves), Fanuc)
		if p.Cards()[0].ZKnown {
			t.Fatal(p.Cards())
		}
	}
}

func TestV102EquivalentHNumbers(t *testing.T) {
	for _, setup := range []string{"G1G43H01Z-1", "G1H001Z-1", "H01\nG1Z-1", "G43 H0001\nG1Z-1"} {
		src := replaceOnce(t, validBase, "G1Z-1", setup)
		p := analyze(t, "zero", src, Fanuc)
		c := p.Cards()[0]
		if !c.ZKnown || c.MinZ != -1 || !c.TimeKnown || c.Minutes != 11.0/120 || c.Red() {
			t.Fatal(c)
		}
		re, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1234}), Fanuc)
		if !strings.Contains(re.Original(1), "G43H1Z10\n"+setup) {
			t.Fatal(re.Original(1))
		}
	}
	for _, bad := range []string{"G1H002Z-1", "G1H01.0Z-1", "G1H+01Z-1", "G1H000Z-1"} {
		p := analyze(t, "bad", replaceOnce(t, validBase, "G1Z-1", bad), Fanuc)
		requireRisk(t, p, 1, "L8 ")
	}
}
