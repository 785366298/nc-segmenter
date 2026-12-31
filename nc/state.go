package nc

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Axis struct {
	Value float64
	Known bool
}
type State struct {
	Units, Work, Distance, Plane, FeedMode, Return, Motion string
	Tool, Pending                                          int
	H, D, Length, Radius                                   string
	Speed, Spindle, Feed, Coolant, Cycle                   string
	X, Y, Z                                                Axis
	SafeZ                                                  string
	Uncertain                                              bool
	cycleStartKnown                                        bool
}
type step struct {
	before State
	issues []string
	rigid  bool
}

func (s State) cycleOn() bool  { return s.Cycle != "" && s.Cycle != "G80" }
func (s State) lengthOn() bool { return s.Length == "G43" || s.Length == "G44" }
func (s State) radiusOn() bool { return s.Radius == "G41" || s.Radius == "G42" }
func (s State) axes() [3]Axis  { return [3]Axis{s.X, s.Y, s.Z} }

// A cut can only use the old position when both endpoints refer to the
// same coordinates and the same effective tool length.
func sameZFrame(a, b State) bool {
	// H is already validated as unsigned decimal by the lexer. Keep the
	// original text in State for snapshots and output.
	return a.Work == b.Work && a.Units == b.Units && a.Length == b.Length &&
		(!a.lengthOn() || strings.TrimLeft(a.H, "0") == strings.TrimLeft(b.H, "0"))
}

func number(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }
func cycle(g float64) bool {
	// Retain the lock for controller-specific variants until explicit G80.
	n := math.Trunc(g)
	return n == 73 || n == 74 || n == 76 || n >= 81 && n <= 89
}

// Center offsets are relative to the start and must define a nonzero
// radius in the selected plane. R arcs also need a realizable chord.
func arcIssue(l Line, start, end State) string {
	const invalid = "圆弧缺少有效的平面内圆心或半径，须核对平面、I/J/K 和 R"
	var u, v int
	var normal byte
	switch end.Plane {
	case "G17":
		u, v, normal = 0, 1, 'K'
	case "G18":
		u, v, normal = 0, 2, 'J'
	case "G19":
		u, v, normal = 1, 2, 'I'
	default:
		return invalid
	}
	// The decimal spelling can be nonzero even if float64 underflows.
	if w, ok := l.get(normal); ok && strings.ContainsAny(w.Text, "123456789") {
		return fmt.Sprintf("圆弧 %s 平面外圆心字 %c%s 非零，须核对加工平面和圆心", end.Plane, normal, w.Text)
	}
	a, b := start.axes(), end.axes()
	if !a[u].Known || !a[v].Known || !b[u].Known || !b[v].Known || !sameZFrame(start, end) {
		return invalid
	}
	du, dv := b[u].Value-a[u].Value, b[v].Value-a[v].Value
	// Allow for floating point arithmetic only. Do not assume a
	// particular controller's permissible radius error or R priority.
	// Subtracting two large absolute coordinates can lose precision
	// relative to a small arc. Include the spacing at that magnitude.
	scale := max(math.Abs(a[u].Value), math.Abs(a[v].Value), math.Abs(b[u].Value), math.Abs(b[v].Value))
	roundoff := 4 * (math.Nextafter(scale, math.Inf(1)) - scale)
	if r, ok := l.get('R'); ok {
		if r.Value == 0 || l.any("IJK") {
			return invalid
		}
		chord := math.Hypot(du, dv)
		diameter := 2 * math.Abs(r.Value)
		if chord > 0 && chord <= diameter*(1+1e-12)+roundoff {
			return ""
		}
		return invalid
	}
	i, _ := l.get("IJK"[u])
	j, _ := l.get("IJK"[v])
	from := math.Hypot(i.Value, j.Value)
	to := math.Hypot(du-i.Value, dv-j.Value)
	if from > 0 && to > 0 && math.Abs(from-to) <= from*1e-12+roundoff {
		return ""
	}
	return invalid
}

