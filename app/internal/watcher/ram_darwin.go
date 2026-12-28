//go:build darwin

// This file reads total physical memory from Darwin system information.
package watcher

import "golang.org/x/sys/unix"

// totalRAMBytes reads the Darwin hw.memsize system value and returns zero on lookup failure.
func totalRAMBytes() uint64 {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return total
}
