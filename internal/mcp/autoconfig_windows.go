//go:build windows

package mcp

import (
	"context"
	"encoding/binary"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

func listWSLDistros() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "-l", "-q")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	// wsl.exe emits UTF-16LE on Windows
	text := decodeWSLOutput(out)
	lines := strings.Split(text, "\n")
	var distros []string
	for _, l := range lines {
		name := strings.TrimSpace(strings.TrimRight(l, "\r\x00"))
		if name != "" {
			distros = append(distros, name)
		}
	}
	return distros
}

func decodeWSLOutput(raw []byte) string {
	hasNul := false
	for _, b := range raw {
		if b == 0 {
			hasNul = true
			break
		}
	}
	if !hasNul {
		return string(raw)
	}
	if len(raw)%2 == 1 {
		raw = raw[:len(raw)-1]
	}
	u16 := make([]uint16, len(raw)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	// Trim UTF-16 BOM
	if len(u16) > 0 && u16[0] == 0xFEFF {
		u16 = u16[1:]
	}
	return string(utf16.Decode(u16))
}
