//go:build linux

package main

import (
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
)

const childStopGraceTimeout = 2 * time.Second

func prepareChildCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
}

type childStartReq struct {
	cmd  *exec.Cmd
	done chan error
}

var (
	childStarterOnce sync.Once
	childStartCh     chan childStartReq
)

func initChildStarter() {
	childStarterOnce.Do(func() {
		ch := make(chan childStartReq)
		childStartCh = ch
		go func() {
			// Pin a single long-lived OS thread for all child forks so Go M teardown never fires Pdeathsig.
			runtime.LockOSThread()
			for req := range ch {
				req.done <- req.cmd.Start()
			}
		}()
	})
}

func startChildCmd(cmd *exec.Cmd) error {
	initChildStarter()
	done := make(chan error, 1)
	childStartCh <- childStartReq{cmd: cmd, done: done}
	return <-done
}

func terminateChildProcess(cmd *exec.Cmd, waitDone <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGTERM)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)

	if waitDone != nil {
		timer := time.NewTimer(childStopGraceTimeout)
		defer timer.Stop()
		select {
		case <-waitDone:
			return
		case <-timer.C:
		}
		if pid > 0 {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
		_ = cmd.Process.Kill()
		<-waitDone
		return
	}
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
}
