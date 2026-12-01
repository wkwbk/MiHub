//go:build linux

package sysmon

import "syscall"

// readRootDiskUsage returns used and total bytes for "/" using syscall.Statfs.
func readRootDiskUsage() (used, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return 0, 0
	}
	if st.Bsize <= 0 {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	total = st.Blocks * bsize
	free := st.Bfree * bsize
	if free > total {
		free = total
	}
	return total - free, total
}
