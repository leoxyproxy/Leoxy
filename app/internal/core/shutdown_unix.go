//go:build unix

// This file lists the shutdown signals supported on Unix systems.
package core

import (
	"os"
	"syscall"
)

// ShutdownSignals returns the interrupt and termination signals handled on Unix.
func ShutdownSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
