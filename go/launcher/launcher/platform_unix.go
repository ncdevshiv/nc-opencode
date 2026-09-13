//go:build !windows

package launcher

import (
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
)

func forwardSignals(cmd *exec.Cmd) func() {
	ch := make(chan os.Signal, 3)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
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
	// Idempotent: Run calls restore explicitly after Wait and again via
	// defer, so a second call must be a no-op (close(done) twice panics).
	var once sync.Once
	return func() {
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
	if ws.Signaled() {
		return processStatus{code: 128 + int(ws.Signal()), sig: ws.Signal(), sigged: true}, true
	}
	return processStatus{code: ws.ExitStatus()}, true
}

func raiseSelf(sig syscall.Signal) error {
	return syscall.Kill(syscall.Getpid(), sig)
}

func supportsAvx2Windows() bool { return false }
