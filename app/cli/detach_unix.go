//go:build unix

// This file configures detached process creation on Unix systems.
package main

import (
	"os/exec"
	"syscall"
)

// detach starts the child in a new Unix session so it can outlive the CLI process.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
