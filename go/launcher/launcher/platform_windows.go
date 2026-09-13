//go:build windows

package launcher

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

func forwardSignals(cmd *exec.Cmd) func() {
	// Windows forwards 2 signals (Interrupt/SIGTERM); POSIX forwards 3
	// (SIGINT/SIGTERM/SIGHUP) — SIGHUP has no Windows equivalent. Go cannot
	// deliver SIGTERM on Windows either: cmd.Process.Signal(SIGTERM) maps to
	// Kill, so a forwarded SIGTERM terminates immediately and converges via
	// the child exit path rather than graceful handling.
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-ch:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		// Idempotent like the unix build: Run calls restore explicitly
		// after Wait and again via defer; close(done) twice panics.
		once.Do(func() {
			signal.Stop(ch)
			close(done)
		})
	}
}

type processStatus struct {
	code   int
	sig    syscall.Signal
	sigged bool
}

func (s processStatus) ExitCode() int          { return s.code }
func (s processStatus) Signal() syscall.Signal { return s.sig }
func (s processStatus) Signaled() bool         { return s.sigged }

func exitStatus(err *exec.ExitError) (processStatus, bool) {
	ws, ok := err.Sys().(syscall.WaitStatus)
	if !ok {
		return processStatus{}, false
	}
	return processStatus{code: ws.ExitStatus()}, true
}

func raiseSelf(sig syscall.Signal) error {
	proc, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return proc.Signal(sig)
}

// supportsAvx2Windows mirrors the PowerShell IsProcessorFeaturePresent(40)
// loop over powershell.exe, pwsh.exe, pwsh, powershell with 3s timeout.
// Mirrors spawnSync timeout:3000 per executable in lildax.cjs: timeout or
// non-zero status continues to the next executable, never fails outright.
func supportsAvx2Windows() bool {
	command := `(Add-Type -MemberDefinition "[DllImport(""kernel32.dll"")] public static extern bool IsProcessorFeaturePresent(int ProcessorFeature);" -Name Kernel32 -Namespace Win32 -PassThru)::IsProcessorFeaturePresent(40)`
	for _, exe := range []string{"powershell.exe", "pwsh.exe", "pwsh", "powershell"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", command)
		hideWindow(cmd)
		out, err := cmd.Output()
		cancel()
		if err != nil {
			continue
		}
		switch strings.TrimSpace(strings.ToLower(string(out))) {
		case "true", "1":
			return true
		case "false", "0":
			return false
		}
	}
	return false
}