func advance(s State, l Line, p profile) (State, []string, bool) {
	old := s
	var warnings []string
	fail := func(msg string) { warnings = append(warnings, msg); s.Uncertain = true }
	if l.invalidInteger != 0 {
		fail(fmt.Sprintf("%c 字不是有效整数，原行保留", l.invalidInteger))
	} else if l.Bad {
		fail("无法解析或含条件跳段")
	}
	if l.toolWords > 0 {
		s.Pending = selectedTool(l)
		if l.toolWords > 1 && s.Pending == 0 {
			fail("同一行有多个 T 字，无法确认同一刀号，刀号待定")
		}
	}
	if l.Macro || l.Sub {
		fail("宏或子程序依赖，须核查完整程序")
	}
	seen := map[string]bool{}
	set := func(k string, ptr *string, v string) {
		if seen[k] {
			fail("同组指令冲突 " + k)
		}
		seen[k] = true
		*ptr = v
	}
	rigid := false
	for _, w := range l.Words {
		k, v := w.Letter, w.Value
		if strings.IndexByte("NHDSFXYZOIJKRPQL", k) >= 0 {
			if seen[string(k)] {
				fail("重复地址 " + string(k))
			}
			seen[string(k)] = true
		}
		// Classify each word separately. A rigid word earlier in this
		// block cannot account for a different cycle variant.
		var declaredRigid, otherRigid bool
		if k == 'G' || k == 'M' {
			code := w.code()
			declaredRigid = hasString(p.Rigid, code)
			if declaredRigid {
				rigid = true
			} else if hasString(p.otherRigid, code) {
				otherRigid = true
				warnings = append(warnings, "所选系统未声明刚性指令 "+code+"，须复核方言和同步要求")
			}
		}
		switch k {
		case 'T':
			if v <= 0 {
				fail("刀号无效")
			}
		case 'H':
			s.H = w.Text
		case 'D':
			s.D = w.Text
		case 'S':
			s.Speed = w.Text
			if v < 0 {
				fail("负转速")
			}
		case 'F':
			s.Feed = w.Text
			if v <= 0 {
				fail("进给无效")
			}
		case 'M':
			switch v {
			case 0, 1, 2, 30, 98, 99, 198:
			case 3, 4, 5:
				set("主轴", &s.Spindle, w.code())
			case 6:
				if seen["M6"] {
					fail("重复换刀")
				}
				seen["M6"] = true
			case 7, 8, 9:
				set("冷却", &s.Coolant, w.code())
			default:
				if !declaredRigid {
					fail("未知 M 指令 " + w.code())
				}
			}
		case 'G':
			switch v {
			case 0, 1, 2, 3:
				set("运动", &s.Motion, w.code())
			case 17, 18, 19:
				set("平面", &s.Plane, w.code())
			case 20, 21:
				set("单位", &s.Units, w.code())
			case 40, 41, 42:
				set("半径补偿", &s.Radius, w.code())
			case 43, 44, 49:
				set("长度补偿", &s.Length, w.code())
			case 54, 55, 56, 57, 58, 59:
				set("工件坐标", &s.Work, w.code())
			case 80:
				set("循环", &s.Cycle, "G80")
				if !seen["运动"] {
					s.Motion = ""
				}
			case 90, 91:
				set("距离", &s.Distance, w.code())
			case 94, 95:
				set("进给模式", &s.FeedMode, w.code())
			case 98, 99:
				set("返回", &s.Return, w.code())
			case 65, 66, 67:
			default:
				if cycle(v) {
					set("循环", &s.Cycle, w.code())
					s.Motion = ""
					if v != math.Trunc(v) && !declaredRigid && !otherRigid {
						fail("未支持的固定循环变体 " + w.code() + "，须复核方言和同步要求")
					}
				} else if v == 5.1 && hasString(p.Features, w.code()) {
					if !l.has('Q', 0) {
						fail("高精度模式状态需人工复核")
					}
				} else if v != 61.1 || !hasString(p.Features, w.code()) {
					fail("未知 G 指令 " + w.code())
				}
			}
		}
	}
	if old.Work != s.Work || old.Units != s.Units {
		s.X = Axis{}
		s.Y = Axis{}
	}
	if !sameZFrame(old, s) {
		s.Z = Axis{}
	}
	if seen["M6"] {
		s.Tool = s.Pending
		s.Pending = 0
		// Registers from the previous tool are not setup evidence for
		// this one. Never infer the new H or D from its tool number.
		if !seen["H"] {
			s.H = ""
		}
		if !seen["D"] {
			s.D = ""
		}
		s.X = Axis{}
		s.Y = Axis{}
		s.Z = Axis{}
		if l.any("XYZ") {
			fail("换刀同行有轴移动")
		}
		if old.cycleOn() || old.lengthOn() || old.radiusOn() || s.cycleOn() || s.lengthOn() || s.radiusOn() {
			fail("换刀时循环或补偿未明确关闭")
		}
		if l.has('M', 3) || l.has('M', 4) {
			fail("换刀与主轴启动同一行，执行顺序不确定")
		}
	}
	if s.lengthOn() && number(s.H) <= 0 {
		fail("本刀未明确有效刀长补偿 H")
	}
	if s.radiusOn() && number(s.D) <= 0 {
		fail("本刀未明确有效半径补偿 D")
	}
	if (l.has('M', 3) || l.has('M', 4)) && number(s.Speed) <= 0 {
		fail("启动主轴时转速未知或为零")
	}
	// The current Z becomes unknown after drilling. Keep the proof of
	// the initial height separately. Switching back to an old frame or
	// writing a new hole depth does not re-establish a positioning Z.
	switch {
	case !s.cycleOn():
		s.cycleStartKnown = false
	case seen["循环"]:
		if !l.any("Z") || !l.any("R") {
			fail("固定循环缺 Z 或 R，不能确定孔底或返回面")
		}
		s.cycleStartKnown = old.Z.Known && sameZFrame(old, s)
		if !s.cycleStartKnown {
			fail("固定循环起始高度未知")
		}
	default:
		s.cycleStartKnown = old.cycleStartKnown && sameZFrame(old, s)
		if !s.cycleStartKnown && l.any("XYZ") {
			fail("固定循环续孔起始高度未知，须核对刀长补偿、工件坐标和返回高度")
		}
	}
	if s.Cycle == "G83" && (seen["循环"] || seen["Q"]) {
		if q, ok := l.get('Q'); !ok || q.Value <= 0 {
			fail("G83 深孔循环缺少有效的每次进刀量，Q 必须为正数")
		}
	}
	if s.cycleOn() && seen["运动"] {
		fail("循环内出现运动模式，须明确 G80")
	}
	for i, a := range []*Axis{&s.X, &s.Y, &s.Z} {
		w, ok := l.get("XYZ"[i])
		if !ok {
			continue
		}
		switch {
		case s.cycleOn() && i == 2:
			*a = Axis{}
		case s.Distance == "G90":
			*a = Axis{w.Value, true}
		case s.Distance == "G91" && a.Known:
			a.Value += w.Value
		default:
			*a = Axis{}
			fail("轴位置未知，不能推算增量或绝对位置")
		}
	}
	if s.cycleOn() {
		s.Z = Axis{}
	}
	arc := s.Motion == "G2" || s.Motion == "G3"
	motionBlock := l.any("XYZ") || arc && l.any("IJKR") || s.cycleOn() && seen["循环"]
	// A plane selection needs review even if G17 or G80 comes before
	// the next hole. Keep checking each hole under its effective plane.
	if s.cycleOn() && s.Plane != "G17" && (seen["平面"] || motionBlock) {
		fail("非 XY 平面固定循环，须复核加工轴")
	}
	if motionBlock {
		if s.Distance == "" || s.Plane == "" || s.Work == "" || s.Units == "" || s.FeedMode == "" {
			warnings = append(warnings, "运动前缺单位、平面、坐标系、距离或进给模式")
		}
		if s.Tool <= 0 {
			warnings = append(warnings, "运动前刀号未知")
		}
		if s.Length == "" || s.Radius == "" || s.Cycle == "" {
			warnings = append(warnings, "补偿或循环开关未知")
		}
		if s.Motion == "" && !s.cycleOn() {
			fail("运动方式未知")
		}
		if s.Motion != "G0" || s.cycleOn() {
			if arc {
				if issue := arcIssue(l, old, s); issue != "" {
					fail(issue)
				}
			}
			if !s.cycleOn() && (!old.X.Known || !old.Y.Known || !old.Z.Known || !sameZFrame(old, s)) {
				warnings = append(warnings, "切削起点不完整")
			}
			if number(s.Feed) <= 0 || number(s.Speed) <= 0 || (s.Spindle != "M3" && s.Spindle != "M4") || s.Coolant == "" {
				warnings = append(warnings, "切削前缺进给、转速、主轴方向或冷却状态")
			}
			if !s.lengthOn() {
				warnings = append(warnings, "切削前缺有效刀长补偿 H")
			}
			if !s.X.Known || !s.Y.Known || !s.cycleOn() && !s.Z.Known {
				warnings = append(warnings, "切削位置不完整")
			}
		}
		if s.cycleOn() && s.Return == "" {
			warnings = append(warnings, "固定循环返回方式未知")
		}
	}
	return s, warnings, rigid
}

