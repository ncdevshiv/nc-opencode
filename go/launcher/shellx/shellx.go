// Package shellx mirrors packages/core/src/shell.ts and
// packages/core/src/util/which.ts.
//
// TS remains authoritative for shell selection. This package ports the
// launcher-relevant mechanics only:
//   - META table (deny/login/posix/ps per shell)
//   - which lookup with PATH + extra bin dir + PATHEXT on Windows
//   - full/meta/resolve/name/login/posix/ps helpers
//   - killTree: taskkill on Windows, kill(-pid) + 200ms SIGKILL fallback
package shellx

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// SIGKILLTimeoutMs mirrors SIGKILL_TIMEOUT_MS in shell.ts.
const SIGKILLTimeoutMs = 200

// Meta mirrors the META table in shell.ts.
type Meta struct {
	Deny  bool
	Login bool
	Posix bool
	Ps    bool
}

// META mirrors the TS record exactly.
var META = map[string]Meta{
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

// Name mirrors name(): win32 parses the windows path name, else basename,
// lowercased.
func Name(file string) string {
	if runtime.GOOS == "windows" {
		p := WindowsPath(file)
		base := filepath.Base(p)
		ext := filepath.Ext(base)
		name := strings.TrimSuffix(base, ext)
		// filepath on windows uses backslash; also handle forward slashes.
		if i := strings.LastIndex(name, `\`); i >= 0 {
			name = name[i+1:]
		}
		if i := strings.LastIndex(name, `/`); i >= 0 {
			name = name[i+1:]
		}
		return strings.ToLower(name)
	}
	return strings.ToLower(filepath.Base(file))
}

// WindowsPath mirrors FSUtil.windowsPath(): no-op off Windows, drive-letter
// normalization on Windows (/c/... -> C:/..., /mnt/c, /cygdrive/c).
func WindowsPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	// /^\/([a-zA-Z]):(?:[\\/]|$)/ -> DRIVE:/
	if len(p) >= 3 && p[0] == '/' && isDriveLetter(p[1]) && (p[2] == ':' || p[2] == '/' || p[2] == '\\') {
		if p[2] == ':' {
			rest := ""
			if len(p) > 3 {
				rest = p[3:]
				if len(rest) > 0 && (rest[0] == '/' || rest[0] == '\\') {
					rest = rest[1:]
				}
				return strings.ToUpper(string(p[1])) + ":/" + rest
			}
			return strings.ToUpper(string(p[1])) + ":/"
		}
		return strings.ToUpper(string(p[1])) + ":/" + p[2+1:]
	}
	// /^\/([a-zA-Z])(?:\/|$)/ -> DRIVE:/
	if len(p) >= 2 && p[0] == '/' && isDriveLetter(p[1]) && (len(p) == 2 || p[2] == '/') {
		rest := ""
		if len(p) > 2 {
			rest = p[3:]
		}
		return strings.ToUpper(string(p[1])) + ":/" + rest
	}
	for _, prefix := range []string{"/cygdrive/", "/mnt/"} {
		if strings.HasPrefix(p, prefix) && len(p) > len(prefix) && isDriveLetter(p[len(prefix)]) {
			drive := strings.ToUpper(string(p[len(prefix)]))
			rest := p[len(prefix)+1:]
			if len(rest) > 0 && (rest[0] == '/') {
				rest = rest[1:]
			}
			return drive + ":/" + rest
		}
	}
	return p
}

func isDriveLetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// LookupMeta mirrors meta(): META[name(file)].
func LookupMeta(file string) (Meta, bool) {
	m, ok := META[Name(file)]
	return m, ok
}

// Ok mirrors ok(): deny !== true.
func Ok(file string) bool {
	m, ok := LookupMeta(file)
	if !ok {
		return true
	}
	return !m.Deny
}

// Login mirrors login().
func Login(file string) bool {
	m, ok := LookupMeta(file)
	return ok && m.Login
}

// Posix mirrors posix().
func Posix(file string) bool {
	m, ok := LookupMeta(file)
	return ok && m.Posix
}

// Ps mirrors ps().
func Ps(file string) bool {
	m, ok := LookupMeta(file)
	return ok && m.Ps
}

// Rooted mirrors rooted(): path.isAbsolute(windowsPath(file)).
func Rooted(file string) bool {
	return filepath.IsAbs(WindowsPath(file))
}

// Full mirrors full(): on Windows resolve git-bash and which fallbacks,
// else identity.
func Full(file string, extraBin string) string {
	if runtime.GOOS != "windows" {
		return file
	}
	shell := WindowsPath(file)
	if filepath.Dir(shell) != "." {
		if strings.HasPrefix(shell, "/") && Name(shell) == "bash" {
			if gb := GitBash(extraBin); gb != "" {
				return gb
			}
			return shell
		}
		return shell
	}
	if Name(shell) == "bash" {
		if gb := GitBash(extraBin); gb != "" {
			return gb
		}
		if w, ok := Which(shell, extraBin); ok {
			return w
		}
		return shell
	}
	if w, ok := Which(shell, extraBin); ok {
		return w
	}
	return shell
}

// Resolve mirrors resolve(): full() then stat when rooted, else which().
func Resolve(file string, extraBin string) (string, bool) {
	shell := Full(file, extraBin)
	if Rooted(shell) {
		if st, err := os.Stat(shell); err == nil && !st.IsDir() {
			return shell, true
		}
		return "", false
	}
	return Which(shell, extraBin)
}

// GitBash mirrors gitbash(): OPENCODE_GIT_BASH_PATH or <git>/../../bin/bash.exe.
func GitBash(extraBin string) string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if p := os.Getenv("OPENCODE_GIT_BASH_PATH"); p != "" {
		return p
	}
	git, ok := Which("git", extraBin)
	if !ok {
		return ""
	}
	file := filepath.Join(git, "..", "..", "bin", "bash.exe")
	if st, err := os.Stat(file); err == nil && !st.IsDir() && st.Size() > 0 {
		return file
	}
	return ""
}
