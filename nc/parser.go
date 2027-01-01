// Package nc analyzes synthetic or local three-axis NC programs without
// converting the source encoding. Byte offsets always refer to the raw line.
package nc

import (
	"math"
	"strconv"
	"strings"
)

type Word struct {
	Letter     byte
	Value      float64
	Text       string // original numeric spelling
	Start, End int
}

func (w Word) code() string { return string(w.Letter) + strconv.FormatFloat(w.Value, 'f', -1, 64) }

type Line struct {
	Raw, EOL        string
	Words           []Word
	Comments        []string // complete display text on the closing line
	Percent         bool
	percentAt       int
	commentDepth    int // nesting on entry to this physical line
	openComment     bool
	startedComment  bool // a top-level '(' on this line, even after a ')'
	conditional     bool
	invalidInteger  byte
	toolWords       int
	Macro, Sub, Bad bool
}

func (l Line) get(k byte) (Word, bool) {
	for i := len(l.Words) - 1; i >= 0; i-- {
		if l.Words[i].Letter == k {
			return l.Words[i], true
		}
	}
	return Word{}, false
}
func (l Line) has(k byte, v float64) bool {
	for _, w := range l.Words {
		if w.Letter == k && w.Value == v {
			return true
		}
	}
	return false
}
func (l Line) any(keys string) bool {
	for _, w := range l.Words {
		if strings.IndexByte(keys, w.Letter) >= 0 {
			return true
		}
	}
	return false
}
func digit(b byte) bool { return b >= '0' && b <= '9' }
func blank(b byte) bool { return b == ' ' || b == '\t' }
func upper(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - 32
	}
	return b
}
func skip(s string, i int) int {
	for i < len(s) && blank(s[i]) {
		i++
	}
	return i
}

const bom = "\xef\xbb\xbf"

// Parse does not use Scanner: neither the token size nor UTF-8 validity is
// assumed. A terminal newline belongs to the last physical line.
func Parse(data []byte) []Line {
	return parseLines(string(data), 0, true)
}

// A review excerpt can start inside nested parentheses. Only a complete
// file may have a BOM at the start of the supplied bytes.
func parseLines(s string, depth int, fileStart bool) []Line {
	var lines []Line
	var comment strings.Builder
	for len(s) > 0 {
		raw, eol := s, ""
		if p := strings.IndexByte(s, '\n'); p >= 0 {
			raw, eol = s[:p], "\n"
			if p > 0 && s[p-1] == '\r' {
				raw, eol = raw[:p-1], "\r\n"
			}
		}
		l := Line{Raw: raw, EOL: eol, Bad: strings.ContainsAny(raw, "\x00\r"), commentDepth: depth}
		i := 0
		if fileStart && len(lines) == 0 && strings.HasPrefix(raw, bom) {
			i = len(bom)
		}
		depth = lex(&l, i, depth, &comment)
		l.openComment = depth != 0
		lines = append(lines, l)
		s = s[len(raw)+len(eol):]
	}
	return lines
}

// Join nonempty pieces of a multiline comment for display only. Trim
// indentation at the join and leave both Raw and EOL byte-exact.
func appendCommentPart(comment *strings.Builder, part string) {
	part = strings.Trim(part, " \t")
	if part == "" {
		return
	}
	if comment.Len() > 0 {
		comment.WriteByte(' ')
	}
	comment.WriteString(part)
}

