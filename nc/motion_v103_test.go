package nc

import (
	"strings"
	"testing"
)

func TestV103CyclePlaneAtLaterHoles(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, tc := range []struct{ holes, line string }{
			{"G83Z-4R2Q1\nG18X5", "L9 "},
			{"G83Z-4R2Q1\nG19\nY5", "L10 "},
			{"G81Z-4R2\nX3\nG19Y4", "L10 "},
			{"G18G83Z-4R2Q1", "L8 "},
			{"G83Z-4R2Q1\nG17X5\nY7", ""},
			{"G81Z-4R2\nX5\nY5", ""},
		} {
			body := tc.holes + "\nG80\nG17"
			p := analyze(t, "plane", replaceOnce(t, validBase, "G1Z-1", body), d)
			if tc.line != "" {
				requireRisk(t, p, 1, tc.line+"非 XY 平面固定循环")
				continue
			}
			q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1}), d)
			if !strings.Contains(q.Original(1), body) {
				t.Fatal(q.Original(1))
			}
		}
	}
}

func TestV103ArcOffPlaneCenter(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		for _, tc := range []struct{ arc, extra string }{
			{"G2X5I2.5", "K7"}, {"G18G3X6I3", "J7"}, {"G19G2Y8J4", "I9"},
			{"G3X4I2\nX8I2", "K-.5"}, {"G18\nG2Z6K-2", "J-2"}, {"G19G3J2", "I.001"},
			{"G2X5I2.5", "K." + strings.Repeat("0", 330) + "1"},
		} {
			p := analyze(t, "arc", replaceOnce(t, validBase, "G1Z-1", tc.arc+tc.extra), d)
			requireRisk(t, p, 1, "平面外圆心字 "+tc.extra[:1])
			for _, arc := range []string{tc.arc, tc.arc + tc.extra[:1] + "-0.00"} {
				good := analyze(t, "arc", replaceOnce(t, validBase, "G1Z-1", arc), d)
				q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(good)}, Options{ProgramNumber: 1}), d)
				if !strings.Contains(q.Original(1), arc) {
					t.Fatal(q.Original(1))
				}
			}
		}
	}
}

func TestV103DepthAfterLengthCancel(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		src := replaceOnce(t, validBase, "G1Z-1", "G1Z6")
		for _, tc := range []struct{ retract, want string }{
			{"G0Z10\nG49M9\nG0Z2", "未知"},
			{"G0Z10\nG49M9\nG0Z-3", "未知"},
			{"G0Z10\nG49M9G0Z-3", "未知"},
			{"G0Z10\nG49M9\nG0Z10\nZ-2\nZ10", "未知"},
			{"G0Z10\nG49M9\nG0Z2\nG43H1Z10\nG49G0Z10", "未知"},
			{"G0Z2\nG0Z10\nG49M9\nG0Z10", "2"},
			{"G0H01Z-3\nG0Z10\nG49M9\nG0Z10", "-3"},
			{"G0Z10\nG49M9\nG0Z10", "6"},
		} {
			raw := replaceOnce(t, src, "G0Z10\nG49M9\nG0Z10", tc.retract)
			p := analyze(t, "depth", raw, d)
			c := p.Cards()[0]
			if c.ZText() != tc.want || c.ZKnown != (tc.want != "未知") || !c.TimeKnown || !c.End.Z.Known || c.Red() {
				t.Fatalf("%q: %+v", tc.retract, c)
			}
			q, _ := writeAndRead(t, prep(t, t.TempDir(), []Selection{selectAll(p)}, Options{ProgramNumber: 1}), d)
			if !strings.Contains(q.Original(1), tc.retract) || q.Cards()[0].ZText() != tc.want {
				t.Fatal(q.Original(1), q.Cards())
			}
		}
		for _, tc := range []struct{ before, want string }{{"G0Z2", "未知"}, {"G0Z10", "6"}, {"G0Z20", "6"}} {
			raw := replaceOnce(t, src, "G43H1Z10", tc.before+"\nG43H1Z10")
			c := analyze(t, "initial", raw, d).Cards()[0]
			if c.ZText() != tc.want || c.Red() {
				t.Fatalf("%q before compensation: %+v", tc.before, c)
			}
		}
	}
}
