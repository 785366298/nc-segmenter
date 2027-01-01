package nc

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Only explicitly marked byte ranges come from NC. Everything between them
// (including filenames, headings, warnings and M01 labels) is UTF-8.
type sourceRange struct {
	start, end   int
	program      *Program
	number       int
	commentDepth int
}

type reviewBuilder struct {
	strings.Builder
	sources []sourceRange
}

func (b *reviewBuilder) source(v part, firstLine int, raw string) {
	start := b.Len()
	b.WriteString(raw)
	b.sources = append(b.sources, sourceRange{
		start: start, end: b.Len(), program: v.p, number: v.s.Number,
		commentDepth: v.p.lines[firstLine-1].commentDepth,
	})
}

func (b *reviewBuilder) appendSummary(summary *reviewBuilder) {
	offset := b.Len()
	b.WriteString(summary.String())
	for _, r := range summary.sources {
		r.start += offset
		r.end += offset
		b.sources = append(b.sources, r)
	}
}

// TextDecoder returns UTF-8 without changing line endings. An empty source
// encoding means ASCII. CP936 conversion is supplied by the platform.
// The library checks GBK byte structure independently of conversion.
// A decoder should still report unmappable characters and incomplete output.
type TextDecoder func(raw, encoding string) (string, error)

// All review paths can validate GBK byte structure without a code page table.
// The UI additionally requires the system converter to map every character.
func checkRawLine(raw, encoding string) (string, error) {
	if encoding == "GBK" {
		for i := 0; i < len(raw); i++ {
			if raw[i] <= 0x80 {
				continue
			}
			if raw[i] == 0xff || i+1 >= len(raw) || raw[i+1] < 0x40 || raw[i+1] == 0x7f || raw[i+1] > 0xfe {
				return "", fmt.Errorf("GBK（CP936）字节序列不完整")
			}
			i++
		}
	}
	return raw, nil
}

// An invalid byte outside comments can be the lead of a CP936 pair whose
// second byte is also a parsed address. Escape just that lead for display.
// Walk from the start so a legitimate double-byte character before a word
// is never split. Word offsets exclude letters inside comments.
func (l Line) protectAddresses() string {
	if !l.Bad || len(l.Words) == 0 {
		return l.Raw
	}
	var b strings.Builder
	pos, start := 0, 0
	for _, w := range l.Words {
		for pos < w.Start {
			c := l.Raw[pos]
			pos++
			if c >= 0x81 && c <= 0xfe {
				if pos == w.Start {
					b.WriteString(l.Raw[start : pos-1])
					fmt.Fprintf(&b, "[0x%02X]", c)
					start = pos
				}
				pos++
			}
		}
	}
	if start == 0 {
		return l.Raw
	}
	b.WriteString(l.Raw[start:])
	return b.String()
}

// Only raw Review passes a nil decoder. For display, preserve the converter's
// own diagnostics, but never accept substitutions for malformed source bytes.
func decodeChecked(raw, encoding string, decode TextDecoder) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("含 NUL 字节（0x00），无法完整显示")
	}
	original, structureErr := checkRawLine(raw, encoding)
	if decode == nil {
		return original, structureErr
	}
	text, err := decode(raw, encoding)
	if err != nil {
		return "", err
	}
	if structureErr != nil {
		return "", structureErr
	}
	return text, nil
}

func renderLine(l Line, encoding string, decode TextDecoder) (string, error) {
	text, err := decodeChecked(l.Raw, encoding, decode)
	if err != nil || encoding != "GBK" {
		return text, err
	}
	// Always check the unmodified input first, even on risky lines.
	if visible := l.protectAddresses(); visible != l.Raw {
		return decodeChecked(visible, encoding, decode)
	}
	return text, nil
}

// DisplaySegment decodes the original physical lines of the program at call
// entry. Replacing *p inside decode affects only subsequent calls. NUL and
// malformed GBK fail the same checks as Review, even with a tolerant decoder.
// On error it returns no partial detail. Reading details never authorizes an export.
func (p *Program) DisplaySegment(number int, decode TextDecoder) (string, error) {
	if decode == nil {
		return "", fmt.Errorf("缺少显示检查")
	}
	if p == nil {
		return "", fmt.Errorf("缺少程序")
	}
	// The private segment and line slices are read-only after analysis.
	// Copy their headers and the source metadata before calling user code.
	snapshot := *p
	if number < 1 || number > len(snapshot.segments) {
		return "", fmt.Errorf("段号越界")
	}
	var b strings.Builder
	if err := snapshot.renderSegment(number, decode, &b); err != nil {
		return "", err
	}
	return b.String(), nil
}

