package nc

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Program struct {
	name          string
	dialect       Dialect
	profile       profile
	lines         []Line
	steps         []step // one before each line, plus EOF
	segments      []segment
	eol, encoding string
	bom, finalNL  bool
	structural    string
}
type Card struct {
	Number, Tool, Occurrence, First, Last int // one-based inclusive
	Operation                             string
	Estimate
	Start, End State
	Issues     []string
	Locked     bool
}

func (c Card) Red() bool { return len(c.Issues) > 0 }

func (c Card) ToolLabel() string {
	if c.Tool <= 0 {
		return "刀号待定"
	}
	return fmt.Sprintf("T%02d 第%d次", c.Tool, c.Occurrence)
}

type change struct {
	start, at, end, tool   int // indexes inclusive
	preload, ambiguous     bool
	insideComment, hasHead bool
}
type segment struct {
	Card
	firstChange  change
	head, resume []string
	resumeError  string
	tailLine     int
	repeated     bool
	tailNotice   string
}

func (p *Program) Name() string     { return p.name }
func (p *Program) Dialect() Dialect { return p.dialect }
func (p *Program) Cards() []Card {
	out := make([]Card, len(p.segments))
	for i, s := range p.segments {
		out[i] = s.Card
		out[i].Issues = append([]string(nil), s.Issues...)
	}
	return out
}
func (p *Program) BeforeLine(n int) (State, bool) {
	if n < 1 || n > len(p.steps) {
		return State{}, false
	}
	return p.steps[n-1].before, true
}
func (p *Program) Original(n int) string {
	if n < 1 || n > len(p.segments) {
		return ""
	}
	s := p.segments[n-1]
	var b strings.Builder
	for _, l := range p.lines[s.First-1 : s.Last] {
		b.WriteString(l.Raw)
		b.WriteString(l.EOL)
	}
	return b.String()
}

func insignificant(l Line) bool {
	if l.Bad || l.Sub || l.Macro || l.Percent {
		return false
	}
	for _, w := range l.Words {
		if w.Letter != 'N' {
			return false
		}
	}
	return true
}

// A skipped or conflicting cancellation does not prove a safe boundary.
func uncertainBoundary(l Line) bool {
	if l.Bad && (l.has('G', 80) || l.has('G', 40) || l.has('G', 49) || l.has('M', 6)) {
		return true
	}
	if l.has('G', 80) {
		for _, w := range l.Words {
			if w.Letter == 'G' && cycle(w.Value) {
				return true
			}
		}
	}
	return l.has('G', 40) && (l.has('G', 41) || l.has('G', 42)) ||
		l.has('G', 49) && (l.has('G', 43) || l.has('G', 44))
}

func changes(ls []Line) []change {
	var out []change
	pending, prev := -1, -1
	ambiguous := false
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		if insignificant(l) {
			continue
		}
		hasT := l.toolWords > 0
		if !l.has('M', 6) {
			if hasT {
				ambiguous = pending >= 0
				pending = i
			}
			prev = i
			continue
		}
		c := change{start: i, at: i, end: i, ambiguous: ambiguous || l.Bad}
		toolLine := i
		switch {
		case hasT:
			if pending >= 0 {
				c.ambiguous = true
			}
		case pending >= 0:
			toolLine = pending
			if pending == prev && !ls[pending].any("XYZGM") {
				c.start = pending
			} else {
				c.preload = true
				c.ambiguous = true
			}
		default:
			j := i + 1
			for j < len(ls) && insignificant(ls[j]) {
				j++
			}
			if j < len(ls) && !ls[j].has('M', 6) && !ls[j].any("XYZ") {
				if ls[j].toolWords > 0 {
					c.end = j
					toolLine = j
					c.ambiguous = c.ambiguous || ls[j].Bad || ls[j].any("GM")
					i = j
				}
			}
		}
		if ls[toolLine].toolWords == 1 {
			t, _ := ls[toolLine].get('T')
			c.tool = int(t.Value)
		}
		if c.tool <= 0 {
			c.ambiguous = true
		}
		// If the change follows ')' on the same line, keep the entire
		// comment with it. Never split an executable block in two.
		for c.start > 0 && ls[c.start-1].openComment {
			if !insignificant(ls[c.start-1]) {
				c.insideComment = true
				break
			}
			c.start--
		}
		pending = -1
		ambiguous = false
		prev = i
		out = append(out, c)
	}
	return out
}

