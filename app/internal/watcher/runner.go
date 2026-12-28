// This file tracks memory thresholds and cooldowns for watcher alerts.
package watcher

import "time"

// Watcher triggers a callback when sampled memory reaches its limit, subject to cooldown.
type Watcher struct {
	limit    uint64        // Minimum memory usage that triggers an alert.
	cooldown time.Duration // Quiet period after an alert before another can fire.
	last     time.Time     // Sample time of the most recent breach callback.
	onBreach func(Sample)  // Called once for each breach accepted by the cooldown.
}

// step records and reports a threshold breach unless the sample is below the limit
// or the previous breach is still within the cooldown window.
func (w *Watcher) step(sample Sample) bool {
	if sample.MemoryBytes < w.limit {
		return false
	}
	if !w.last.IsZero() && sample.At.Sub(w.last) < w.cooldown {
		return false
	}
	w.last = sample.At
	w.onBreach(sample)
	return true
}
