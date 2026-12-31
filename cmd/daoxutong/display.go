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
func display(raw string, convert convert936) (string, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("含 NUL 字节（0x00），无法完整显示")
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if utf8.ValidString(line) {
			continue
		}
		data := []byte(line)
		n := convert(data, nil)
		if n <= 0 || n > len(data) {
			return "", fmt.Errorf("GBK（CP936）转换失败")
		}
		buf := make([]uint16, n)
		if convert(data, buf) != n || !complete936(data, buf) {
			return "", fmt.Errorf("GBK（CP936）转换结果不完整")
		}
		lines[i] = string(utf16.Decode(buf))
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
	view, err := display(raw, convert)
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
			if _, err := display(out.Content, convert); err != nil {
				return nc.Ticket{}, fmt.Errorf("%s  %w", out.Name, err)
			}
		}
	}
	summary, ticket := plan.Review()
	if err := showText(summary, convert, edit); err != nil {
		return nc.Ticket{}, err
	}
	return ticket, nil
}
