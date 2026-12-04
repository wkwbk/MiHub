//go:build !windows

package probe

import "os/exec"

func applySysProcAttr(_ *exec.Cmd) {}
