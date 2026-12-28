//go:build !linux && !windows && !darwin

// This file provides a zero-valued memory fallback on unsupported platforms.
package watcher

// totalRAMBytes reports zero when no supported host-memory API is available.
func totalRAMBytes() uint64 {
	return 0
}
