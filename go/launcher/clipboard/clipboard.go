// Package clipboard mirrors packages/tui/src/clipboard.ts.
//
// TS remains authoritative for clipboard behavior. This package ports the
// launcher-relevant selection mechanics only:
//   - copyCommand() native tool selection per OS
//   - OSC52 passthrough sequencing (tmux / screen / plain)
package clipboard

import (
	"encoding/base64"
	"io"
)

// CopyCommand mirrors copyCommand(os, wayland, has): pick the native copy
// tool. Returns nil when no native tool applies (caller falls back to a
// clipboard library, exactly like the TS clipboardy fallback).
//
// goos accepts both "windows" (Go runtime.GOOS) and "win32" (Node
// os.platform() as passed by TS callers); both select the powershell.exe
// Set-Clipboard path.
func CopyCommand(goos string, wayland bool, has func(string) bool) []string {
	switch goos {
	case "darwin":
		if has("osascript") {
			return []string{"osascript"}
		}
		return nil
	case "linux":
		if wayland && has("wl-copy") {
			return []string{"wl-copy"}
		}
		if has("xclip") {
			return []string{"xclip", "-selection", "clipboard"}
		}
		if has("xsel") {
			return []string{"xsel", "--clipboard", "--input"}
		}
		return nil
	case "windows", "win32":
		if has("powershell.exe") {
			return []string{
				"powershell.exe",
				"-NonInteractive",
				"-NoProfile",
				"-Command",
				"[Console]::InputEncoding = [System.Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())",
			}
		}
		return nil
	default:
		return nil
	}
}

// OSC52Sequence mirrors writeOsc52() payload construction: ESC ] 52 ; c ;
// base64 BEL, with tmux/screen passthrough wrapping.
func OSC52Sequence(text string, tmux, screen bool) string {
	sequence := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
	passthrough := "\x1bPtmux;\x1b" + sequence + "\x1b\\"
	switch {
	case tmux:
		return sequence + passthrough
	case screen:
		return passthrough
	default:
		return sequence
	}
}

// WriteOSC52 mirrors writeOsc52(): no-op when not a TTY, else writes the
// sequence with TMUX/STY-aware passthrough.
func WriteOSC52(w io.Writer, text string, isTTY, tmux, screen bool) {
	if !isTTY {
		return
	}
	_, _ = io.WriteString(w, OSC52Sequence(text, tmux, screen))
}

// CopyMethod describes the selected copy path, mirroring getCopyMethod().
type CopyMethod struct {
	// Argv is the native command (nil when falling back).
	Argv []string
	// Osascript is true for the macOSpbcopy-via-osascript quoting path.
	Osascript bool
	// Fallback is true when no native tool matched (clipboardy path in TS).
	Fallback bool
}

// GetCopyMethod mirrors getCopyMethod() selection: native copyCommand() win,
// else the managed-clipboard fallback.
func GetCopyMethod(goos string, wayland bool, has func(string) bool) CopyMethod {
	native := CopyCommand(goos, wayland, has)
	if len(native) > 0 && native[0] == "osascript" {
		return CopyMethod{Argv: native, Osascript: true}
	}
	if len(native) > 0 {
		return CopyMethod{Argv: native}
	}
	return CopyMethod{Fallback: true}
}

// QuoteOsascript mirrors the escaping in the osascript copy path:
// backslashes then double quotes.
func QuoteOsascript(text string) string {
	out := make([]byte, 0, len(text)+8)
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' || c == '"' {
			out = append(out, '\\')
		}
		out = append(out, c)
	}
	return string(out)
}
