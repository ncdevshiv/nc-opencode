package shellx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMetaTable(t *testing.T) {
	cases := map[string]Meta{
		"bash":       {Login: true, Posix: true},
		"dash":       {Login: true, Posix: true},
		"fish":       {Deny: true, Login: true},
		"ksh":        {Login: true, Posix: true},
		"nu":         {Deny: true},
		"powershell": {Ps: true},
		"pwsh":       {Ps: true},
		"sh":         {Login: true, Posix: true},
		"zsh":        {Login: true, Posix: true},
	}
	for name, want := range cases {
		got, ok := LookupMeta("/bin/" + name)
		if !ok {
			t.Fatalf("missing META for %s", name)
		}
		if got != want {
			t.Fatalf("META[%s] = %+v, want %+v", name, got, want)
		}
	}
	// Deny list: fish and nu are unacceptable, bash is acceptable.
	if Ok("fish") {
		t.Fatal("fish should not be acceptable")
	}
	if Ok("nu") {
		t.Fatal("nu should not be acceptable")
	}
	if !Ok("bash") {
		t.Fatal("bash should be acceptable")
	}
	if !Login("bash") || !Posix("bash") {
		t.Fatal("bash should be login+posix")
	}
	if !Ps("pwsh") || !Ps("powershell") {
		t.Fatal("pwsh/powershell should be ps")
	}
	if Login("pwsh") || Posix("pwsh") {
		t.Fatal("pwsh should not be login/posix")
	}
}

func TestName(t *testing.T) {
	if got := Name("/bin/ZSH"); got != "zsh" {
		t.Fatalf("name = %q", got)
	}
	if got := Name("/usr/local/bin/bash"); got != "bash" {
		t.Fatalf("name = %q", got)
	}
}

func TestWhichFindsExtraBin(t *testing.T) {
	dir := t.TempDir()
	name := "opencode-test-tool-xyz"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := Which(name, dir)
	if !ok {
		t.Fatalf("which should find %s via extraBin", name)
	}
	if got != path {
		t.Fatalf("which = %q, want %q", got, path)
	}
	if _, ok := Which("definitely-not-a-real-binary-xyz", dir); ok {
		t.Fatal("missing binary should not resolve")
	}
}

func TestResolveRootedAndBare(t *testing.T) {
	dir := t.TempDir()
	name := "opencode-test-shell-xyz"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := Resolve(path, "")
	if !ok || got != path {
		t.Fatalf("resolve rooted = %q %v", got, ok)
	}
	if _, ok := Resolve(filepath.Join(dir, "missing"), ""); ok {
		t.Fatal("missing rooted path should not resolve")
	}
}

func TestKillTreeNoop(t *testing.T) {
	// Invalid PIDs and already-exited guards must be no-ops, never panic.
	KillTree(0, nil)
	KillTree(-5, nil)
	KillTree(123456, func() bool { return true })
}
