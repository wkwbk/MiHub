//go:build linux

package probe

import (
	"errors"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
)

type probeChildStartReq struct {
	cmd  *exec.Cmd
	done chan error
}

var (
	probeChildStarterOnce sync.Once
	probeChildStartCh     chan probeChildStartReq
)

func startChildCmd(cmd *exec.Cmd) error {
	if cmd == nil {
		return nil
	}
	probeChildStarterOnce.Do(func() {
		ch := make(chan probeChildStartReq)
		probeChildStartCh = ch
		go func() {
			// Pin one long-lived OS thread so Go M-thread exit never triggers Pdeathsig mid-probe.
			runtime.LockOSThread()
			for req := range ch {
				req.done <- req.cmd.Start()
			}
		}()
	})
	done := make(chan error, 1)
	probeChildStartCh <- probeChildStartReq{cmd: cmd, done: done}
	return <-done
}

func applySysProcAttr(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
}

func isTransientExecOSError(err error) bool {
	return errors.Is(err, syscall.ETXTBSY)
}

func isAntivirusOSError(_ error) bool {
	return false
}
