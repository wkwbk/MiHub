//go:build !linux && !windows

package main

import (
	"os/exec"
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
}

func startChildCmd(cmd *exec.Cmd) error {
	return cmd.Start()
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
