package nc

import "fmt"

func (p *Program) validate(s *segment) {
	warn := func(m string) { s.Issues = append(s.Issues, m) }
	if s.Start.Uncertain {
		warn("继承了不确定的模态状态")
	}
	if s.Start.cycleOn() || s.Start.radiusOn() || s.Start.lengthOn() {
		warn("段首未闭合")
	}
	if s.Start.SafeZ == "" {
		warn("未指定安全 Z")
	}
	if s.End.cycleOn() {
		warn("固定循环未 G80 取消")
	}
	if s.End.radiusOn() || s.End.lengthOn() {
		warn("半径或刀长补偿未取消")
	}
	if s.End.Pending != 0 {
		warn("段末有未执行的预选刀")
	}
	if s.End.Units == "" || s.End.Work == "" || s.End.Distance == "" || s.End.Plane == "" || s.End.FeedMode == "" || s.End.Length == "" || s.End.Radius == "" || s.End.Cycle == "" {
		warn("结束时模态状态不完整")
	}
	if s.End.Coolant == "" || s.End.Spindle == "" || number(s.End.Feed) <= 0 || number(s.End.Speed) <= 0 {
		warn("主轴、冷却或进给状态缺失")
	}
	moves, length := false, false
	zFrameKnown := false
	for i := s.First - 1; i < s.Last; i++ {
		l := p.lines[i]
		prev := p.steps[i].before
		a := p.steps[i+1].before
		for _, m := range p.steps[i].issues {
			warn(fmt.Sprintf("L%d %s", i+1, m))
		}
		if p.steps[i].rigid {
			warn(fmt.Sprintf("L%d 刚性攻丝须复核同步和机床参数", i+1))
		}
		if l.any("XYZ") {
			moves = true
		}
		if a.lengthOn() && number(a.H) > 0 {
			length = true
		}
		if prev.Units != "" && prev.Units != a.Units {
			warn(fmt.Sprintf("L%d 单位切换，须复核绝对安全 Z", i+1))
		}
		if prev.Work != a.Work || prev.Units != a.Units || l.has('M', 6) || a.cycleOn() {
			zFrameKnown = false
		}
		if l.any("Z") && a.Z.Known {
			zFrameKnown = true
		}
		if l.any("Z") && a.Z.Known && a.SafeZ != "" && a.Z.Value > number(a.SafeZ) {
			warn(fmt.Sprintf("L%d 已知 Z 高于设定回退高度", i+1))
		}
		if i >= s.firstChange.at && l.has('M', 6) && p.steps[i].before.cycleOn() {
			warn("换刀处循环未取消")
		}
	}
	if !moves {
		warn("未识别到轴运动")
	}
	if !length {
		warn("未识别到本刀有效刀长补偿")
	}
	if !zFrameKnown {
		warn("段末坐标系下缺少可核对的 Z 位置")
	}
}
