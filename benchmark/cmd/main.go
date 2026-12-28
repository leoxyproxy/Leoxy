// This file starts the benchmark command and returns its exit status.
package main

import (
	"os"

	benchmark "github.com/elrefai99/Leoxy/tools/internal/src"
)

// main returns the benchmark runner's status as the process exit code.
func main() {
	// Preserve the benchmark runner's status as the command's process exit code.
	os.Exit(benchmark.Run())
}
