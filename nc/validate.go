package nc

import "fmt"

func (p *Program) validate(s *segment) {
	warn := func(m string) { s.Issues = append(s.Issues, m) }
	at := func(n int, m string) { warn(fmt.Sprintf("L%d %s", n, m)) }
	if s.Start.Uncertain {
		at(s.First, "继承了不确定的模态状态")
	}
	if s.Start.cycleOn() || s.Start.radiusOn() || s.Start.lengthOn() {
		at(s.First, "段首未闭合")
	}
	if s.Start.SafeZ == "" {
		warn("未指定安全 Z")
	}
	if s.End.Units == "" || s.End.Work == "" || s.End.Distance == "" || s.End.Plane == "" || s.End.FeedMode == "" || s.End.Length == "" || s.End.Radius == "" || s.End.Cycle == "" {
		at(s.Last, "结束时模态状态不完整")
	}
	if s.End.Coolant == "" || s.End.Spindle == "" || number(s.End.Feed) <= 0 || number(s.End.Speed) <= 0 {
		at(s.Last, "主轴、冷却或进给状态缺失")
	}
	moves, length := false, false
	zLostAt := s.First
	lengthAt, radiusAt, cycleAt, pendingAt := s.First, s.First, s.First, s.First
	for i := s.First - 1; i < s.Last; i++ {
		l := p.lines[i]
		prev := p.steps[i].before
		a := p.steps[i+1].before
		if a.lengthOn() && !prev.lengthOn() {
			lengthAt = i + 1
		}
		if a.radiusOn() && !prev.radiusOn() {
			radiusAt = i + 1
		}
		if a.cycleOn() && !prev.cycleOn() {
			cycleAt = i + 1
		}
		if l.any("T") {
			pendingAt = i + 1
		}
		for _, m := range p.steps[i].issues {
			at(i+1, m)
		}
		if p.encoding == "GBK" && l.protectAddresses() != l.Raw {
			at(i+1, "指令地址前有异常字节，以 [0xHH] 显示，请核对原行和地址")
		}
		if p.steps[i].rigid {
			at(i+1, "刚性攻丝须复核同步和机床参数")
		}
		if l.any("XYZ") {
			moves = true
		}
		if a.lengthOn() && number(a.H) > 0 {
			length = true
		}
		if prev.Units != "" && prev.Units != a.Units {
			at(i+1, "单位切换，须复核绝对安全 Z")
		}
		if !sameZFrame(prev, a) || l.has('M', 6) || prev.Z.Known && !a.Z.Known {
			zLostAt = i + 1
		}
		if l.any("Z") && a.Z.Known && a.SafeZ != "" && a.Z.Value > number(a.SafeZ) {
			at(i+1, "已知 Z 高于设定回退高度")
		}
		if i >= s.firstChange.at && l.has('M', 6) && p.steps[i].before.cycleOn() {
			at(i+1, "换刀处循环未取消")
		}
	}
	if s.End.cycleOn() {
		at(cycleAt, fmt.Sprintf("启用的固定循环未 G80 取消（段末 L%d）", s.Last))
	}
	if s.End.radiusOn() {
		at(radiusAt, fmt.Sprintf("启用的半径补偿未取消（段末 L%d）", s.Last))
	}
	if s.End.lengthOn() {
		at(lengthAt, fmt.Sprintf("启用的刀长补偿未取消（段末 L%d）", s.Last))
	}
	if s.End.Pending != 0 {
		at(pendingAt, fmt.Sprintf("预选刀至段末 L%d 仍未执行", s.Last))
	}
	if !moves {
		at(s.Last, "未识别到轴运动")
	}
	if !length {
		at(s.Last, "未识别到本刀有效刀长补偿")
	}
	if !s.End.Z.Known {
		at(zLostAt, "段末坐标系及刀长补偿下缺少可核对的 Z 位置，须重新确认绝对 Z 后才能判定回退方向")
	}
}
