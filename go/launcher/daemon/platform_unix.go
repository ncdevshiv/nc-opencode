//go:build !windows

package daemon

import (
	"os"
	"os/exec"
	"syscall"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func isRunning(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// signalPID delivers sig via Process.Signal (real SIGTERM→SIGKILL escalation).
func signalPID(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Signal(sig)
}
