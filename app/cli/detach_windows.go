//go:build windows

// This file configures detached process creation on Windows.
package main

import (
	"os/exec"
	"syscall"
)

// detach sets Windows process flags that let the server continue after the CLI exits.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000208}
}
