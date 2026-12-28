//go:build windows

// This file lists the shutdown signals supported on Windows.
package core

import "os"

// ShutdownSignals returns the interrupt signal handled on Windows.
func ShutdownSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}
