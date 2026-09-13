//go:build windows

package shellx

import "os"

func isExecutable(_ string, _ os.FileInfo) bool { return true }
