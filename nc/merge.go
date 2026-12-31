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
				at := 0
				if l.continues {
					// A prefix before ')' would make the new label a comment.
					at = l.Words[0].Start
				}
				raw = raw[:at] + fmt.Sprintf("N%d ", b.nextN) + raw[at:]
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
func (p *Program) setup(s *segment) {
	x := s.Start
	if s.First == 1 {
		return
	} // full original prologue
	preload := ""
	if s.firstChange.preload && x.Pending > 0 {
		preload = "T" + strconv.Itoa(x.Pending)
	}
	switch s.firstChange.setup {
	case noSetup:
		s.head = p.modalHead(x, preload)
		// The generated G80 clears motion. If the original change block
		// reasserts the current mode between T and M06, restore it before
		// T so the same block remains a no-op on standalone readback.
		if x.Motion != "" && !s.firstChange.preload {
			for _, l := range p.lines[s.firstChange.start:s.firstChange.at] {
				if l.has('G', number(x.Motion[1:])) {
					s.head = append(s.head, x.Motion)
					break
				}
			}
		}
	case setupInheritsReturn:
		// Restore only the missing group. The source still establishes
		// its own work offset, units and cancellations in original order.
		if x.Return != "" {
			s.head = []string{x.Return}
		}
	}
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
	// Motion is needed at the first move. F and coolant are needed at
	// the first cut, which may follow several positioning blocks. An S
	// after an actual start cannot supply that start's speed.
	moved, spindleStarted, speedBeforeResume := false, false, false
	for i := s.First - 1; i < s.Last; i++ {
		l := p.lines[i]
		if l.any("S") && !spindleStarted {
			values["{speed}"] = ""
			speedBeforeResume = speedBeforeResume || i <= s.firstChange.end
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
				if !moved {
					values["{motion}"] = ""
				}
			}
			if !moved && w.Letter == 'G' && cycle(w.Value) {
				values["{motion}"] = ""
			}
		}
		moved = moved || l.any("XYZIJK")
		if cuttingBlock(l, p.steps[i+1].before) {
			break
		}
	}
	// A generated start executes right after the original change. Source
	// S words later in the prologue are not yet effective at this point.
	if values["{spindle}"] == "M3" || values["{spindle}"] == "M4" {
		atStart := p.steps[s.firstChange.end+1].before
		if number(atStart.Speed) <= 0 || atStart.Uncertain {
			s.Issues = append(s.Issues, fmt.Sprintf("L%d 恢复主轴首次启动时转速不确定，未补启动指令", s.firstChange.end+1))
			values["{spindle}"], values["{speed}"] = "", ""
		} else if !speedBeforeResume {
			values["{speed}"] = addr("S", atStart.Speed)
		}
	}
	s.resume = render(p.profile.Resume, values)
	// Both a deferred modal head and the mandatory post-M06 words must
	// use this exact boundary. Only comment/label lines may be crossed.
	s.insertAfter = s.firstChange.end
	for p.lines[s.insertAfter].openComment {
		next := s.insertAfter + 1
		if next >= s.Last || !insignificant(p.lines[next]) {
			s.insertError = fmt.Sprintf("L%d 换刀注释闭合行含指令，无法在其前安全插入换刀后的恢复指令", next+1)
			if len(s.resume) > 0 {
				s.Issues = append(s.Issues, s.insertError)
			}
			break
		}
		s.insertAfter = next
	}
}

func cuttingBlock(l Line, a State) bool {
	return a.cycleOn() || (a.Motion != "G0" && l.any("XYZ")) ||
		(a.Motion == "G2" || a.Motion == "G3") && l.any("IJKR")
}
func (p *Program) modalHead(x State, preload string) []string {
	dist := ""
	if x.Distance == "G91" {
		dist = x.Distance
	}
	return render(p.profile.Head, map[string]string{
		"{units}": x.Units, "{plane}": x.Plane, "{work}": x.Work, "{feedMode}": x.FeedMode,
		"{return}": x.Return, "{distance}": dist, "{preselect}": preload,
	})
}
func (p *Program) tail(s segment) []string {
	return p.tailAt(s.End.SafeZ)
}
func (p *Program) tailAt(z string) []string {
	return render(p.profile.Tail, map[string]string{"Z{safeZ}": "Z" + z})
}

type part struct {
	p *Program
	s segment
}

