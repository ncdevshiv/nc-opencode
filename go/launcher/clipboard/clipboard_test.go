package clipboard

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func hasAll(names ...string) func(string) bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return func(s string) bool { return set[s] }
}

func TestCopyCommandSelection(t *testing.T) {
	if got := CopyCommand("darwin", false, hasAll("osascript")); len(got) != 1 || got[0] != "osascript" {
		t.Fatalf("darwin = %v", got)
	}
	if got := CopyCommand("darwin", false, hasAll()); got != nil {
		t.Fatalf("darwin without osascript = %v", got)
	}
	if got := CopyCommand("linux", true, hasAll("wl-copy", "xclip")); len(got) != 1 || got[0] != "wl-copy" {
		t.Fatalf("wayland prefers wl-copy, got %v", got)
	}
	if got := CopyCommand("linux", false, hasAll("wl-copy", "xclip")); len(got) == 0 || got[0] != "xclip" {
		t.Fatalf("non-wayland ignores wl-copy, got %v", got)
	}
	if got := CopyCommand("linux", false, hasAll("xsel")); len(got) == 0 || got[0] != "xsel" {
		t.Fatalf("xsel fallback, got %v", got)
	}
	if got := CopyCommand("linux", false, hasAll()); got != nil {
		t.Fatalf("linux without tools = %v", got)
	}
	win := CopyCommand("win32", false, hasAll("powershell.exe"))
	if len(win) == 0 || win[0] != "powershell.exe" {
		t.Fatalf("win32 = %v", win)
	}
	if !strings.Contains(strings.Join(win, " "), "Set-Clipboard") {
		t.Fatalf("win32 command should Set-Clipboard, got %v", win)
	}
}

func TestGetCopyMethod(t *testing.T) {
	m := GetCopyMethod("darwin", false, hasAll("osascript"))
	if !m.Osascript || m.Fallback || len(m.Argv) == 0 {
		t.Fatalf("darwin method = %+v", m)
	}
	m = GetCopyMethod("linux", false, hasAll("xclip"))
	if m.Osascript || m.Fallback || len(m.Argv) == 0 || m.Argv[0] != "xclip" {
		t.Fatalf("linux method = %+v", m)
	}
	m = GetCopyMethod("linux", false, hasAll())
	if !m.Fallback || len(m.Argv) != 0 {
		t.Fatalf("fallback method = %+v", m)
	}
}

func TestOSC52(t *testing.T) {
	plain := OSC52Sequence("hi", false, false)
	if !strings.HasPrefix(plain, "\x1b]52;c;") || !strings.HasSuffix(plain, "\x07") {
		t.Fatalf("plain sequence = %q", plain)
	}
	if !strings.Contains(plain, base64.StdEncoding.EncodeToString([]byte("hi"))) {
		t.Fatalf("plain must embed base64, got %q", plain)
	}
	tmux := OSC52Sequence("hi", true, false)
	if !strings.HasPrefix(tmux, plain) || !strings.Contains(tmux, "\x1bPtmux;") {
		t.Fatalf("tmux sequence = %q", tmux)
	}
	screen := OSC52Sequence("hi", false, true)
	if !strings.Contains(screen, "\x1bPtmux;") || strings.HasPrefix(screen, plain+"extra") {
		t.Fatalf("screen sequence = %q", screen)
	}
	// Non-TTY writes nothing.
	var buf bytes.Buffer
	WriteOSC52(&buf, "hi", false, false, false)
	if buf.Len() != 0 {
		t.Fatal("non-tty must not write")
	}
	buf.Reset()
	WriteOSC52(&buf, "hi", true, false, false)
	if buf.String() != plain {
		t.Fatalf("tty write = %q want %q", buf.String(), plain)
	}
}

func TestQuoteOsascript(t *testing.T) {
	if got := QuoteOsascript(`a"b\c`); got != `a\"b\\c` {
		t.Fatalf("quote = %q", got)
	}
}
