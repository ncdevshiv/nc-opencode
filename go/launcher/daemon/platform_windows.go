//go:build windows

package daemon

import (
	"os"
	"os/exec"
	"syscall"
)

// detachedProcess mirrors Win32 DETACHED_PROCESS (0x00000008):
// child gets no console and does not inherit the parent console.
const detachedProcess = 0x00000008

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
		HideWindow:    true,
	}
}

func isRunning(pid int) bool {
	const PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
	handle, err := syscall.OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)
	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	const stillActive = 259 // STILL_ACTIVE: GetExitCodeProcess reports this while running.
	return exitCode == stillActive
}

// signalPID terminates via Process.Kill (immediate TerminateProcess).
// Windows has no POSIX SIGTERM: Go's Process.Signal cannot deliver SIGTERM
// on Windows, so both SIGTERM and SIGKILL escalations map to Kill.
// StopProcess still converges via the 50ms×100 poll observing the dead PID;
// the SIGKILL escalation is then a no-op.
func signalPID(pid int, _ syscall.Signal) {
	if pid <= 0 {
		return
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Kill()
}
