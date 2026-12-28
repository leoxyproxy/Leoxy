// This file defines the CLI restart command and its process coordination helpers.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	platform "github.com/elrefai99/Leoxy/app/internal/core"

	"github.com/spf13/cobra"
)

// logPath and startupGrace control restart logging and the child startup check window.
const (
	logPath      = "leoxy/log/leoxy.log"
	startupGrace = 2 * time.Second
)

// restartCmd serializes restart operations, stops the old process, and launches a replacement.
var restartCmd = &cobra.Command{
	Use:     "restart",
	Short:   "Restart the server in the background",
	Long:    "Restart Leoxy in the background. Server output is appended to leoxy/log/leoxy.log, and the process ID is stored under leoxy/keys/.",
	Example: "  leoxy restart",
	RunE: func(cmd *cobra.Command, args []string) error {
		pidPath, err := filepath.Abs(pidFile)
		if err != nil {
			return fmt.Errorf("resolve PID file path: %w", err)
		}
		logAbs, err := filepath.Abs(logPath)
		if err != nil {
			return fmt.Errorf("resolve log path: %w", err)
		}
		executable, err := resolveExecutable()
		if err != nil {
			return err
		}

		runArgs := []string{"run"}
		if configFile != "" {
			abs, err := filepath.Abs(configFile)
			if err != nil {
				return fmt.Errorf("resolve config path: %w", err)
			}
			runArgs = append(runArgs, "--config", abs)
		}
		if dataDir != "" {
			abs, err := filepath.Abs(dataDir)
			if err != nil {
				return fmt.Errorf("resolve data dir: %w", err)
			}
			runArgs = append(runArgs, "--data-dir", abs)
		}

		for _, dir := range []string{filepath.Dir(pidPath), filepath.Dir(logAbs)} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return fmt.Errorf("create directory %s: %w", dir, err)
			}
		}

		release, err := acquireLock(pidPath + ".lock")
		if err != nil {
			return err
		}
		defer release()

		logFile, err := os.OpenFile(logAbs, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return fmt.Errorf("open Leoxy log file: %w", err)
		}
		defer func() {
			if err := logFile.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "close log file: %v\n", err)
			}
		}()

		// Do not let Ctrl+C / SIGTERM leave us between stop and start.
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		defer signal.Reset(os.Interrupt, syscall.SIGTERM)

		// Preserve the PID file if shutdown fails because it may still identify a live server.
		if pid, running := currentServer(pidPath); running {
			if err := stopServer(pid); err != nil {
				// PID file intentionally kept: the process may still be alive.
				return err
			}
		}
		_ = os.Remove(pidPath)

		if _, err := fmt.Fprintf(logFile, "\n--- restart %s ---\n", time.Now().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("write restart log header: %w", err)
		}

		// Launch the replacement with the same resolved executable and requested CLI paths.
		process := exec.Command(executable, runArgs...)
		process.Stdout = logFile
		process.Stderr = logFile
		detach(process)

		if err := process.Start(); err != nil {
			return fmt.Errorf("start Leoxy process: %w", err)
		}

		if err := writePIDAtomic(pidPath, process.Process.Pid); err != nil {
			_ = process.Process.Kill()
			return fmt.Errorf("write PID file: %w", err)
		}

		exited := make(chan error, 1)
		go func() { exited <- process.Wait() }()

		// A process that exits during this grace period failed before becoming a stable server.
		select {
		case werr := <-exited:
			_ = os.Remove(pidPath)
			return fmt.Errorf("leoxy exited during startup (%v), see %s", werr, logAbs)
		case <-time.After(startupGrace):
		}

		fmt.Printf("Leoxy restarted (PID %d)\n", process.Process.Pid)
		return nil
	},
}

// resolveExecutable returns a usable binary path and fails early if it is gone
// (e.g. replaced mid-deploy; Linux reports "<path> (deleted)").
func resolveExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate Leoxy executable: %w", err)
	}
	exe = strings.TrimSuffix(exe, " (deleted)")
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("leoxy executable not accessible at %s: %w", exe, err)
	}
	return exe, nil
}

// currentServer returns the tracked PID only if it is alive and is Leoxy.
// Stale, corrupt or foreign PID files are cleaned up and reported as "not running".
func currentServer(pidPath string) (int, bool) {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 1 || pid == os.Getpid() {
		fmt.Fprintln(os.Stderr, "warning: invalid PID file, ignoring")
		_ = os.Remove(pidPath)
		return 0, false
	}
	if !platform.ProcessRunning(pid) || !platform.ProcessMatches(pid, "leoxy") {
		_ = os.Remove(pidPath)
		return 0, false
	}
	return pid, true
}

// stopServer returns nil only once the process is confirmed gone.
func stopServer(pid int) error {
	if err := platform.RequestStop(pid); err != nil {
		if !platform.ProcessRunning(pid) {
			return nil // already exited (ESRCH-equivalent)
		}
		// Graceful signalling unavailable (e.g. Windows): escalate.
		return forceAndConfirm(pid)
	}

	if platform.WaitStopped(pid, stopTimeout) {
		return nil
	}
	// PID may have been recycled while we waited: the original Leoxy is gone.
	if !platform.ProcessMatches(pid, "leoxy") {
		return nil
	}
	return forceAndConfirm(pid)
}

// forceAndConfirm sends the force-stop signal and verifies that the process exits within the timeout.
func forceAndConfirm(pid int) error {
	if err := platform.ForceStop(pid); err != nil && platform.ProcessRunning(pid) {
		return fmt.Errorf("could not stop server with PID %d: %w", pid, err)
	}
	if !platform.WaitStopped(pid, stopTimeout) {
		return fmt.Errorf("server with PID %d did not exit after force stop", pid)
	}
	return nil
}

// acquireLock uses exclusive file creation to serialize concurrent restart commands and clears dead-owner locks.
func acquireLock(path string) (func(), error) {
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = fmt.Fprint(f, os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create lock file: %w", err)
		}
		data, _ := os.ReadFile(path)
		holder, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		if holder > 0 && platform.ProcessRunning(holder) {
			return nil, fmt.Errorf("another leoxy start/stop/restart is in progress (PID %d)", holder)
		}
		_ = os.Remove(path) // holder died without cleaning up
	}
	return nil, fmt.Errorf("could not acquire lock %s", path)
}

// writePIDAtomic writes to a sibling temporary file before replacing the tracked PID file.
func writePIDAtomic(path string, pid int) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(pid)), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
