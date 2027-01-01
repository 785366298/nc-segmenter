package nc

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Program struct {
	name          string
	fileNumber    int // one-based position in the original batch, or zero until Prepare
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
	OperationEncoding                     string // generated placeholders are UTF-8
	Encoding                              string // encoding of the complete source file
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
	start, at, end, tool int // indexes inclusive
	preload              bool
	restoreMotion        bool // a checked word depends on motion before T
	setup                modalSetup
	ambiguity, barrier   string
}
type segment struct {
	Card
	firstChange  change
	head, resume []string
	insertAfter  int // last source line before post-change restoration, zero based
	insertError  string
	tailLine     int
	repeated     int // source line in an existing pair of rapid Z moves
	lastRetract  int // final source movement, if it is a rapid absolute Z
}

func (p *Program) Name() string     { return p.name }
func (p *Program) Dialect() Dialect { return p.dialect }

func (p *Program) sourceLabel() string {
	if p.fileNumber == 0 {
		return p.name
	}
	return fmt.Sprintf("文件 %02d  %s", p.fileNumber, p.name)
}

// Encoding reports the encoding selected from the complete source file.
// An empty value means the source is ASCII.
func (p *Program) Encoding() string { return p.encoding }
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

func selectedTool(l Line) int {
	if l.toolWords == 0 || l.Bad || l.Macro || l.Sub {
		return 0
	}
	// T words are validated unsigned integers. Repetitions of one
	// positive number select it once, irrespective of leading zeros.
	tool := 0
	for _, w := range l.Words {
		if w.Letter != 'T' {
			continue
		}
		n := int(w.Value)
		if n <= 0 || tool != 0 && n != tool {
			return 0
		}
		tool = n
	}
	return tool
}

func nextBlock(ls []Line, i int) int {
	for i < len(ls) && insignificant(ls[i]) {
		i++
	}
	return i
}

// Include malformed and conditional T candidates so selectedTool can
// flag ambiguity. Never absorb a block carrying other instructions.
func toolOnly(l Line) bool {
	if l.toolWords == 0 {
		return false
	}
	for _, w := range l.Words {
		if w.Letter != 'N' && w.Letter != 'T' {
			return false
		}
	}
	return true
}

// Resolve the tool first so that advance can record it at the end of the
// change. Whether an earlier T can travel with M06 needs the modal snapshots.
func changes(ls []Line) []change {
	var out []change
	firstT := -1
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		if l.toolWords > 0 && firstT < 0 {
			firstT = i
		}
		if !l.has('M', 6) {
			continue
		}
		c := change{start: i, at: i, end: i}
		if firstT < 0 {
			// M06 followed by T on the next executable line.
			j := nextBlock(ls, i+1)
			if j < len(ls) && ls[j].toolWords > 0 && !ls[j].has('M', 6) && !ls[j].any("XYZ") {
				firstT, c.end = j, j
			}
		}
		conflict := -1
		if firstT >= 0 {
			c.start = min(firstT, c.at)
			c.tool = selectedTool(ls[firstT])
			for j := firstT + 1; j <= c.at; j++ {
				if ls[j].toolWords > 0 && (c.tool == 0 || selectedTool(ls[j]) != c.tool) {
					conflict, c.tool = j, 0
					break
				}
			}
		}
		if l.Bad || l.Macro || l.Sub {
			c.tool = 0
		}
		mixed := c.end > c.at && ls[c.end].any("GM")
		// After selection, only adjacent T-only blocks can repeat it.
		// Leave a selection immediately before a bare M06 for that change.
		for c.tool > 0 && !mixed {
			j := nextBlock(ls, c.end+1)
			if j == len(ls) || !toolOnly(ls[j]) {
				break
			}
			if next := nextBlock(ls, j+1); next < len(ls) && ls[next].has('M', 6) && ls[next].toolWords == 0 {
				break
			}
			if selectedTool(ls[j]) != c.tool {
				conflict, c.tool, c.end = j, 0, j
				break
			}
			c.end = j
		}
		i = c.end
		if c.tool == 0 || mixed {
			where := fmt.Sprintf("L%d M06", c.at+1)
			if conflict >= 0 {
				where += fmt.Sprintf("，L%d 与 L%d 的 T 字冲突", firstT+1, conflict+1)
			} else if firstT >= 0 && firstT != c.at {
				where += fmt.Sprintf("，L%d 的 T 字", firstT+1)
			}
			c.ambiguity = where + "，换刀或预选刀不明确，须核对"
		}
		firstT = -1
		out = append(out, c)
	}
	return out
}

// Only already effective, non-moving modal words may bridge T and M06.
// Check each block separately so a change and a later reset cannot cancel out.
func (p *Program) checkChangeLine(c *change, i int) bool {
	l := p.lines[i]
	if insignificant(l) {
		return true
	}
	if l.Bad || l.Macro || l.Sub || l.Percent {
		return false
	}
	s := p.steps[i].before
	if s.Uncertain || p.steps[i].rigid || len(p.steps[i].issues) > 0 {
		return false
	}
	// Inspect the full block so the order of a conflicting word and
	// a motion word cannot change what an approved export restores.
	valid := true
	for _, w := range l.Words {
		if w.Letter == 'N' || w.Letter == 'T' || i == c.at && w.Letter == 'M' && w.Value == 6 {
			continue
		}
		switch w.code() {
		case s.Distance, s.Plane, s.Work, s.Units, s.FeedMode, s.Return, s.Radius, s.Length:
		case s.Motion:
			c.restoreMotion = true
		case "G80":
			// Keep a real cancellation visible even on risk-approved
			// readback. The generated head would otherwise hide it.
			c.restoreMotion = true
			if s.Cycle != "G80" || s.Motion != "" {
				valid = false
			}
		default:
			valid = false
		}
	}
	return valid
}

