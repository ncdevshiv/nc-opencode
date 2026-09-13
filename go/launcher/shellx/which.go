package shellx

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Which mirrors packages/core/src/util/which.ts: search PATH (+ Path separator
// + extraBin) with PATHEXT on Windows. Returns the resolved path or false.
//
// extraBin is the caller-provided equivalent of Global.Path.bin in TS: TS
// builds path = PATH + delimiter + Global.Path.bin and passes it to
// which.sync, so callers must pass Global.Path.bin as extraBin to preserve
// parity. Rooted/relative-with-separator paths are NOT probed here; use
// Resolve (which owns Full+rooted stat logic) for those, matching TS where
// which() only joins PATH+bin.
func Which(cmd string, extraBin string) (string, bool) {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		pathEnv = os.Getenv("Path")
	}
	dirs := []string{}
	if pathEnv != "" {
		dirs = filepath.SplitList(pathEnv)
	}
	if extraBin != "" {
		dirs = append(dirs, extraBin)
	}
	if runtime.GOOS == "windows" {
		exts := pathext()
		for _, dir := range dirs {
			if dir == "" {
				continue
			}
			base := filepath.Join(dir, cmd)
			// Exact name first, then PATHEXT suffixes.
			if st, err := os.Stat(base); err == nil && !st.IsDir() {
				return base, true
			}
			lower := strings.ToLower(cmd)
			hasExt := false
			for _, e := range exts {
				if strings.HasSuffix(lower, e) {
					hasExt = true
					break
				}
			}
			if hasExt {
				continue
			}
			for _, e := range exts {
				candidate := base + e
				if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
					return candidate, true
				}
			}
		}
		return "", false
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, cmd)
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			if isExecutable(candidate, st) {
				return candidate, true
			}
		}
	}
	return "", false
}

func pathext() []string {
	ext := os.Getenv("PATHEXT")
	if ext == "" {
		ext = os.Getenv("PathExt")
	}
	if ext == "" {
		ext = ".COM;.EXE;.BAT;.CMD"
	}
	parts := strings.Split(ext, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, strings.ToLower(p))
	}
	return out
}
