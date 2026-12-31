package nc

import (
	"fmt"
	"strings"
)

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

// Only non-moving setup blocks can supply missing modes at a join.
// A T or M06 is admissible solely inside the already paired change.
// S/F, spindle, coolant and register words still undergo modal replay.
func headSetupBlock(l Line, inChange bool) bool {
	if l.Bad || l.Sub || l.Macro || l.Percent || l.any("Q") && !l.has('G', 5.1) {
		return false
	}
	for _, w := range l.Words {
		switch w.Letter {
		case 'N', 'S', 'F', 'H', 'D', 'Q':
		case 'T':
			if !inChange {
				return false
			}
		case 'M':
			switch w.Value {
			case 0, 1, 3, 4, 5, 7, 8, 9:
			case 6:
				if !inChange {
					return false
				}
			default:
				return false
			}
		case 'G':
			switch w.Value {
			case 0, 1, 5.1, 61.1, 17, 18, 19, 20, 21, 40, 49, 54, 55, 56, 57, 58, 59, 80, 90, 91, 94, 95, 98, 99:
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

func hasSetup(s State) bool {
	return s.Work != "" && s.Units != "" && s.Plane != "" && s.FeedMode != "" && s.Distance != "" &&
		s.Cycle == "G80" && s.Length == "G49" && s.Radius == "G40"
}

// Boundary ownership and standalone completeness are different questions.
// A non-moving prologue belongs to this tool even when it relies on the
// previous tool's G98/G99. Replay it from an empty state to detect that.
func (p *Program) sourceHead(first int, c change, tail []string) (int, modalSetup) {
	at := c.start
	var st State
	for at > first {
		l := p.lines[at-1]
		// M05/M09 may also be the last blocks of the previous safety
		// tail. Stop at the complete template before consuming them.
		if !headSetupBlock(l, false) || l.any("M") && p.matchBefore(first, at, tail) >= 0 {
			break
		}
		at--
	}
	if at == c.start || c.preload || c.ambiguity != "" {
		return -1, noSetup
	}
	// Replay the whole prefix. If incomplete, continue through the
	// change and its adjacent setup, never borrowing a mode from the
	// previous tail, a later tool or a reset after machining starts.
	for i := at; i < c.start || !hasSetup(st); i++ {
		if i >= len(p.lines) || i >= c.start && !headSetupBlock(p.lines[i], i <= c.end) {
			return -1, noSetup
		}
		var issues []string
		var rigid bool
		st, issues, rigid = advance(st, p.lines[i], p.profile)
		if st.Uncertain || len(issues) != 0 || rigid {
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
			p.reviewUnmatchedHead(first, *c, tail)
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
			p.reviewUnmatchedHead(first, *c, tail)
			continue
		}
		c.start = at
		c.setup = setup
	}
}

// A failed replay must not silently assign a possible prologue to the
// previous tool. Look for evidence only to warn, never to move the cut.
// A standalone M01 just after the tail is still a separator.
func (p *Program) reviewUnmatchedHead(first int, c change, tail []string) {
	start, stop := -1, -1
	movement, matched := false, false
	for i := c.start - 1; i >= first; i-- {
		l := p.lines[i]
		if l.any("M") && p.matchBefore(first, i+1, tail) >= 0 {
			matched = true
			break
		}
		if !trailer(l) {
			start = i
		}
		if !movement && l.has('M', 0) {
			stop = i
		}
		movement = movement || l.any("XYZIJKR")
	}
	// Without a matching template, warn only about a stop after
	// the last movement, not a stop in the previous tool's machining.
	if !matched {
		start = stop
	}
	if start < 0 {
		return
	}
	issue := fmt.Sprintf("程序头归属不确定，须复核 L%d 至 L%d 换刀前的停机、冷却和设置，单选可能遗漏原指令", start+1, c.at+1)
	if stop >= 0 {
		issue += fmt.Sprintf("，请检查 L%d M00", stop+1)
	}
	for _, i := range []int{start, c.at} {
		p.steps[i].issues = append(p.steps[i].issues, issue)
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
