//go:build !windows && !linux

package probe

import "os/exec"

func applySysProcAttr(_ *exec.Cmd) {}
