package nc

import (
	"fmt"
	"strconv"
	"strings"
)

// Blocks either contain an unchanged source line, or generated ASCII.
// Only top-level framing words and explicitly requested N words are edited.
type composer struct {
	text  strings.Builder
	nextN int
	eol   string
}

func (b *composer) emit(raw, eol string) {
	b.text.WriteString(raw)
	if eol == "" {
		eol = b.eol
	}
	b.text.WriteString(eol)
}
func (b *composer) generated(rows []string) {
	for _, r := range rows {
		b.emit(r, b.eol)
	}
}
func (b *composer) source(l Line, first bool) {
	raw := l.Raw
	if l.Percent && !l.Bad {
		j := l.percentAt
		raw = raw[:j] + raw[j+1:]
		if first {
			raw = strings.TrimPrefix(raw, bom)
		}
		if strings.Trim(raw, " \t") == "" {
			return
		}
		b.emit(raw, l.EOL)
		return
	}
	frame, code := false, false
	for _, w := range l.Words {
		if framing(w) {
			frame = true
		} else if w.Letter != 'N' {
			code = true
		}
	}
	if frame || b.nextN > 0 && (code || l.any("N")) {
		// A label-only block still occupies a line number.
		numberLine := code || !frame
		var s strings.Builder
		pos := 0
		numbered := false
		for _, w := range l.Words {
			if framing(w) || w.Letter == 'N' && b.nextN > 0 {
				s.WriteString(raw[pos:w.Start])
				pos = w.End
				if w.Letter == 'N' && numberLine && !numbered {
					fmt.Fprintf(&s, "N%d", b.nextN)
					numbered = true
				}
			}
		}
		s.WriteString(raw[pos:])
		raw = s.String()
		if first {
			raw = strings.TrimPrefix(raw, bom)
		}
		if frame && strings.Trim(raw, " \t") == "" {
			return
		}
		if numberLine && b.nextN > 0 {
			if !numbered {
				raw = fmt.Sprintf("N%d ", b.nextN) + raw
			}
			b.nextN += 10
		}
	} else if first {
		raw = strings.TrimPrefix(raw, bom)
	}
	b.emit(raw, l.EOL)
}
func framing(w Word) bool {
	return w.Letter == 'O' || w.Letter == 'M' && (w.Value == 30 || w.Value == 2)
}
func addr(k, v string) string {
	if v == "" {
		return ""
	}
	return k + v
}

// Restore inherited modal values, leaving the original tool setup in place.
// Resume words are inserted after M6, never before it. Source spellings of
// F/S are retained, including trailing zeros.
func (p *Program) setup(s segment) (head, resume []string) {
	x := s.Start
	if s.First == 1 {
		return nil, nil
	} // full original prologue
	dist := ""
	if x.Distance == "G91" {
		dist = x.Distance
	}
	preload := ""
	if s.firstChange.preload && x.Pending > 0 {
		preload = "T" + strconv.Itoa(x.Pending)
	}
	head = render(p.profile.Head, map[string]string{
		"{units}": x.Units, "{plane}": x.Plane, "{work}": x.Work, "{feedMode}": x.FeedMode,
		"{return}": x.Return, "{distance}": dist, "{preselect}": preload,
	})
	values := map[string]string{
		"{speed}": addr("S", x.Speed), "{spindle}": x.Spindle, "{coolant}": x.Coolant,
		"{feed}": addr("F", x.Feed), "{length}": "", "{motion}": "",
	}
	if x.lengthOn() && x.H != "" {
		values["{length}"] = x.Length + " H" + x.H
	}
	if x.Motion != "" {
		values["{motion}"] = x.Motion
	}
	// An explicit setup through the first affected block takes precedence.
	spindleStarted := false
	for i := s.First - 1; i < s.Last; i++ {
		l := p.lines[i]
		if l.any("S") && !spindleStarted {
			values["{speed}"] = ""
		}
		if l.has('M', 3) || l.has('M', 4) {
			spindleStarted = true
		}
		if l.any("F") {
			values["{feed}"] = ""
		}
		for _, w := range l.Words {
			switch w.code() {
			case "M3", "M4", "M5":
				values["{spindle}"] = ""
			case "M7", "M8", "M9":
				values["{coolant}"] = ""
			case "G43", "G44", "G49":
				values["{length}"] = ""
			case "G0", "G1", "G2", "G3", "G80":
				values["{motion}"] = ""
			}
			if w.Letter == 'G' && cycle(w.Value) {
				values["{motion}"] = ""
			}
		}
		if l.any("XYZIJK") || p.steps[i+1].before.cycleOn() {
			break
		}
	}
	resume = render(p.profile.Resume, values)
	return
}
func (p *Program) tail(s segment) []string {
	return render(p.profile.Tail, map[string]string{"Z{safeZ}": "Z" + s.End.SafeZ})
}

type part struct {
	p *Program
	s segment
}

func compose(parts []part, o Options, program int) (string, string) {
	first, last := parts[0].p, parts[len(parts)-1].p
	b := composer{eol: first.eol}
	if o.Renumber {
		b.nextN = 10
	}
	if first.bom {
		b.text.WriteString(bom)
	}
	b.generated([]string{"%", fmt.Sprintf("O%04d", program)})
	var review strings.Builder
	for i, v := range parts {
		p, s := v.p, v.s
		adjacent := func(j int) bool {
			return j >= 0 && j < len(parts) && parts[j].p == p && parts[j].s.Number-s.Number == j-i
		}
		b.eol = p.eol
		from := b.text.Len()
		fmt.Fprintf(&review, "\n%s  ·  %s  ·  段%02d  T%02d 第%d次  L%d–%d\n", p.name, p.dialect, s.Number, s.Tool, s.Occurrence, s.First, s.Last)
		fmt.Fprintf(&review, "段末单位 %s  工件坐标 %s  设定安全 Z%s\n", s.End.Units, s.End.Work, s.End.SafeZ)
		for _, issue := range s.Issues {
			fmt.Fprintf(&review, "！%s\n", issue)
		}
		var resume []string
		if !adjacent(i - 1) {
			head, r := p.setup(s)
			resume = r
			b.generated(head)
		} else {
			review.WriteString("连续原段，保留原始衔接\n")
		}
		lead := true
		for j := s.First - 1; j < s.Last; j++ {
			l := p.lines[j]
			b.source(l, j == 0)
			if j == s.firstChange.end {
				b.generated(resume)
			}
			a := p.steps[j+1].before
			if lead && j >= s.firstChange.end && (a.cycleOn() || l.any("XYZ") && a.Motion != "G0" || j == s.Last-1) {
				review.WriteString("段首（含原有起刀行）\n")
				review.WriteString(b.text.String()[from:])
				lead = false
			}
		}
		if !adjacent(i + 1) {
			tail := p.tail(s)
			b.generated(tail)
			review.WriteString("安全尾\n" + strings.Join(tail, "\n") + "\n")
		}
		if o.OptionalStop && i+1 < len(parts) {
			b.emit("M01", "")
			review.WriteString("M01\n")
		}
	}
	b.generated([]string{"M30", "%"})
	result := b.text.String()
	if !last.finalNL {
		result = strings.TrimSuffix(result, b.eol)
	}
	return result, review.String()
}