type Estimate struct {
	Minutes, MinZ     float64
	TimeKnown, ZKnown bool
}

func (e Estimate) TimeText() string {
	if !e.TimeKnown {
		return "未知"
	}
	if e.Minutes < 0.1 {
		return "估算 <0.1 分"
	}
	return fmt.Sprintf("估算 %.1f 分", e.Minutes)
}
func (e Estimate) ZText() string {
	if !e.ZKnown {
		return "未知"
	}
	return strconv.FormatFloat(e.MinZ, 'f', -1, 64)
}
func estimate(ls []Line, steps []step) Estimate {
	var e Estimate
	timeOK, zOK, cut := true, true, false
	var minimum, compensated State
	for i, l := range ls {
		b, a := steps[i].before, steps[i+1].before
		if a.Uncertain || a.cycleOn() || steps[i].rigid {
			zOK = false
			timeOK = false
		}
		if (a.Motion == "G2" || a.Motion == "G3") && l.any("XYZIJKR") {
			timeOK = false
			if a.Plane != "G17" {
				zOK = false
			}
		}
		cutting := cuttingBlock(l, a)
		if cutting {
			// A new absolute endpoint cannot recover a lost start. This
			// applies to XY-only cuts and center-only full circles too.
			if !b.Z.Known || !a.Z.Known || !sameZFrame(b, a) {
				zOK = false
			}
		}
		// Rapid Z endpoints also contribute to MinZ. Don't compare
		// heights measured under different active length offsets.
		if a.lengthOn() && (l.any("Z") || cutting) {
			if compensated.lengthOn() && !sameZFrame(compensated, a) {
				zOK = false
			}
			compensated = a
		}
		if !l.any("XYZ") {
			continue
		}
		if l.any("Z") {
			if !a.Z.Known || a.Work == "" || a.Units == "" || e.ZKnown && (minimum.Units != a.Units || minimum.Work != a.Work) {
				zOK = false
			}
			if !e.ZKnown || a.Z.Value < e.MinZ {
				// An absolute clearance after G49 can establish the end
				// position. It cannot establish a new low across frames.
				if compensated.lengthOn() && !a.lengthOn() {
					zOK = false
				}
				minimum = a
				e.MinZ = a.Z.Value
				e.ZKnown = true
			}
		}
		if a.Motion == "G0" {
			continue
		}
		if a.Motion != "G1" || a.FeedMode != "G94" || number(a.Feed) <= 0 || !sameZFrame(b, a) {
			timeOK = false
			continue
		}
		dist := 0.0
		for j, u := range b.axes() {
			v := a.axes()[j]
			if !v.Known || !u.Known {
				timeOK = false
				break
			}
			dist = math.Hypot(dist, v.Value-u.Value)
		}
		if dist > 0 {
			cut = true
			e.Minutes += dist / number(a.Feed)
		}
	}
	e.TimeKnown = cut && timeOK && !math.IsInf(e.Minutes, 0)
	// Likewise, a low reached before G43/G44 cannot supply the depth
	// of compensated work. A higher setup clearance is harmless here.
	if compensated.lengthOn() && !sameZFrame(minimum, compensated) {
		zOK = false
	}
	e.ZKnown = e.ZKnown && zOK
	return e
}
