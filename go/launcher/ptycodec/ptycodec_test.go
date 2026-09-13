package ptycodec

import (
	"strings"
	"testing"
)

func TestMetaFrame(t *testing.T) {
	frame := MetaFrame(42)
	if len(frame) == 0 || frame[0] != 0x00 {
		t.Fatalf("meta frame must start with 0x00, got %v", frame)
	}
	cursor, ok := DecodeMetaFrame(frame)
	if !ok {
		t.Fatal("decode of own meta frame failed")
	}
	if cursor != 42 {
		t.Fatalf("cursor = %d, want 42", cursor)
	}
	if _, ok := DecodeMetaFrame([]byte("nope")); ok {
		t.Fatal("garbage frame should not decode")
	}
	if _, ok := DecodeMetaFrame([]byte{0x00}); ok {
		t.Fatal("truncated frame should not decode")
	}
}

func TestChunks(t *testing.T) {
	if got := Chunks(""); got == nil || len(got) != 0 {
		t.Fatalf("empty should be empty non-nil slice matching TS [], got %#v", got)
	}
	short := "hello"
	c := Chunks(short)
	if len(c) != 1 || c[0] != short {
		t.Fatalf("short chunks = %v", c)
	}
	big := strings.Repeat("a", REPLAY_CHUNK*2+7)
	parts := Chunks(big)
	if len(parts) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(parts))
	}
	if len(parts[0]) != REPLAY_CHUNK || len(parts[1]) != REPLAY_CHUNK || len(parts[2]) != 7 {
		t.Fatalf("bad chunk sizes %d %d %d", len(parts[0]), len(parts[1]), len(parts[2]))
	}
	if strings.Join(parts, "") != big {
		t.Fatal("chunks must rejoin to the input")
	}
	if REPLAY_CHUNK != 64*1024 {
		t.Fatalf("REPLAY_CHUNK = %d, want 65536", REPLAY_CHUNK)
	}
}

func TestDecodeInput(t *testing.T) {
	if s, ok := DecodeInput("ls\n"); !ok || s != "ls\n" {
		t.Fatalf("string branch = %q %v", s, ok)
	}
	if s, ok := DecodeInput([]byte("echo hi")); !ok || s != "echo hi" {
		t.Fatalf("valid utf8 = %q %v", s, ok)
	}
	// Invalid UTF-8 is dropped like TS decodeInput.
	if _, ok := DecodeInput([]byte{0xff, 0xfe, 0x00}); ok {
		t.Fatal("invalid utf8 should be dropped")
	}
	if _, ok := DecodeInput(12345); ok {
		t.Fatal("unknown type should be dropped")
	}
	if s, ok := DecodeInputBytes([]byte("ok")); !ok || s != "ok" {
		t.Fatalf("bytes helper = %q %v", s, ok)
	}
	if s, ok := DecodeInputString("ok"); !ok || s != "ok" {
		t.Fatalf("string helper = %q %v", s, ok)
	}
}
