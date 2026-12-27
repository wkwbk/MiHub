//go:build !windows && !linux

package probe

import "os/exec"

func startChildCmd(cmd *exec.Cmd) error {
	return cmd.Start()
}

func applySysProcAttr(_ *exec.Cmd) {}

func isTransientExecOSError(_ error) bool { return false }

func isAntivirusOSError(_ error) bool { return false }