func (p *Program) resolveStarts(cuts []change) {
	ls := p.lines
	for i := range cuts {
		c := &cuts[i]
		// Apply the same test to a repeated selection on the M06
		// block, ignoring only M06 itself. Do not move the selection
		// or detach its original words from the new tool.
		line := c.at
		if ls[line].toolWords == 0 && c.end > line {
			// M06 followed by T on the next executable block.
			line = nextBlock(ls, line+1)
		}
		repeated := ls[line].toolWords > 1 || line == c.at && c.start < c.at && ls[line].toolWords > 0
		if c.tool > 0 && repeated && !p.checkChangeLine(c, line) {
			p.steps[line].issues = append(p.steps[line].issues, "重申同号 T 夹带状态字或其他指令，须复核预选刀及换刀顺序")
		}
		for j := c.start; j < c.at; j++ {
			if !p.checkChangeLine(c, j) {
				if c.ambiguity == "" {
					c.ambiguity = fmt.Sprintf("L%d M06，L%d 的 T 字，换刀或预选刀不明确，须核对 L%d 的指令和状态", c.at+1, c.start+1, j+1)
				}
				c.start, c.preload = c.at, c.tool > 0
				break
			}
		}
		// If the change follows ')' on the same line, keep the entire
		// comment with it. Never split an executable block in two.
		block := c.start
		for c.start > 0 && ls[c.start-1].openComment {
			if !insignificant(ls[c.start-1]) {
				label := "刀号待定"
				if c.tool > 0 {
					label = fmt.Sprintf("T%02d", c.tool)
				}
				c.barrier = fmt.Sprintf("L%d 原指令与 L%d 的换刀块（%s，L%d M06）由跨行注释相连，无法按完整行保真切分，锁定为整段", c.start, block+1, label, c.at+1)
				break
			}
			c.start--
		}
	}
}

func (cfg Config) Analyze(name string, data []byte, choice Dialect, safeZ string) (*Program, error) {
	return cfg.AnalyzeFile(0, name, data, choice, safeZ)
}

// AnalyzeFile preserves a positive fileNumber from the original batch,
// even when earlier files have no selected segments. Zero uses the one-based
// input position in Prepare, as in Analyze. Negative numbers are rejected
// before parsing. Prepare rejects duplicate final file numbers.
func (cfg Config) AnalyzeFile(fileNumber int, name string, data []byte, choice Dialect, safeZ string) (*Program, error) {
	if fileNumber < 0 {
		return nil, fmt.Errorf("文件序号不能为负数（收到 %d）。0 表示自动编号，原文件序号从 1 开始", fileNumber)
	}
	p := &Program{name: filepath.Base(name), fileNumber: fileNumber, lines: Parse(data), eol: "\n", bom: strings.HasPrefix(string(data), bom)}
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
		if k < len(cuts) && i >= cuts[k].at {
			// Install the tool as soon as M06 and its T are both present.
			// A subsequent repetition must not arm another preselection.
			if i == cuts[k].end || l.toolWords > 0 {
				st.Tool, st.Pending = cuts[k].tool, 0
			}
			if i == cuts[k].end {
				k++
			}
		}
	}
	p.steps[len(p.lines)].before = st
	p.resolveStarts(cuts)
	p.attachHeads(cuts)
	if len(cuts) == 0 {
		cuts = []change{{at: -1, end: -1}}
		global = append(global, fmt.Sprintf("L1–L%d 无明确 M06 换刀，整份保留", len(p.lines)))
	}
	counts := map[int]int{}
	for j := 0; j < len(cuts); {
		first := cuts[j]
		counts[first.tool]++
		start := first.start
		if j == 0 {
			start = 0
		}
		item := segment{Card: Card{Number: len(p.segments) + 1, Tool: first.tool, Occurrence: counts[first.tool], First: start + 1, Start: p.steps[start].before, Encoding: p.encoding}, firstChange: first}
		item.Issues = append(item.Issues, global...)
		if first.ambiguity != "" {
			item.Issues = append(item.Issues, first.ambiguity)
		}
		j++
		for ; j < len(cuts); j++ {
			x := p.steps[cuts[j].start].before
			if !globalLock && cuts[j].barrier == "" && !x.cycleOn() && !x.radiusOn() && !x.lengthOn() && cuts[j].tool > 0 && cuts[j-1].tool > 0 {
				break
			}
			if cuts[j].tool == 0 || cuts[j].barrier != "" {
				item.Tool = 0
			}
			counts[cuts[j].tool]++
			item.Locked = true
			if cuts[j].ambiguity != "" {
				item.Issues = append(item.Issues, cuts[j].ambiguity)
			}
			reason := cuts[j].barrier
			if reason == "" {
				reason = fmt.Sprintf("L%d 换刀跨循环、补偿、宏、子程序或边界不明确，锁定为整段", cuts[j].at+1)
			}
			item.Issues = append(item.Issues, reason)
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
		item.OperationEncoding = p.encoding
		if item.Operation == "" {
			item.Operation, item.OperationEncoding = "未命名", "UTF-8"
		}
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
			// The physical line break can also fall inside the OP: tag.
			if upper(c[0]) == 'O' {
				tag, name, ok := strings.Cut(c[1:], ":")
				if ok && strings.EqualFold(strings.Trim(tag, " \t"), "P") {
					return strings.Trim(name, " \t")
				}
			}
			if first == "" {
				first = c
			}
		}
	}
	return first
}
