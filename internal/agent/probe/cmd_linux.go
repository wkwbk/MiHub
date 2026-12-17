//go:build linux

package probe

import (
	"errors"
	"os/exec"
	"syscall"
)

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
