//go:build !windows && !linux

package probe

import "os/exec"

func applySysProcAttr(_ *exec.Cmd) {}

func isTransientExecOSError(_ error) bool { return false }

func isAntivirusOSError(_ error) bool { return false }
