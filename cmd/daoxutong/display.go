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

// The source encoding was chosen from the entire file. Never guess a
// different encoding from the selected bytes, even for a valid UTF-8 run.
func sourceDecoder(convert convert936) nc.TextDecoder {
	return func(raw, encoding string) (string, error) {
		return displayWithEncoding(raw, convert, encoding)
	}
}

func displayWithEncoding(raw string, convert convert936, encoding string) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("含 NUL 字节（0x00），无法完整显示")
	}
	if encoding == "GBK" && hasHighByte(raw) {
		return convert936Text(raw, convert)
	}
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("UTF-8 文本无法完整显示")
	}
	return raw, nil
}

func operationText(c nc.Card, convert convert936) string {
	text, err := displayWithEncoding(c.Operation, convert, c.OperationEncoding)
	if err != nil {
		return "工序名无法显示"
	}
	return text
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
		if b == 0xff || b < 0x80 && u != uint16(b) {
			return false
		}
		if b >= 0x81 && b <= 0xfe {
			if len(src) == 0 || src[0] < 0x40 || src[0] == 0x7f || src[0] > 0xfe {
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
func showText(view string, edit readOnlyEdit) error {
	if strings.IndexByte(view, 0) >= 0 || !utf8.ValidString(view) {
		return fmt.Errorf("显示文字含 NUL 或无效 UTF-8")
	}
	view = strings.ReplaceAll(strings.ReplaceAll(view, "\r\n", "\n"), "\n", "\r\n")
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
	return plan.ReviewForDisplay(sourceDecoder(convert), func(text string) error {
		return showText(text, edit)
	})
}
