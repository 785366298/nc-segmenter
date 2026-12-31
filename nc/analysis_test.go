package nc

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../samples/" + name + ".nc")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func analyze(t *testing.T, name, data string, d Dialect) *Program {
	t.Helper()
	p, err := DefaultConfig().Analyze(name+".nc", []byte(data), d, "40")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestDialectsAndFiveTools(t *testing.T) {
	for _, d := range []Dialect{Fanuc, Mitsubishi} {
		name := string(d) + "_five"
		data := sample(t, name)
		p := analyze(t, name, data, Unknown)
		cards := p.Cards()
		if d != p.Dialect() || len(cards) != 5 {
			t.Fatalf("dialect %v cards %d", d, len(cards))
		}
		var src strings.Builder
		for i, card := range cards {
			if card.Number != i+1 || card.Tool != []int{1, 2, 1, 3, 2}[i] || card.Occurrence != []int{1, 1, 2, 1, 2}[i] || card.Red() || card.Operation == "" {
				t.Fatalf("card %d: %+v", i, card)
			}
			if card.Start.SafeZ != "40" || card.End.Tool != card.Tool || card.End.Length != "G49" || card.End.Radius != "G40" || card.End.Cycle != "G80" {
				t.Fatalf("bad snapshot %+v", card)
			}
			src.WriteString(p.Original(card.Number))
		}
		if src.String() != data {
			t.Fatal("raw round trip")
		}
		if !cards[0].TimeKnown || cards[0].Minutes != 39.0/150 || cards[0].MinZ != -1.5 || cards[3].TimeKnown || cards[3].ZKnown || cards[4].End.X.Value != 11 {
			t.Fatalf("estimates %+v", cards)
		}
		if cards[2].Start.Work != "G55" || cards[2].Start.H != "02" || cards[2].Start.D != "02" || cards[2].Start.Feed != "100" {
			t.Fatal(cards[2])
		}
		q := analyze(t, "lock", sample(t, string(d)+"_locked"), Unknown)
		if len(q.Cards()) != 1 || !q.Cards()[0].Locked || !q.Cards()[0].Red() {
			t.Fatal("macro not locked")
		}
	}
}
func TestDetectionAndConfiguration(t *testing.T) {
	cfg := DefaultConfig()
	for _, s := range []string{"(G05.1) ;G61.1\nT2M6", "G05.1\nG61.1", "T1M6"} {
		if _, err := cfg.Analyze("a", []byte(s), Unknown, "40"); err == nil {
			t.Fatal("guessed dialect")
		}
		if _, err := cfg.Analyze("a", []byte(s), Fanuc, "40"); err != nil {
			t.Fatal(err)
		}
	}
	custom := strings.ReplaceAll(string(defaults), "G05.1", "G05.3")
	custom = strings.Replace(custom, "G80 G40", "G40 G80", 1)
	cfg, err := LoadConfig([]byte(custom))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Detect([]byte("g005.3")) != Fanuc || cfg.Detect([]byte("G05.1")) != "" {
		t.Fatal("custom detection")
	}
	for _, bad := range []string{"M05 X0", "M05 S500", "M05 F90", "M05\nM01", "M05 M30", ""} {
		if _, err = LoadConfig([]byte(strings.Replace(custom, "M05", bad, 1))); err == nil {
			t.Fatal(bad)
		}
	}
	for _, s := range []string{"40 M6", "NaN", "1e3", "-", "1.2.3"} {
		if validHeight(s) {
			t.Fatal(s)
		}
	}
}
func TestBoundariesAndComments(t *testing.T) {
	for _, s := range []string{"T20 M06", "N20T20M6", "m6t20", "M 06\nN10 T20", "T 020\n(comment)\nM06"} {
		data := "T1M6\nG43H1\nG49\n(T30 M6 (M06))\n;T99M06\n" + s + "\nG43H20"
		p := analyze(t, "compact", data, Fanuc)
		if len(p.Cards()) != 2 || p.Cards()[1].Tool != 20 || p.Original(2) != s+"\nG43H20" {
			t.Fatalf("%s: %+v", s, p.Cards())
		}
	}
	p := analyze(t, "one", "T1M6\nZ0\n(OP: T2 M6)\n; M6\nT3\n", Mitsubishi)
	if len(p.Cards()) != 1 || !p.Cards()[0].Red() {
		t.Fatal(p.Cards())
	}
}
func TestLocksAndRed(t *testing.T) {
	for _, mid := range []string{"G81 Z-2", "G83", "G84", "G84.2", "G41 D1", "G43 H1", "M98P1", "M99", "G65 P12", "#101=7", "IF [1 EQ 1] GOTO 2", "WHILE [#2] DO1", "M06"} {
		p := analyze(t, "locked", "T1M6\n"+mid+"\nT2M6\nG80 G40 G49", Mitsubishi)
		if len(p.Cards()) != 1 || !p.Cards()[0].Locked || !p.Cards()[0].Red() {
			t.Fatalf("%s %+v", mid, p.Cards())
		}
	}
	good := sample(t, "choose_gbk")
	for _, bad := range []string{"G81", "G41", "G43", "G999", "M888", "@!", "X#2", "(open", "G90G91", "M29", "G91Z1"} {
		p := analyze(t, "red", strings.Replace(good, "M30", bad+"\r\nM30", 1), Fanuc)
		if !p.Cards()[0].Red() {
			t.Fatal(bad)
		}
	}
	for _, missing := range []string{"G21", "G90", "G17", "G94", "G54", "G40", "G80", "T8", "M6", "S900", "M03", "F090", "M08", "H8", "G49M09"} {
		p := analyze(t, "red", strings.ReplaceAll(good, missing, ""), Fanuc)
		if !p.Cards()[0].Red() {
			t.Fatal(missing)
		}
	}
}
func TestLineStates(t *testing.T) {
	data := "G90 G21 G94 G17 G54 G40 G49 G80\nT2M06\nG43H07 G0X1Y2Z3 M3S1250 M8F10.0\nG41D05 G91G01X-2Z-1\nG55 G90 G18 M4 M7 G40\nG19 G99 G81 X3Y2Z-5R1\nG80 G49 M5 M9"
	p := analyze(t, "st", data, Fanuc)
	s, _ := p.BeforeLine(5)
	if s.Tool != 2 || s.Work != "G54" || s.Plane != "G17" || s.H != "07" || s.Length != "G43" || s.D != "05" || s.Radius != "G41" || s.Speed != "1250" || s.Spindle != "M3" || s.Coolant != "M8" || s.Feed != "10.0" || !reflect.DeepEqual(s.axes(), [3]Axis{{-1, true}, {2, true}, {2, true}}) {
		t.Fatalf("%+v", s)
	}
	s, _ = p.BeforeLine(6)
	if s.X.Known || s.Work != "G55" || s.Plane != "G18" || s.Spindle != "M4" {
		t.Fatal(s)
	}
	s, _ = p.BeforeLine(7)
	if s.Cycle != "G81" || s.Z.Known || s.Return != "G99" || s.Plane != "G19" {
		t.Fatal(s)
	}
}
func FuzzParser(f *testing.F) {
	for _, s := range []string{"", "G0X..\nM6\n", "\xff\x81(\r\n;中\x00\nN1T", "G-1G12345678901234567890", "#[1]WHILE\nG43H+\n(%)%", "T1M6\nM6\nT2\n", "G.1X\nG1Z-2.4"} {
		f.Add([]byte(s))
	}
	cfg := DefaultConfig()
	f.Fuzz(func(t *testing.T, data []byte) {
		var raw strings.Builder
		for _, l := range Parse(data) {
			raw.WriteString(l.Raw + l.EOL)
		}
		if raw.String() != string(data) {
			t.Fatal("lost line")
		}
		p, err := cfg.Analyze("in.nc", data, Fanuc, "40")
		if err != nil {
			return
		}
		raw.Reset()
		for _, s := range p.segments {
			raw.WriteString(p.Original(s.Number))
			compose([]part{{p, s}}, Options{Renumber: true}, 10)
		}
		if raw.String() != string(data) {
			t.Fatal("lost segment bytes")
		}
	})
}