// Re-read the composed body up to (but excluding) the generated tail.
// The head and resume templates cannot contain axis or arc words, so
// motion blocks still correspond one-to-one with the original lines.
// Later resets can mask a wrong work offset or return mode at a hole.
func (v part) verifyModes(body string, emitted *State) error {
	p, s := v.p, v.s
	check := func(n int) error {
		want := p.steps[n].before
		if want.Work != "" && emitted.Work != want.Work || want.Units != "" && emitted.Units != want.Units {
			return fmt.Errorf("%s L%d 输出工件坐标或单位与源段不一致，禁止导出", p.name, n)
		}
		if want.Return != "" && emitted.Return != want.Return {
			got := emitted.Return
			if got == "" {
				got = "未知"
			}
			return fmt.Errorf("%s L%d 固定循环返回方式与源段不一致（源段 %s，拟输出 %s），禁止导出", p.name, n, want.Return, got)
		}
		return nil
	}
	const axes = "XYZIJKR"
	next := s.First
	skipSetup := func() {
		for next <= s.Last && !p.lines[next-1].any(axes) {
			next++
		}
	}
	for _, l := range Parse([]byte(body)) {
		// Only G words can change the modal groups being checked.
		if l.any("G") {
			*emitted, _, _ = advance(*emitted, l, p.profile)
		}
		if !l.any(axes) {
			continue
		}
		skipSetup()
		if next > s.Last {
			return fmt.Errorf("%s L%d 之前出现额外运动块，禁止导出", p.name, s.Last)
		}
		if err := check(next); err != nil {
			return err
		}
		next++
	}
	skipSetup()
	if next <= s.Last {
		return fmt.Errorf("%s L%d 输出缺少原运动块，禁止导出", p.name, next)
	}
	return check(s.Last)
}

func compose(parts []part, o Options, program int) (string, string, error) {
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
	var emitted State
	for i, v := range parts {
		p, s := v.p, v.s
		adjacent := func(j int) bool {
			return j >= 0 && j < len(parts) && parts[j].p == p && parts[j].s.Number-s.Number == j-i
		}
		b.eol = p.eol
		from := b.text.Len()
		fmt.Fprintf(&review, "\n%s  ·  %s  ·  段%02d  %s  L%d–%d\n", p.name, p.dialect, s.Number, s.ToolLabel(), s.First, s.Last)
		var afterChange []string
		if !adjacent(i - 1) {
			// If the change is joined to the next executable line by a
			// comment, use the same pre-change head as a standalone export.
			// Spindle and other resume words cannot be moved before M06.
			if s.insertError != "" && len(s.resume) > 0 {
				return "", "", fmt.Errorf("%s %s", p.name, s.insertError)
			}
			if i > 0 && s.insertError == "" && p.plainChange(s.firstChange) {
				afterChange = append(afterChange, s.head...)
			} else {
				b.generated(s.head)
			}
			afterChange = append(afterChange, s.resume...)
		}
		leadEnd := -1
		tailFrom := -1
		lastReturn := ""
		for j := s.First - 1; j < s.Last; j++ {
			l := p.lines[j]
			if j+1 == s.tailLine {
				tailFrom = b.text.Len()
			}
			b.source(l, j == 0)
			if j == s.insertAfter && len(afterChange) > 0 {
				b.generated(afterChange)
				afterChange = nil
			}
			a := p.steps[j+1].before
			if a.cycleOn() && l.any("XYZ") && a.Return != lastReturn {
				fmt.Fprintf(&review, "原文 L%d 固定循环返回方式 %s\n", j+1, a.Return)
				lastReturn = a.Return
			}
			if leadEnd < 0 && j >= s.firstChange.end && (cuttingBlock(l, a) || j == s.Last-1) {
				leadEnd = b.text.Len()
			}
		}
		// Generated tails and M01 preserve units, work offset and G98/G99.
		if err := v.verifyModes(b.text.String()[from:], &emitted); err != nil {
			return "", "", err
		}
		fmt.Fprintf(&review, "段末单位 %s  工件坐标 %s  设定安全 Z%s\n", emitted.Units, emitted.Work, s.End.SafeZ)
		for _, issue := range s.Issues {
			fmt.Fprintf(&review, "！%s\n", issue)
		}
		if adjacent(i - 1) {
			review.WriteString("连续原段，保留原始衔接\n")
		}
		review.WriteString("段首（含原有起刀行）\n")
		review.WriteString(b.text.String()[from:leadEnd])
		appendTail := !adjacent(i+1) && tailFrom < 0
		notice := s.repeated
		if appendTail && s.lastRetract != 0 {
			notice = s.lastRetract
		}
		if notice != 0 {
			fmt.Fprintf(&review, "！原文已有回退，可能重复，全部保留，请核对原文 L%d\n%s\n", notice, p.lines[notice-1].Raw)
		}
		if !adjacent(i + 1) {
			if tailFrom >= 0 {
				review.WriteString("安全尾（沿用原文，未重复追加）\n")
				review.WriteString(b.text.String()[tailFrom:])
			} else {
				tail := p.tail(s)
				b.generated(tail)
				review.WriteString("安全尾\n" + strings.Join(tail, "\n") + "\n")
			}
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
	return result, review.String(), nil
}
