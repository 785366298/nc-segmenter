package nc

import "strings"

// The preselect and any source modes on the change must keep their order.
func (p *Program) plainChange(c change) bool {
	if c.preload || c.end < 0 {
		return false
	}
	for _, l := range p.lines[c.start : c.end+1] {
		if l.Bad || l.Macro || l.Sub || l.any("GXYZ") || l.openComment && l.has('M', 6) {
			return false
		}
	}
	return true
}

// Executable words only. Keep the exact numeric spelling, including Z.
// No source line is removed or modified by matching.
func blockText(l Line) string {
	if l.Bad || l.Sub || l.Macro || l.Percent {
		return "?"
	}
	var b strings.Builder
	for _, w := range l.Words {
		if w.Letter == 'N' {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(w.Letter)
		b.WriteString(w.Text)
	}
	return b.String()
}

// Match whole blocks in reverse, allowing only labels and comments between
// them. Return the index of the first matched block.
func (p *Program) matchBefore(first, end int, rows []string) int {
	for i := len(rows) - 1; i >= 0; i-- {
		for end > first && insignificant(p.lines[end-1]) {
			end--
		}
		if end <= first || blockText(p.lines[end-1]) != rows[i] {
			return -1
		}
		end--
	}
	return end
}

type modalSetup uint8

const (
	noSetup modalSetup = iota
	setupInheritsReturn
	completeSetup
)

// Boundary ownership and standalone completeness are different questions.
// A non-moving prologue belongs to this tool even when it relies on the
// previous tool's G98/G99. Replay it from an empty state to detect that.
func (p *Program) sourceHead(first int, c change, tail []string) (int, modalSetup) {
	at := c.start
	var st State
	for at > first {
		l := p.lines[at-1]
		if l.Bad || l.Sub || l.Macro || l.Percent || l.any("OTHDXYZIJKRPL") {
			break
		}
		// M05/M09 may also be the last blocks of the previous safety
		// tail. Stop at the complete template before consuming them.
		if l.any("M") && p.matchBefore(first, at, tail) >= 0 {
			break
		}
		if l.any("Q") && !l.has('G', 5.1) {
			return -1, noSetup
		}
		for _, w := range l.Words {
			if w.Letter == 'M' {
				switch w.Value {
				case 0, 1, 5, 7, 8, 9:
				default:
					return -1, noSetup
				}
			}
			if w.Letter == 'G' {
				switch w.Value {
				case 0, 1, 5.1, 61.1, 17, 18, 19, 20, 21, 40, 49, 54, 55, 56, 57, 58, 59, 80, 90, 91, 94, 95, 98, 99:
				default:
					return -1, noSetup
				}
			}
		}
		at--
	}
	for _, l := range p.lines[at:c.start] {
		st, _, _ = advance(st, l, p.profile)
	}
	if st.Uncertain || st.Work == "" || st.Units == "" || st.Plane == "" || st.FeedMode == "" ||
		st.Distance == "" {
		return -1, noSetup
	}
	// Some files put the cancellation blocks immediately after the
	// change. Require explicit evidence there, never from the previous
	// tail or from a reset after machining has already started.
	for i := c.end + 1; st.Cycle != "G80" || st.Length != "G49" || st.Radius != "G40"; i++ {
		if i >= len(p.lines) {
			return -1, noSetup
		}
		l := p.lines[i]
		if l.Bad || l.Macro || l.Sub || l.Percent {
			return -1, noSetup
		}
		for _, w := range l.Words {
			if w.Letter != 'N' && !(w.Letter == 'G' && (w.Value == 40 || w.Value == 49 || w.Value == 80)) {
				return -1, noSetup
			}
		}
		st, _, _ = advance(st, l, p.profile)
		if st.Uncertain {
			return -1, noSetup
		}
	}
	if st.Return == "" {
		return at, setupInheritsReturn
	}
	return at, completeSetup
}

// Associate a complete head following a verified tail with the new change,
// without moving any source lines or manufacturing a new cut.
func (p *Program) attachHeads(cuts []change) {
	for i := 1; i < len(cuts); i++ {
		c := &cuts[i]
		first := cuts[i-1].end + 1
		st := p.steps[c.start].before
		tail := p.tailAt(st.SafeZ)
		at, setup := p.sourceHead(first, *c, tail)
		if at < 0 && st.Return != "" {
			// Only an exact template containing the effective G98/G99
			// can stand in for a complete source setup.
			at = p.matchBefore(first, c.start, p.modalHead(st, ""))
			setup = completeSetup
		}
		if at <= 0 || p.lines[at-1].openComment || p.matchBefore(first, at, tail) < 0 {
			continue
		}
		// Only standalone optional stops directly following the tail
		// are separators. A stop inside the head belongs to this tool.
		for j := at; j < c.start && trailer(p.lines[j]); j++ {
			if p.lines[j].has('M', 1) {
				at = j + 1
			}
		}
		if p.lines[at-1].openComment {
			continue
		}
		c.start = at
		c.setup = setup
	}
}

// A trailing stop, label, comment or outer boundary does not invalidate
// a complete tail. Compound blocks with any other command do.
func trailer(l Line) bool {
	if l.Bad || l.Sub || l.Macro {
		return false
	}
	for _, w := range l.Words {
		if w.Letter != 'N' && !(w.Letter == 'M' && (w.Value == 1 || w.Value == 2 || w.Value == 30)) {
			return false
		}
	}
	return true
}

func (p *Program) checkTail(s *segment) {
	first, end := s.First-1, s.Last
	for end > first && trailer(p.lines[end-1]) {
		end--
	}
	// One-based, zero if the complete template is absent.
	s.tailLine = p.matchBefore(first, end, p.tail(*s)) + 1

	// Be more inclusive when warning than when suppressing generation.
	// In particular, different Z spellings, heights or cancel orders must
	// not hide a second retract. Never deduplicate source actions.
	for i := first; i < end; i++ {
		l := p.lines[i]
		if !l.any("XYZ") && !cuttingBlock(l, p.steps[i+1].before) {
			continue
		}
		a := p.steps[i+1].before
		if a.Motion == "G0" && a.Distance == "G90" && !a.cycleOn() && l.any("Z") && !l.any("XY") {
			if s.lastRetract != 0 {
				s.repeated = s.lastRetract
			}
			s.lastRetract = i + 1
		} else {
			s.lastRetract = 0
		}
	}
}
