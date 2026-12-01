//go:build !linux

package sysmon

// readRootDiskUsage gracefully returns zeros on non-Linux hosts.
func readRootDiskUsage() (used, total uint64) {
	return 0, 0
}