func lex(l *Line, i, depth int, comment *strings.Builder) int {
	s := l.Raw
	for i < len(s) {
		b := upper(s[i])
		switch {
		case depth > 0 || b == '(':
			// Carry the nesting depth across lines. Only EOF can prove
			// that a comment was left open.
			start := i
			if depth == 0 {
				l.startedComment = true
				i++
				start++
				depth++
			}
			for i < len(s) && depth > 0 {
				switch s[i] {
				case '(':
					depth++
				case ')':
					depth--
				}
				i++
			}
			if depth != 0 {
				appendCommentPart(comment, s[start:i])
				// A framing percent sharing a physical line with executable
				// words is never a removable outer delimiter.  Keep the
				// unterminated comment state for the following line, but do
				// not return before marking the mixed block bad.  Returning
				// here used to let `%G0X... (comment` pass as a plain frame.
				if l.Percent && len(l.Words) > 0 {
					l.Bad = true
				}
				return depth
			}
			text := s[start : i-1]
			if l.commentDepth > 0 && start == 0 {
				appendCommentPart(comment, text)
				text = comment.String()
				comment.Reset()
			}
			l.Comments = append(l.Comments, text)
			continue
		case blank(b):
			i++
			continue
		case b == '/' && (len(l.Words) == 0 || len(l.Words) == 1 && l.Words[0].Letter == 'N'):
			// The block may execute. Keep its features for detection but
			// never treat its state transitions as unconditional evidence.
			l.conditional, l.Bad = true, true
			i++
			for i < len(s) && digit(s[i]) {
				i++
			}
			continue
		case b == ';':
			l.Comments = append(l.Comments, s[i+1:])
			i = len(s)
			continue
		case b == '%':
			if l.Percent {
				l.Bad = true
			}
			l.Percent = true
			l.percentAt = i
			i++
			continue
		case b == '#' || b == '[' || b == ']' || b == '=':
			l.Macro = true
			i++
			continue
		case b < 'A' || b > 'Z':
			l.Bad = true
			i++
			continue
		}
		start := i
		i++
		if i < len(s) && upper(s[i]) >= 'A' && upper(s[i]) <= 'Z' {
			for i < len(s) && upper(s[i]) >= 'A' && upper(s[i]) <= 'Z' {
				i++
			}
			keyword := strings.ToUpper(s[start:i])
			// Expose compact conditional addresses for dialect detection
			// and tool pairing. The block remains conditional.
			switch keyword {
			case "THENG", "THENM", "THENT", "ELSEG", "ELSEM", "ELSET":
				i--
				l.Macro = true
			case "IF", "THEN", "WHILE", "DO", "END", "GOTO", "ELSE", "ENDIF":
				l.Macro = true
			default:
				l.Bad = true
			}
			continue
		}
		i = skip(s, i)
		n := i
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			i++
		}
		for i < len(s) && digit(s[i]) {
			i++
		}
		if i < len(s) && s[i] == '.' {
			i++
			for i < len(s) && digit(s[i]) {
				i++
			}
		}
		text := s[n:i]
		if b == 'T' {
			l.toolWords++
		}
		var v float64
		if strings.IndexByte("NOMTHD", b) >= 0 {
			// Integer addresses must be unsigned decimal digits. Never let
			// a rounded float decide whether an M/O word can be stripped.
			n, err := strconv.ParseUint(text, 10, 32)
			if err != nil || n > 99999999 {
				l.invalidInteger, l.Bad = b, true
				continue
			}
			v = float64(n)
		} else {
			var err error
			v, err = strconv.ParseFloat(text, 64)
			if err != nil || math.IsInf(v, 0) || math.Abs(v) > 1e12 {
				l.Bad = true
				continue
			}
			// Fractional G codes exist, but cannot prove an integer mode
			// (in particular a cancellation) by rounding.
			if b == 'G' && v == math.Trunc(v) {
				if _, fraction, ok := strings.Cut(text, "."); ok && strings.Trim(fraction, "0") != "" {
					l.invalidInteger, l.Bad = b, true
					continue
				}
			}
		}
		if strings.IndexByte("NGMOTHDSFXYZIJKRPQL", b) < 0 {
			l.Bad = true
		}
		if b == 'G' && v >= 65 && v < 68 {
			l.Macro = true
		}
		if b == 'M' && (v == 97 || v == 98 || v == 99 || v == 198) {
			l.Sub = true
		}
		l.Words = append(l.Words, Word{b, v, text, start, i})
	}
	if l.Percent && len(l.Words) > 0 {
		l.Bad = true
	}
	return depth
}