func (p *Program) renderSegment(number int, decode TextDecoder, b *strings.Builder) error {
	s := p.segments[number-1]
	for i := s.First - 1; i < s.Last; i++ {
		l := p.lines[i]
		text, err := renderLine(l, p.encoding, decode)
		if err != nil {
			return fmt.Errorf("%s  段%02d  L%d  %w", p.sourceLabel(), number, i+1, err)
		}
		if b != nil {
			b.WriteString(text)
			b.WriteString(l.EOL)
		}
	}
	return nil
}

func (p *exportPlan) checkSources(decode TextDecoder) error {
	for _, v := range p.selected {
		if err := v.p.renderSegment(v.s.Number, decode, nil); err != nil {
			return err
		}
	}
	return nil
}

// ReviewForDisplay issues a ticket only after the selected originals,
// complete proposed files, summary and final display have all succeeded.
// The same NUL and GBK checks as Review apply regardless of decoder policy.
// Starting a display attempt revokes prior tickets across all copies, even
// if the attempt fails. Only another successful display can restore access.
func (p *Preview) ReviewForDisplay(decode TextDecoder, show func(string) error) (Ticket, error) {
	if p == nil || p.exportPlan == nil {
		return Ticket{}, fmt.Errorf("缺少导出计划")
	}
	// Caller callbacks can replace *p or start another review. Keep every
	// stage on the same plan, and recheck the binding before and after show.
	plan := p.exportPlan
	previous := plan.active.Load()
	attempt := &reviewAttempt{display: true}
	if previous == nil || !plan.active.CompareAndSwap(previous, attempt) {
		return Ticket{}, fmt.Errorf("预览已失效或已提交")
	}
	if decode == nil || show == nil {
		return Ticket{}, fmt.Errorf("预览已提交或缺少显示检查")
	}
	if err := plan.checkSources(decode); err != nil {
		return Ticket{}, err
	}
	for _, out := range plan.outputs {
		if _, err := decodeChecked(out.Content, plan.enc[out.Name], decode); err != nil {
			return Ticket{}, fmt.Errorf("%s  拟输出正文  %w", out.Name, err)
		}
	}
	text, err := plan.renderReview(func(l Line, encoding string) (string, error) {
		return renderLine(l, encoding, decode)
	})
	if err != nil {
		return Ticket{}, err
	}
	ticket := Ticket{preview: p, plan: plan, attempt: attempt, displayed: text}
	if !ticket.current() {
		return Ticket{}, fmt.Errorf("预览已变更，请重新预览并确认")
	}
	if err := show(text); err != nil {
		return Ticket{}, err
	}
	if !ticket.current() {
		return Ticket{}, fmt.Errorf("预览已变更，请重新预览并确认")
	}
	return ticket, nil
}

func (p *exportPlan) renderReview(render func(Line, string) (string, error)) (string, error) {
	var b strings.Builder
	pos := 0
	for _, r := range p.sources {
		b.WriteString(p.review[pos:r.start])
		raw := p.review[r.start:r.end]
		// Framing edits and explicit N renumbering can shift words, but
		// preserve the parentheses. Locate addresses in the actual excerpt
		// with the same incoming depth used by the original line in detail.
		for _, l := range parseLines(raw, r.commentDepth, false) {
			text, err := render(l, r.program.encoding)
			if err != nil {
				return "", fmt.Errorf("%s  段%02d  预览摘要  %w", r.program.sourceLabel(), r.number, err)
			}
			b.WriteString(text)
			b.WriteString(l.EOL)
		}
		pos = r.end
	}
	b.WriteString(p.review[pos:])
	return b.String(), nil
}

// A raw Review caller may have no CP936 decoder. Escape every high byte
// from GBK ranges, including runs that are coincidentally valid UTF-8.
func escapeSource(l Line, encoding string) (string, error) {
	raw := l.Raw
	if encoding != "GBK" || strings.IndexFunc(raw, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
		return raw, nil
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c >= 128:
			fmt.Fprintf(&b, "\\x%02X", c)
		case c == '\\':
			b.WriteString("\\\\")
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}
