// This file calculates latency percentiles and formats response histograms.
package benchmark

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// percentile returns the nearest-rank latency for the requested percentage.
func percentile(values []time.Duration, p float64) time.Duration {
	// The caller sorts values; clamp endpoints to keep 0% and 100% requests in range.
	index := int(math.Ceil(float64(len(values))*p/100)) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index]
}

// latencyHistogram groups sorted measurements into fixed-width buckets across their observed range.
func latencyHistogram(values []time.Duration) []latencyHistogramPoint {
	const buckets = 11
	if len(values) == 0 {
		return nil
	}
	counts := make([]int, buckets)
	min := values[0]
	max := values[len(values)-1]
	span := max - min
	for _, value := range values {
		index := 0
		if span > 0 {
			index = int(float64(value-min) / float64(span) * buckets)
			if index >= buckets {
				index = buckets - 1
			}
		}
		counts[index]++
	}
	// Label each bucket with an evenly spaced point from the minimum to maximum latency.
	histogram := make([]latencyHistogramPoint, buckets)
	for i, count := range counts {
		label := min
		if buckets > 1 {
			label += time.Duration(float64(span) * float64(i) / (buckets - 1))
		}
		histogram[i] = latencyHistogramPoint{Latency: label, Count: count}
	}
	return histogram
}

// printLatencyHistogram builds and writes the textual histogram for the supplied measurements.
func printLatencyHistogram(values []time.Duration) {
	printHistogram(latencyHistogram(values))
}

// printHistogram writes a precomputed histogram and does nothing when it has no buckets.
func printHistogram(histogram []latencyHistogramPoint) {
	if len(histogram) == 0 {
		return
	}
	fmt.Print(formatLatencyHistogram(histogram))
}

// formatLatencyHistogram scales bars relative to the largest bucket and returns aligned text.
func formatLatencyHistogram(histogram []latencyHistogramPoint) string {
	maxCount := 0
	for _, point := range histogram {
		if point.Count > maxCount {
			maxCount = point.Count
		}
	}
	var output strings.Builder
	output.WriteString("\nResponse time histogram:\n")
	for _, point := range histogram {
		bar := 0
		if maxCount > 0 {
			bar = int(math.Round(float64(point.Count) * 32 / float64(maxCount)))
		}
		fmt.Fprintf(&output, "  %7.3f ms [%d] %s\n", float64(point.Latency)/float64(time.Millisecond), point.Count, strings.Repeat("■", bar))
	}
	return output.String()
}
