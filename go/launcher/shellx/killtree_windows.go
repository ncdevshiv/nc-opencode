//go:build windows

package shellx

import (
	"os/exec"
	"strconv"
)

// KillTree mirrors killTree() on Windows: taskkill /pid <pid> /f /t.
func KillTree(pid int, exited func() bool) {
	if pid <= 0 {
		return
	}
	if exited != nil && exited() {
		return
	}
	cmd := exec.Command("taskkill", "/pid", strconv.Itoa(pid), "/f", "/t")
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	_ = cmd.Run()
}
