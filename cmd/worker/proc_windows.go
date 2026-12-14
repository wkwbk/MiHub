//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func prepareChildCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}

func startChildCmd(cmd *exec.Cmd) error {
	return cmd.Start()
}

func terminateChildProcess(cmd *exec.Cmd, waitDone <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	if waitDone != nil {
		<-waitDone
	} else {
		_, _ = cmd.Process.Wait()
	}
}
