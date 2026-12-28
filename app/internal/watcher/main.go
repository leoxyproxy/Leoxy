// This file samples process health and coordinates reporting and webhook alerts.
package watcher

import (
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/metrics"
	"strings"
	"time"
)

// Sample holds one snapshot of process memory, runtime activity, and host memory.
// MemoryBytes is the runtime's total allocated memory after subtracting released heap.
type Sample struct {
	At            time.Time // Time at which the runtime metrics were collected.
	MemoryBytes   uint64    // Allocated runtime memory after subtracting released heap pages.
	TotalRAMBytes uint64    // Physical memory installed on the host, when supported.
	HeapBytes     uint64    // Bytes occupied by live heap objects.
	Goroutines    uint64    // Number of goroutines currently known to the runtime.
	CPUSeconds    float64   // Cumulative CPU time reported by the Go runtime.
}

// Options configures the watch interval, resource threshold, report output, and alerts.
type Options struct {
	Project     string        // Label stored in reports; falls back to the working directory name.
	LimitMB     int           // Memory threshold in mebibytes; values at or below zero disable monitoring.
	Interval    time.Duration // Sampling period; non-positive values use the five-second default.
	Cooldown    time.Duration // Minimum time between alerts; non-positive values use five minutes.
	HeapProfile bool          // Whether to capture a heap profile for each reported breach.
	WebhookURL  string        // Optional HTTP(S) destination for reports; only public IPs are allowed.
	Dir         string        // Report directory; an empty value uses leoxy/log.
}

// sampleNames lists runtime/metrics values collected by ReadSample in matching order.
var sampleNames = []string{
	"/memory/classes/total:bytes",
	"/memory/classes/heap/released:bytes",
	"/memory/classes/heap/objects:bytes",
	"/sched/goroutines:goroutines",
	"/cpu/classes/total:cpu-seconds",
}

// uintValue reads an unsigned runtime metric and returns zero for other metric kinds.
func uintValue(sample metrics.Sample) uint64 {
	if sample.Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return sample.Value.Uint64()
}

// floatValue reads a floating-point runtime metric and returns zero for other kinds.
func floatValue(sample metrics.Sample) float64 {
	if sample.Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return sample.Value.Float64()
}

// ReadSample collects the configured runtime metrics and the platform's total RAM.
// The memory value excludes heap pages already returned to the operating system.
func ReadSample() Sample {
	samples := make([]metrics.Sample, len(sampleNames))
	for i, name := range sampleNames {
		samples[i].Name = name
	}
	metrics.Read(samples)

	total := uintValue(samples[0])
	released := uintValue(samples[1])
	var memory uint64
	if total > released {
		memory = total - released
	}

	return Sample{
		At:            time.Now(),
		MemoryBytes:   memory,
		HeapBytes:     uintValue(samples[2]),
		Goroutines:    uintValue(samples[3]),
		CPUSeconds:    floatValue(samples[4]),
		TotalRAMBytes: totalRAMBytes(),
	}
}

// Start launches the periodic resource monitor and returns without blocking.
// Monitoring is disabled when the limit is non-positive or the report directory
// cannot be prepared; done stops the sampling goroutine.
func Start(options Options, onSample func(Sample), done <-chan struct{}) {
	if options.LimitMB <= 0 {
		return
	}
	if options.Interval <= 0 {
		options.Interval = 5 * time.Second
	}
	if options.Cooldown <= 0 {
		options.Cooldown = 5 * time.Minute
	}
	if options.Dir == "" {
		options.Dir = filepath.Join("leoxy", "log")
	}
	if err := os.MkdirAll(options.Dir, 0700); err != nil {
		log.Printf("memory monitor disabled: %v", err)
		return
	}

	project := strings.TrimSpace(options.Project)
	if project == "" {
		if workingDir, err := os.Getwd(); err == nil {
			project = filepath.Base(workingDir)
		}
	}
	hostname, _ := os.Hostname()
	webhook := validWebhook(options.WebhookURL)
	limit := uint64(options.LimitMB) * 1024 * 1024
	client := webhookClient(&http.Client{})

	writer := &Writer{
		Dir:         options.Dir,
		Project:     project,
		Hostname:    hostname,
		Started:     time.Now(),
		HeapProfile: options.HeapProfile,
	}

	watcher := &Watcher{
		limit:    limit,
		cooldown: options.Cooldown,
		onBreach: func(sample Sample) {
			report, err := writer.Write(sample, limit)
			if err != nil {
				log.Printf("memory report failed: %v", err)
				return
			}
			log.Printf("resource limit exceeded: project=%s memory_mb=%d limit_mb=%d cpu_seconds=%.2f", project, sample.MemoryBytes>>20, options.LimitMB, sample.CPUSeconds)
			// Persist the report even when alert delivery is disabled or unavailable.
			if webhook == "" {
				return
			}
			// Send alerts asynchronously so a slow webhook cannot stall sampling.
			go func() {
				if err := Notify(client, webhook, report); err != nil {
					log.Printf("memory webhook failed: %v", err)
				}
			}()
		},
	}

	go func() {
		ticker := time.NewTicker(options.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				sample := ReadSample()
				if onSample != nil {
					onSample(sample)
				}
				watcher.step(sample)
			}
		}
	}()

	log.Printf("memory monitor started: project=%s limit_mb=%d interval=%s cooldown=%s", project, options.LimitMB, options.Interval, options.Cooldown)
}

// validWebhook accepts only absolute HTTP(S) URLs with a host and drops malformed values.
func validWebhook(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	target, err := url.Parse(value)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		log.Printf("memory webhook ignored: url must use http or https and include a host")
		return ""
	}
	return target.String()
}
