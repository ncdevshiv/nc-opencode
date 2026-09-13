//go:build !windows

package shellx

import (
	"syscall"
	"time"
)

// KillTree mirrors killTree() on POSIX: SIGTERM the process group (-pid),
// wait 200ms, escalate to SIGKILL. Falls back to single-PID signaling when
// group signaling fails, exactly like the TS catch branch (proc.kill, which
// targets a single PID). The fallback never signals -pid: after a failed
// group kill the group ID may have been reused, so a -pid KILL would risk
// hitting unrelated processes. exited may be nil.
func KillTree(pid int, exited func() bool) {
	if pid <= 0 {
		return
	}
	if exited != nil && exited() {
		return
	}
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		_ = syscall.Kill(pid, syscall.SIGTERM)
		time.Sleep(SIGKILLTimeoutMs * time.Millisecond)
		if exited != nil && exited() {
			return
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		return
	}
	time.Sleep(SIGKILLTimeoutMs * time.Millisecond)
	if exited != nil && exited() {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
