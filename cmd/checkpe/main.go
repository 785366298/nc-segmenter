// Command checkpe validates the packaged Windows executable without running it.
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
)

func check(data []byte) (string, error) {
	if len(data) < 64 || string(data[:2]) != "MZ" {
		return "", fmt.Errorf("missing MZ header")
	}
	off := int64(binary.LittleEndian.Uint32(data[60:64]))
	if off < 64 || off+4 > int64(len(data)) || string(data[off:off+4]) != "PE\x00\x00" {
		return "", fmt.Errorf("missing PE signature")
	}
	f, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || h.Magic != 0x20b || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
		f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 || f.Characteristics&pe.IMAGE_FILE_DLL != 0 ||
		h.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || h.AddressOfEntryPoint == 0 {
		return "", fmt.Errorf("expected a Windows GUI x64 executable")
	}
	for _, sec := range f.Sections {
		if sec.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE != 0 && h.AddressOfEntryPoint >= sec.VirtualAddress &&
			h.AddressOfEntryPoint-sec.VirtualAddress < sec.Size && uint64(sec.Offset)+uint64(sec.Size) <= uint64(len(data)) {
			return fmt.Sprintf("MZ PE@0x%x PE32+ machine=0x%x subsystem=%d entry=0x%x bytes=%d\nSHA256 %x",
				off, f.Machine, h.Subsystem, h.AddressOfEntryPoint, len(data), sha256.Sum256(data)), nil
		}
	}
	return "", fmt.Errorf("entry point outside executable sections")
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: checkpe DaoXuTong.exe")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err == nil {
		var report string
		report, err = check(data)
		if err == nil {
			fmt.Println(report)
			return
		}
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
