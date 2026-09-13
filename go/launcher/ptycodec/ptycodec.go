// Package ptycodec mirrors packages/core/src/pty/protocol.ts.
//
// TS remains authoritative for PTY transport. This package ports the wire
// helpers only:
//   - REPLAY_CHUNK 64k bounded replay frames
//   - metaFrame: 0x00 byte + UTF-8 JSON {"cursor":N}
//   - chunks: split replay payloads into bounded frames
//   - decodeInput: strings pass through, binary must be valid UTF-8
package ptycodec

import (
	"encoding/json"
	"unicode/utf8"
)

// REPLAY_CHUNK mirrors REPLAY_CHUNK = 64 * 1024. Replay can be megabytes;
// it is sent in bounded frames.
const REPLAY_CHUNK = 64 * 1024

// MetaFrame mirrors metaFrame(): 0x00 control byte followed by UTF-8 JSON
// carrying the absolute output cursor after replay.
func MetaFrame(cursor int) []byte {
	payload, _ := json.Marshal(map[string]int{"cursor": cursor})
	out := make([]byte, 0, len(payload)+1)
	out = append(out, 0x00)
	out = append(out, payload...)
	return out
}

// DecodeMetaFrame splits a meta frame back into its cursor. It mirrors the
// outbound contract: first byte 0x00, remainder JSON {"cursor":N}.
func DecodeMetaFrame(frame []byte) (int, bool) {
	if len(frame) < 2 || frame[0] != 0x00 {
		return 0, false
	}
	var body struct {
		Cursor int `json:"cursor"`
	}
	if err := json.Unmarshal(frame[1:], &body); err != nil {
		return 0, false
	}
	return body.Cursor, true
}

// Chunks mirrors chunks(): split data into REPLAY_CHUNK pieces. TS slices
// JS strings by UTF-16 code units; Go splits the UTF-8 byte string by bytes.
// For ASCII the two are identical; for multibyte text the frame boundaries
// may differ but every byte is still delivered in order.
//
// Chunks("") returns an empty non-nil slice to match TS chunks("") which
// returns [] (JSON-marshals as [] rather than null).
func Chunks(data string) []string {
	if data == "" {
		return []string{}
	}
	var out []string
	for i := 0; i < len(data); i += REPLAY_CHUNK {
		end := i + REPLAY_CHUNK
		if end > len(data) {
			end = len(data)
		}
		out = append(out, data[i:end])
	}
	return out
}

// DecodeInputString mirrors the string branch of decodeInput().
func DecodeInputString(s string) (string, bool) {
	return s, true
}

// DecodeInputBytes mirrors the binary branch: valid UTF-8 decodes,
// invalid UTF-8 is dropped (false).
func DecodeInputBytes(b []byte) (string, bool) {
	if !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}

// DecodeInput mirrors decodeInput(message: string | Uint8Array | ArrayBuffer).
// Strings pass through; []byte must be valid UTF-8; anything else is dropped.
//
// Go has no ArrayBuffer type: JS Uint8Array and ArrayBuffer payloads both
// arrive as []byte (ArrayBuffer callers wrap with new Uint8Array(buf) before
// handing bytes over), so only the string + []byte branches exist here.
func DecodeInput(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case []byte:
		return DecodeInputBytes(t)
	default:
		return "", false
	}
}
