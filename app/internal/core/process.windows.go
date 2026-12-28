//go:build windows

// This file implements process control and identity checks on Windows.
package core

import (
	"os/exec"
	"strconv"
	"strings"
)

// RequestStop asks Windows to stop the process and its child processes.
func RequestStop(pid int) error {
	return exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T").Run()
}

// ForceStop asks Windows to terminate the process tree immediately.
func ForceStop(pid int) error {
	return exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run()
}

// ProcessRunning checks whether tasklist reports the requested process ID.
func ProcessRunning(pid int) bool {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), strconv.Itoa(pid))
}

// ProcessMatches checks whether the process listing contains the requested name.
func ProcessMatches(pid int, name string) bool {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), strings.ToLower(name))
}
