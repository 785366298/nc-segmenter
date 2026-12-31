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

// After importing independent files a complete generated modal prologue
// can follow a previous tail. Associate that prologue with its own change,
// without moving any source lines or manufacturing a new cut.
func (p *Program) attachHeads(cuts []change) {
	for i := 1; i < len(cuts); i++ {
		c := &cuts[i]
		first := cuts[i-1].end + 1
		st := p.steps[c.start].before
		head := p.modalHead(st, "")
		at := p.matchBefore(first, c.start, head)
		if at <= 0 || p.lines[at-1].openComment {
			continue
		}
		end := at
		if end > first && blockText(p.lines[end-1]) == "M01" {
			end--
		}
		if p.matchBefore(first, end, p.tailAt(st.SafeZ)) >= 0 {
			c.start = at
			c.hasHead = true
		}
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
	lastRetract := ""
	for _, l := range p.lines[first:end] {
		if !l.any("XYZ") {
			continue
		}
		if l.has('G', 0) && l.has('G', 90) && l.any("Z") && !l.any("XY") {
			if lastRetract != "" {
				s.repeated = true
				s.tailNotice = lastRetract
				return
			}
			lastRetract = l.Raw
		} else {
			lastRetract = ""
		}
	}
	s.tailNotice = lastRetract
}
