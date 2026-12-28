// This file provides a timeout-based wait for a process to stop.
package core

import "time"

// WaitStopped polls process liveness until the process exits or the timeout elapses.
// It checks once more at the deadline so an exit during the final sleep is observed.
func WaitStopped(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !ProcessRunning(pid) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !ProcessRunning(pid)
}
