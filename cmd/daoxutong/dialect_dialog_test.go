package main

import (
	"nc-segmenter/nc"
	"os"
	"slices"
	"testing"
	"unicode/utf16"
)

func TestDialectForButton(t *testing.T) {
	const path = "../../samples/choose_gbk.nc"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := nc.DefaultConfig()
	if cfg.Detect(data) != nc.Unknown {
		t.Fatal("sample must require an explicit choice")
	}
	for _, tc := range []struct {
		id   uintptr
		want nc.Dialect
	}{
		{dialectMitsubishiID, nc.Mitsubishi},
		{dialectFanucID, nc.Fanuc},
		{dialectCancelID, nc.Unknown},
		{1, nc.Unknown}, {6, nc.Unknown}, {7, nc.Unknown}, // IDOK, IDYES, IDNO
		{0, nc.Unknown}, {^uintptr(0), nc.Unknown}, // DialogBox errors
	} {
		got := dialectForButton(tc.id)
		if got != tc.want {
			t.Fatalf("button %d: got %q, want %q", tc.id, got, tc.want)
		}
		if got != nc.Unknown {
			m := model{config: cfg}
			if err := m.reload([]source{{path, data, got}}, "40"); err != nil {
				t.Fatal(err)
			}
			if len(m.programs) != 1 || m.programs[0].Dialect() != tc.want {
				t.Fatalf("button %d: wrong program dialect", tc.id)
			}
		}
	}
}

// Read back the actual in-memory dialog resource without calling user32.
func TestDialectDialogTemplate(t *testing.T) {
	for _, path := range []string{"choose_gbk.nc", "样本 & A/choose_gbk.nc"} {
		w := dialectDialogTemplate(path)
		if w[0]&0x40 == 0 || w[1]&8 == 0 || w[4] != 5 || w[9] != 0 || w[10] != 0 {
			t.Fatal("invalid dialog header or missing system menu")
		}
		pos := 11
		readText := func() string {
			n := slices.Index(w[pos:], 0)
			if n < 0 {
				t.Fatal("unterminated dialog text")
			}
			s := string(utf16.Decode(w[pos : pos+n]))
			pos += n + 1
			return s
		}
		if readText() != "刀序通  ·  "+nc.Version || w[pos] == 0 {
			t.Fatal("missing caption or font size")
		}
		pos++
		if readText() == "" {
			t.Fatal("missing font")
		}
		// Template order establishes the initial focus and keyboard group.
		for i, want := range []struct {
			class, id uint16
			label     string
			dialect   nc.Dialect
		}{
			{0x82, 0xffff, "该文件未识别到唯一方言，请明确选择系统。", nc.Unknown},
			{0x82, 0xffff, path, nc.Unknown},
			{0x80, 2, "取消", nc.Unknown},
			{0x80, dialectMitsubishiID, "三菱 Mitsubishi", nc.Mitsubishi},
			{0x80, dialectFanucID, "发那科 FANUC", nc.Fanuc},
		} {
			pos += pos % 2
			item := w[pos : pos+11]
			pos += 11
			if item[9] != 0xffff || item[10] != want.class || item[8] != want.id ||
				readText() != want.label || w[pos] != 0 || dialectForButton(uintptr(item[8])) != want.dialect {
				t.Fatalf("wrong control or mapping for %q", want.label)
			}
			pos++
			if item[1]&0x5800 != 0x5000 || (item[1]&1 != 0) != (i >= 2) {
				t.Fatalf("visibility, enabled state or tab stop for %q", want.label)
			}
			if i >= 2 && ((item[1]&2 != 0) != (i == 2) || (item[0]&0xf == 1) != (i == 2)) {
				t.Fatal("only Cancel should start the button group and be default")
			}
		}
		if pos != len(w) {
			t.Fatal("unexpected trailing dialog data")
		}
	}
}
