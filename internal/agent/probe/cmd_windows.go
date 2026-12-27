//go:build windows

package probe

import (
	"errors"
	"os/exec"
	"syscall"
)

func startChildCmd(cmd *exec.Cmd) error {
	return cmd.Start()
}

func applySysProcAttr(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func isTransientExecOSError(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch errno {
	case 5, // ERROR_ACCESS_DENIED
		32, // ERROR_SHARING_VIOLATION
		33: // ERROR_LOCK_VIOLATION
		return true
	default:
		return false
	}
}

func isAntivirusOSError(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch errno {
	case 5, // ERROR_ACCESS_DENIED
		32,  // ERROR_SHARING_VIOLATION
		33,  // ERROR_LOCK_VIOLATION
		225, // ERROR_VIRUS_INFECTED
		226: // ERROR_VIRUS_DELETED
		return true
	default:
		return false
	}
}
