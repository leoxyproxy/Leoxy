package benchmark

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// percentile returns the nearest-rank latency for the requested percentage.
func percentile(values []time.Duration, p float64) time.Duration {
	index := int(math.Ceil(float64(len(values))*p/100)) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index]
}

func printLatencyHistogram(values []time.Duration) {
	const buckets = 11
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
	maxCount := 0
	for _, count := range counts {
		if count > maxCount {
			maxCount = count
		}
	}
	fmt.Println("\nResponse time histogram:")
	for i, count := range counts {
		label := min
		if buckets > 1 {
			label += time.Duration(float64(span) * float64(i) / (buckets - 1))
		}
		bar := int(math.Round(float64(count) * 32 / float64(maxCount)))
		fmt.Printf("  %7.3f ms [%d] %s\n", float64(label)/float64(time.Millisecond), count, strings.Repeat("■", bar))
	}
}
