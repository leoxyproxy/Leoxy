// This file writes memory reports and heap profiles and prunes older artifacts.
package watcher

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"time"
)

// keepReports caps the number of matching report or profile files retained per directory.
const keepReports = 20

// Report is the JSON payload written for a threshold breach and sent to webhooks.
type Report struct {
	Project       string    `json:"project"`                // Human-readable service or project label.
	Hostname      string    `json:"hostname"`               // Host that produced the report.
	PID           int       `json:"pid"`                    // Process ID of the monitored Go process.
	At            time.Time `json:"at"`                     // UTC timestamp of the sampled breach.
	UptimeSeconds int64     `json:"uptime_seconds"`         // Elapsed time since the monitor started.
	LimitBytes    uint64    `json:"limit_bytes"`            // Configured memory threshold in bytes.
	MemoryBytes   uint64    `json:"memory_bytes"`           // Runtime memory usage at the sample time.
	TotalRAMBytes uint64    `json:"total_ram_bytes"`        // Host physical RAM, or zero if unavailable.
	HeapBytes     uint64    `json:"heap_bytes"`             // Bytes used by heap objects at the sample time.
	Goroutines    uint64    `json:"goroutines"`             // Number of live runtime goroutines.
	CPUSeconds    float64   `json:"cpu_seconds"`            // Cumulative runtime CPU time in seconds.
	DiskBytes     uint64    `json:"disk_bytes"`             // Total size of files under the report directory.
	HeapProfile   string    `json:"heap_profile,omitempty"` // Profile path, omitted when none was saved.
}

// Writer supplies host and run metadata used when writing resource reports.
type Writer struct {
	Dir         string    // Directory where JSON reports are written.
	Project     string    // Project label copied into each report.
	Hostname    string    // Host label copied into each report.
	Started     time.Time // Monitor start time used to calculate uptime.
	HeapProfile bool      // Enables a heap profile alongside each report.
}

// Write records a report for sample and optionally captures a heap profile.
// Profile failures are logged but do not prevent the JSON report from being saved.
func (w *Writer) Write(sample Sample, limit uint64) (Report, error) {
	stamp := sample.At.UTC().Format("20060102T150405Z")
	report := Report{
		Project:       w.Project,
		Hostname:      w.Hostname,
		PID:           os.Getpid(),
		At:            sample.At.UTC(),
		UptimeSeconds: int64(sample.At.Sub(w.Started).Seconds()),
		LimitBytes:    limit,
		MemoryBytes:   sample.MemoryBytes,
		TotalRAMBytes: sample.TotalRAMBytes,
		HeapBytes:     sample.HeapBytes,
		Goroutines:    sample.Goroutines,
		CPUSeconds:    sample.CPUSeconds,
		DiskBytes:     directorySize(w.Dir),
	}

	if w.HeapProfile {
		// Keep profiles beside the report directory in a separate pprof directory.
		profileDir := filepath.Join(filepath.Dir(w.Dir), "pprof")
		if err := os.MkdirAll(profileDir, 0700); err != nil {
			log.Printf("heap profile directory failed: %v", err)
		} else {
			profilePath := filepath.Join(profileDir, "heap-"+stamp+".pprof")
			if err := writeHeapProfile(profilePath); err != nil {
				log.Printf("heap profile failed: %v", err)
			} else {
				report.HeapProfile = profilePath
			}
		}
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return report, err
	}
	if err := writeAtomic(filepath.Join(w.Dir, "memory-report-"+stamp+".json"), data); err != nil {
		return report, err
	}

	prune(w.Dir, "memory-report-*.json")
	prune(filepath.Join(filepath.Dir(w.Dir), "pprof"), "heap-*.pprof")
	return report, nil
}

// directorySize totals regular-file sizes below dir, ignoring entries it cannot read.
func directorySize(dir string) uint64 {
	var size uint64
	_ = filepath.WalkDir(dir, func(_ string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err == nil && info.Size() > 0 {
			size += uint64(info.Size())
		}
		return nil
	})
	return size
}

// writeHeapProfile writes the current Go heap profile; newly created files use owner-only permissions.
func writeHeapProfile(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if err := pprof.Lookup("heap").WriteTo(file, 0); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
}

// writeAtomic writes beside the destination and renames the completed temporary file
// so readers do not observe a partially written report.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close(), os.Remove(tmp.Name()))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return os.Rename(tmp.Name(), path)
}

// prune keeps the lexically newest matching timestamped files up to keepReports.
func prune(dir, pattern string) {
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(matches) <= keepReports {
		return
	}
	sort.Strings(matches)
	for _, path := range matches[:len(matches)-keepReports] {
		_ = os.Remove(path)
	}
}