func (cfg Config) Analyze(name string, data []byte, choice Dialect, safeZ string) (*Program, error) {
	p := &Program{name: filepath.Base(name), lines: Parse(data), eol: "\n", bom: strings.HasPrefix(string(data), bom)}
	if len(p.lines) == 0 {
		return nil, fmt.Errorf("空程序")
	}
	if safeZ != "" && !validHeight(safeZ) {
		return nil, fmt.Errorf("安全 Z 必须是普通十进制数（原单位）")
	}
	global, err := p.checkFrames()
	if err != nil {
		return nil, err
	}
	detected := cfg.detect(p.lines)
	if choice == Unknown {
		choice = detected
	}
	prof, ok := cfg.profiles[choice]
	if !ok {
		return nil, fmt.Errorf("方言不确定，请明确选择发那科或三菱")
	}
	if detected != "" && detected != choice {
		return nil, fmt.Errorf("所选系统与特征冲突")
	}
	p.profile, p.dialect = prof, choice
	p.finalNL = p.lines[len(p.lines)-1].EOL != ""
	if p.lines[0].EOL != "" {
		p.eol = p.lines[0].EOL
	}
	if !utf8.Valid(data) {
		p.encoding = "GBK"
	} else {
		for _, b := range data {
			if b >= 128 {
				p.encoding = "UTF-8"
				break
			}
		}
	}
	cuts := changes(p.lines)
	p.steps = make([]step, len(p.lines)+1)
	st := State{SafeZ: safeZ}
	k := 0
	globalLock := p.structural != ""
	for i, l := range p.lines {
		if l.Sub || l.Macro || uncertainBoundary(l) {
			globalLock = true
		}
		p.steps[i].before = st
		st, p.steps[i].issues, p.steps[i].rigid = advance(st, l, prof)
		if k < len(cuts) && i == cuts[k].end {
			st.Tool = cuts[k].tool
			st.Pending = 0
			k++
		}
	}
	p.steps[len(p.lines)].before = st
	p.attachHeads(cuts)
	if len(cuts) == 0 {
		cuts = []change{{at: -1, end: -1, ambiguous: true}}
		global = append(global, "无明确 M06 换刀，整份保留")
	}
	counts := map[int]int{}
	for j := 0; j < len(cuts); {
		first := cuts[j]
		counts[first.tool]++
		start := first.start
		if j == 0 {
			start = 0
		}
		item := segment{Card: Card{Number: len(p.segments) + 1, Tool: first.tool, Occurrence: counts[first.tool], First: start + 1, Start: p.steps[start].before}, firstChange: first}
		item.Issues = append(item.Issues, global...)
		if first.ambiguous {
			item.Issues = append(item.Issues, "换刀或预选刀不明确，须核对")
		}
		j++
		for ; j < len(cuts); j++ {
			x := p.steps[cuts[j].start].before
			if !globalLock && !cuts[j].insideComment && !x.cycleOn() && !x.radiusOn() && !x.lengthOn() && cuts[j].tool > 0 && cuts[j-1].tool > 0 {
				break
			}
			if cuts[j].tool == 0 {
				item.Tool = 0
			}
			counts[cuts[j].tool]++
			item.Locked = true
			item.Issues = append(item.Issues, fmt.Sprintf("L%d 换刀跨循环、补偿、宏、子程序、注释或边界不明确，锁定为整段", cuts[j].at+1))
		}
		if item.Tool == 0 {
			item.Occurrence = 0
		}
		end := len(p.lines)
		if j < len(cuts) {
			end = cuts[j].start
		}
		item.Last = end
		item.End = p.steps[end].before
		item.Estimate = estimate(p.lines[start:end], p.steps[start:end+1])
		item.Operation = operation(p.lines[start:end])
		p.validate(&item)
		p.setup(&item)
		p.checkTail(&item)
		p.segments = append(p.segments, item)
	}
	return p, nil
}

func validHeight(s string) bool {
	if len(s) == 0 || len(s) > 24 {
		return false
	}
	for i := range s {
		if !digit(s[i]) && s[i] != '.' && !(i == 0 && (s[i] == '-' || s[i] == '+')) {
			return false
		}
	}
	l := Parse([]byte("Z" + s))[0]
	return !l.Bad && len(l.Words) == 1
}
func operation(lines []Line) string {
	var first string
	for _, l := range lines {
		for _, c := range l.Comments {
			c = strings.Trim(c, " \t")
			if c == "" {
				continue
			}
			if strings.HasPrefix(strings.ToUpper(c), "OP:") {
				return strings.Trim(c[3:], " \t")
			}
			if first == "" {
				first = c
			}
		}
	}
	if first == "" {
		return "未命名"
	}
	return first
}
