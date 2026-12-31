package main

import (
	"fmt"
	"nc-segmenter/nc"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// A nil destination queries the required number of UTF-16 code units.
type convert936 func(src []byte, dst []uint16) int

// UI labels and byte-preserved NC lines may use different encodings.
// Reject embedded zeros before either decoding path or any Win32 string API.
// A raw NC text is classified as a whole. This matters for a GBK file where
// one line can accidentally also be valid UTF-8.
func display(raw string, convert convert936) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("含 NUL 字节（0x00），无法完整显示")
	}
	if utf8.ValidString(raw) {
		return normalizeDisplayEOL(raw), nil
	}
	return convert936Text(raw, convert)
}

func displayWithEncoding(raw string, convert convert936, encoding string) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return display(raw, convert)
	}
	if encoding == "GBK" && hasHighByte(raw) {
		return convert936Text(raw, convert)
	}
	return display(raw, convert)
}

func normalizeDisplayEOL(raw string) string {
	return strings.Join(strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n"), "\r\n")
}

func convert936Text(raw string, convert convert936) (string, error) {
	data := []byte(raw)
	n := convert(data, nil)
	if n <= 0 || n > len(data) {
		return "", fmt.Errorf("GBK（CP936）转换失败")
	}
	buf := make([]uint16, n)
	if convert(data, buf) != n || !complete936(data, buf) {
		return "", fmt.Errorf("GBK（CP936）转换结果不完整")
	}
	return string(utf16.Decode(buf)), nil
}

func hasHighByte(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

func reviewSourceStart(line string) bool {
	return strings.Contains(line, "原始段落（只读）") || strings.Contains(line, "段首（含原有起刀行）")
}

func reviewSourceEnd(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "安全尾") || strings.HasPrefix(trimmed, "连续原段") ||
		strings.HasPrefix(trimmed, "确认记录") || strings.HasPrefix(trimmed, "────────") ||
		strings.HasPrefix(trimmed, "！") || strings.HasPrefix(trimmed, "段末")
}

// displayMixed preserves UTF-8 interface text while applying one decision to
// each marked NC source block. The first invalid source line establishes GBK
// for that complete block, so a later CP936 byte sequence that happens to be
// valid UTF-8 is decoded with the same file-level choice.
func displayMixed(raw string, convert convert936, encoding string) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("含 NUL 字节（0x00），无法完整显示")
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	inSource, blockGBK := false, encoding == "GBK"
	for i, line := range lines {
		if reviewSourceStart(line) {
			inSource = true
			blockGBK = encoding == "GBK"
			continue
		}
		if inSource && reviewSourceEnd(line) {
			inSource = false
		}
		if inSource && !utf8.ValidString(line) {
			blockGBK = true
		}
		if !utf8.ValidString(line) {
			converted, err := convert936Text(line, convert)
			if err != nil {
				return "", err
			}
			lines[i] = converted
			continue
		}
		if inSource && blockGBK && hasHighByte(line) {
			converted, err := convert936Text(line, convert)
			if err != nil {
				return "", err
			}
			lines[i] = converted
		}
	}
	return strings.Join(lines, "\r\n"), nil
}

// CP936 maps each single byte or lead/trail pair to one BMP character.
// Check coverage independently of the API's length query, including
// literal ASCII instructions after a multibyte comment.
func complete936(src []byte, units []uint16) bool {
	for _, u := range units {
		if len(src) == 0 || u == 0 || u == utf8.RuneError || utf16.IsSurrogate(rune(u)) {
			return false
		}
		b := src[0]
		src = src[1:]
		if b < 0x80 && u != uint16(b) {
			return false
		}
		if b >= 0x81 && b <= 0xfe {
			if len(src) == 0 {
				return false
			}
			src = src[1:]
		}
	}
	return len(src) == 0
}

type readOnlyEdit interface {
	setText([]uint16) bool
	length() int
	getText([]uint16) int
}

// Check the control's actual contents. A failed update can leave a previous
// review of exactly the same length in the EDIT.
func showText(raw string, convert convert936, edit readOnlyEdit) error {
	return showTextEncoding(raw, convert, edit, "")
}

func showTextEncoding(raw string, convert convert936, edit readOnlyEdit, encoding string) error {
	var view string
	var err error
	marked := strings.Contains(raw, "原始段落（只读）") || strings.Contains(raw, "段首（含原有起刀行）")
	if !marked {
		view, err = displayWithEncoding(raw, convert, encoding)
	} else {
		view, err = displayMixed(raw, convert, encoding)
	}
	if err != nil {
		return err
	}
	want := utf16.Encode([]rune(view + "\x00"))
	n := len(want) - 1
	if n == 0 || n >= 1<<31-1 || !edit.setText(want) || edit.length() != n {
		return fmt.Errorf("文本框无法完整显示内容")
	}
	got := make([]uint16, len(want))
	if edit.getText(got) != n || !slices.Equal(got, want) {
		return fmt.Errorf("文本框回读与待显示内容不一致")
	}
	return nil
}

func showReview(plan *nc.Preview, convert convert936, edit readOnlyEdit) (nc.Ticket, error) {
	// The review only includes the setup and tail. Also check selected
	// bodies, even for cards whose details were never opened.
	for _, out := range plan.Outputs() {
		if strings.IndexByte(out.Content, 0) >= 0 || !utf8.ValidString(out.Content) {
			if _, err := displayWithEncoding(out.Content, convert, plan.OutputEncoding(out.Name)); err != nil {
				return nc.Ticket{}, fmt.Errorf("%s  %w", out.Name, err)
			}
		}
	}
	summary, ticket := plan.Review()
	if err := showTextEncoding(summary, convert, edit, plan.DisplayEncoding()); err != nil {
		return nc.Ticket{}, err
	}
	return ticket, nil
}
