package launcher

import (
	"regexp"
	"strings"
)

var avx2Re = regexp.MustCompile(`(?i)(^|\s)avx2(\s|$)`)

func avx2InCPUInfo(data string) bool {
	return avx2Re.MatchString(data)
}

func muslInLddOutput(out string) bool {
	return strings.Contains(strings.ToLower(out), "musl")
}
