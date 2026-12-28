//go:build linux

// This file reads total physical memory from Linux system information.
package watcher

import "golang.org/x/sys/unix"

// totalRAMBytes converts Linux's memory-page count to bytes using the reported unit size.
func totalRAMBytes() uint64 {
	var info unix.Sysinfo_t
	if err := unix.Sysinfo(&info); err != nil {
		return 0
	}
	return info.Totalram * uint64(info.Unit)
}
