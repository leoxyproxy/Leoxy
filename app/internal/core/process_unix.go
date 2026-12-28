//go:build unix

// This file implements process control and identity checks on Unix systems.
package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

// RequestStop asks a Unix process to exit by sending SIGTERM.
func RequestStop(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

// ForceStop terminates a Unix process immediately with SIGKILL.
func ForceStop(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

// ProcessRunning checks liveness with signal zero, which does not deliver a signal.
// EPERM still means the process exists even when this caller cannot signal it.
func ProcessRunning(pid int) bool {
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

// ProcessMatches checks the process command line for the requested name.
// If /proc cannot be read, it reports a match; callers may then accept or signal an unidentified process.
func ProcessMatches(pid int, name string) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return true
	}
	return strings.Contains(string(data), name)
}
