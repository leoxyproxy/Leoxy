// This file prepares and saves the benchmark's JSON and Markdown reports.
package benchmark

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// runReport contains the persisted benchmark summary and optional latency/profile details.
type runReport struct {
	StartedAt           time.Time               `json:"started_at"`
	Target              string                  `json:"target"`
	Method              string                  `json:"method"`
	Duration            time.Duration           `json:"duration_ns"`
	Concurrency         int                     `json:"concurrency"`
	RequestLimit        int                     `json:"request_limit"`
	TotalRequests       uint64                  `json:"total_requests"`
	Accepted            uint64                  `json:"accepted"`
	Rejected            uint64                  `json:"rejected"`
	RequestsPerSecond   float64                 `json:"requests_per_second"`
	ResponseMBPerSecond float64                 `json:"response_mb_per_second"`
	StatusCodes         map[int]uint64          `json:"status_codes"`
	Latency             *latencyReport          `json:"latency,omitempty"`
	Distribution        []latencyPoint          `json:"latency_distribution,omitempty"`
	Histogram           []latencyHistogramPoint `json:"-"`
	ClientMemory        memoryReport            `json:"client_memory"`
	HeapProfile         string                  `json:"heap_profile,omitempty"`
}

// latencyReport stores the principal latency percentiles in nanoseconds.
type latencyReport struct {
	P50 time.Duration `json:"p50_ns"`
	P95 time.Duration `json:"p95_ns"`
	P99 time.Duration `json:"p99_ns"`
	Max time.Duration `json:"max_ns"`
}

// latencyPoint pairs one requested percentile with its measured duration.
type latencyPoint struct {
	Percentile float64       `json:"percentile"`
	Latency    time.Duration `json:"latency_ns"`
}

// latencyHistogramPoint stores the bucket label and number of samples in that bucket.
type latencyHistogramPoint struct {
	Latency time.Duration
	Count   int
}

// memoryReport records memory allocations made by the benchmark client process.
type memoryReport struct {
	HeapInUseBytes      uint64 `json:"heap_in_use_bytes"`
	TotalAllocatedBytes uint64 `json:"total_allocated_bytes"`
	MallocAllocations   uint64 `json:"malloc_allocations"`
}

// reportTarget redacts credentials and query values from parseable URLs; unparseable targets are returned unchanged and may retain them.
func reportTarget(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return target
	}
	if parsed.User != nil {
		parsed.User = url.User("REDACTED")
	}
	query := parsed.Query()
	for key := range query {
		query.Set(key, "REDACTED")
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// saveRunReport writes timestamped JSON and Markdown summaries under docs/bench.
func saveRunReport(report runReport) error {
	if err := os.MkdirAll("docs/bench", 0755); err != nil {
		return err
	}
	base := filepath.Join("docs/bench", report.StartedAt.Local().Format("2006-01-02_15-04-05.000000000"))
	jsonData, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(base+".json", append(jsonData, '\n'), 0644); err != nil {
		return err
	}
	return os.WriteFile(base+".md", []byte(formatRunReport(report)), 0644)
}

// latencyChart draws p50, p95 and p99 as a Mermaid bar chart.
func latencyChart(l *latencyReport) string {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	// Start the axis at zero so bar heights stay proportional.
	top := max(ms(l.P99)*1.1, 1)
	return fmt.Sprintf("\n```mermaid\n"+
		"%%%%{init: {\"themeVariables\": {\"xyChart\": {\"plotColorPalette\": \"#0969da\"}}}}%%%%\n"+
		"xychart-beta\n"+
		"    title \"Latency percentiles\"\n"+
		"    x-axis [p50, p95, p99]\n"+
		"    y-axis \"Latency (ms)\" 0 --> %.2f\n"+
		"    bar [%.2f, %.2f, %.2f]\n"+
		"```\n", top, ms(l.P50), ms(l.P95), ms(l.P99))
}

// formatRunReport renders a readable Markdown summary with sorted statuses and optional latency details.
func formatRunReport(report runReport) string {
	text := fmt.Sprintf("# Benchmark result\n\n- Started: %s\n- Target: %s %s\n- Duration: %s\n- Concurrency: %d\n- Request limit: %d\n- Total requests: %d\n- Accepted: %d\n- Rejected: %d\n- Throughput: %.2f req/s\n- Response throughput: %.2f MB/s\n\n## Status codes\n\n", report.StartedAt.Format(time.RFC3339), report.Method, report.Target, report.Duration.Round(time.Millisecond), report.Concurrency, report.RequestLimit, report.TotalRequests, report.Accepted, report.Rejected, report.RequestsPerSecond, report.ResponseMBPerSecond)
	codes := make([]int, 0, len(report.StatusCodes))
	for code := range report.StatusCodes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	for _, code := range codes {
		label := fmt.Sprint(code)
		if code == 0 {
			label = "error"
		}
		text += fmt.Sprintf("- %s: %d\n", label, report.StatusCodes[code])
	}
	if report.Latency != nil {
		text += fmt.Sprintf("\n## Latency\n\n- p50: %s\n- p95: %s\n- p99: %s\n- max: %s\n", report.Latency.P50, report.Latency.P95, report.Latency.P99, report.Latency.Max)
		text += latencyChart(report.Latency)
		text += "\n## Response time histogram\n\n```text" + formatLatencyHistogram(report.Histogram)
		text += "```\n"
		text += "\n## Latency distribution\n\n| Percentile | Latency |\n|---:|---:|\n"
		for _, point := range report.Distribution {
			text += fmt.Sprintf("| %.2f%% | %s |\n", point.Percentile, point.Latency)
		}
	}
	text += fmt.Sprintf("\n## Client memory\n\n- Heap in use: %.2f MiB\n- Total allocated: %.2f MiB\n- Malloc allocations: %d\n", float64(report.ClientMemory.HeapInUseBytes)/1024/1024, float64(report.ClientMemory.TotalAllocatedBytes)/1024/1024, report.ClientMemory.MallocAllocations)
	if report.HeapProfile != "" {
		text += fmt.Sprintf("\n## Heap profile\n\n- Saved to: `%s`\n", report.HeapProfile)
	}
	return text
}
