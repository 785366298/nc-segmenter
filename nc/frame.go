package nc

import "fmt"

// checkFrames distinguishes incomplete outer framing (review required) from
// internal or ambiguous boundaries (never strip/recompile). Comments and
// whitespace outside the frame do not make a valid delimiter internal.
func (p *Program) checkFrames() ([]string, error) {
	var issues []string
	reject := func(line int, reason string) {
		if p.structural == "" {
			p.structural = fmt.Sprintf("L%d %s", line, reason)
		}
	}
	var opening, closing, firstBad, comment int
	started, ended, programID := false, false, false
	seenBlock := false
	for i, l := range p.lines {
		n := i + 1
		if l.openComment && l.startedComment {
			comment = n
		}
		if l.Bad && firstBad == 0 {
			firstBad = n
		}
		if insignificant(l) {
			continue
		}
		if closing != 0 {
			reject(closing, "程序内部出现 %，不能安全重编")
		}
		frames := 0
		for _, w := range l.Words {
			if framing(w) {
				frames++
			}
		}
		if l.Percent && len(l.Words) > 0 {
			reject(n, "程序边界不明确，% 与指令或行号混写，不能安全重编")
		} else if frames > 1 || (frames > 0 || l.Percent) && (l.Bad || l.Macro || l.Sub) {
			reject(n, "程序边界不明确，不能安全重编")
		}
		if l.Percent {
			if !seenBlock && opening == 0 {
				opening = n
			} else {
				closing = n
			}
			continue
		}
		seenBlock = true
		if ended {
			reject(n, "终止指令后仍有程序，禁止移除内部边界")
		}
		if l.any("O") {
			if programID || started {
				reject(n, "多个程序或内嵌 O 号，不能安全重编")
			}
			programID = true
		}
		started = started || l.any("GMTSFXYZHD")
		ended = ended || l.has('M', 30) || l.has('M', 2)
	}
	last := len(p.lines)
	if p.lines[last-1].openComment {
		reject(comment, "注释未闭合，安全尾可能失效")
	}
	if !started {
		if p.structural != "" {
			return nil, fmt.Errorf("%s", p.structural)
		}
		if firstBad != 0 {
			if b := p.lines[firstBad-1].invalidInteger; b != 0 {
				return nil, fmt.Errorf("L%d %c 字不是有效整数，未识别到程序指令", firstBad, b)
			}
		}
		return nil, fmt.Errorf("L%d 没有可识别的程序指令", max(firstBad, 1))
	}
	if p.structural != "" {
		issues = append(issues, p.structural)
	}
	if opening != 0 && closing == 0 {
		issues = append(issues, fmt.Sprintf("L%d 文件末尾缺少 %% 边界，程序可能截断", last))
	} else if opening == 0 && closing != 0 {
		issues = append(issues, fmt.Sprintf("L%d 只有结束 %% 边界，缺少起始 %%", closing))
	}
	if !ended && (opening != 0 || closing != 0 || programID) {
		issues = append(issues, fmt.Sprintf("L%d 程序边界缺少 M02/M30，可能截断", last))
	}
	return issues, nil
}
