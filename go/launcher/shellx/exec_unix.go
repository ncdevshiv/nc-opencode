//go:build !windows

package shellx

import "os"

func isExecutable(_ string, st os.FileInfo) bool {
	return st.Mode()&0o111 != 0
}
