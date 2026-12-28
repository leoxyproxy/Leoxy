// This file parses benchmark options, coordinates workers, and prints results.
package benchmark

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/elrefai99/Leoxy/tools/internal/fs"
)

// Run validates benchmark options, executes concurrent requests, and prints and saves results.
func Run() int {
	// Register flags before parsing so repeated header flags and duration values use flag's standard syntax.
	var headers headerFlags
	target := flag.String("url", "", "Leoxy URL")
	method := flag.String("method", http.MethodGet, "HTTP method")
	body := flag.String("body", "", "Request body")
	bodySize := flag.Int("body-size", 0, "Generated request body size in bytes")
	chunked := flag.Bool("chunked", false, "Send the body with unknown length (chunked)")
	duration := flag.Duration("duration", 0, "Test duration")
	requestLimit := flag.Int("request", 0, "Total request limit")
	concurrency := flag.Int("concurrency", 0, "Concurrent workers")
	expect := flag.String("expect", "", "Comma separated accepted statuses (default: 2xx and 3xx)")
	pprofURL := flag.String("pprof", "", "Optional Leoxy heap profile URL")
	profileOut := flag.String("profile-out", "docs/leoxy-heap.pb.gz", "Heap profile output file")
	flag.Var(&headers, "header", "Request header as 'Key: Value' (repeatable)")
	flag.Parse()

	expected, err := parseExpect(*expect)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if *target == "" || *concurrency < 1 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "url, concurrency and duration are required")
		return 2
	}

	// A generated body size takes precedence over the literal body flag.
	payload := []byte(*body)
	if *bodySize > 0 {
		payload = bytes.Repeat([]byte("a"), *bodySize)
	}

	cfg := config{
		target:  *target,
		method:  strings.ToUpper(*method),
		headers: headers,
		payload: payload,
		chunked: *chunked,
		limit:   int64(*requestLimit),
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        *concurrency * 2,
			MaxIdleConnsPerHost: *concurrency,
			MaxConnsPerHost:     *concurrency,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			// Keep redirect responses visible as benchmark results instead of following them.
			return http.ErrUseLastResponse
		},
	}
	defer client.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()

	var memBefore, memAfter runtime.MemStats
	// Collect a clean baseline so reported allocation totals reflect this run's client work.
	runtime.GC()
	runtime.ReadMemStats(&memBefore)

	var attempts atomic.Int64
	results := make([]result, *concurrency)
	var wg sync.WaitGroup
	start := time.Now()
	for i := range results {
		results[i].statuses = map[int]uint64{}
		wg.Add(1)
		go func(out *result) {
			defer wg.Done()
			worker(ctx, client, cfg, &attempts, out)
		}(&results[i])
	}
	// Workers own separate result slots; wait before reading or merging those slices and maps.
	wg.Wait()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&memAfter)

	statuses := map[int]uint64{}
	latencies := make([]time.Duration, 0, 1024)
	var totalBytes uint64
	for i := range results {
		for code, count := range results[i].statuses {
			statuses[code] += count
		}
		latencies = append(latencies, results[i].latencies...)
		totalBytes += results[i].bytes
	}
	// Sorting once supports nearest-rank percentiles and a stable maximum lookup below.
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })

	var total, okCount, failed uint64
	codes := make([]int, 0, len(statuses))
	for code, count := range statuses {
		codes = append(codes, code)
		total += count
		if accepted(code, expected) {
			okCount += count
		} else {
			failed += count
		}
	}
	// Sort status codes for deterministic terminal and report output.
	sort.Ints(codes)

	fmt.Println("\n========== Leoxy Network ==========")
	fmt.Printf("Target: %s %s\n", cfg.method, cfg.target)
	fmt.Printf("Duration: %s\n", elapsed.Round(time.Millisecond))
	fmt.Printf("Concurrency: %d\n", *concurrency)
	fmt.Printf("Total requests: %d\n", total)
	fmt.Printf("Accepted: %d\n", okCount)
	fmt.Printf("Rejected: %d\n", failed)
	fmt.Printf("Throughput: %.2f req/s\n", float64(okCount)/elapsed.Seconds())
	fmt.Printf("Response Throughput: %.2f MB/s\n", float64(totalBytes)/elapsed.Seconds()/1e6)

	fmt.Println("\nStatus codes:")
	for _, code := range codes {
		label := strconv.Itoa(code)
		if code == 0 {
			label = "error"
		}
		fmt.Printf("  %-6s %d\n", label, statuses[code])
	}

	if len(latencies) > 0 {
		// Requests cancelled during client.Do are excluded; body-read errors and completed responses
		// retain their timings, as do other request errors that are recorded by the worker.
		printLatencyHistogram(latencies)
		fmt.Println("\nResponse time distribution:")
		for _, p := range []float64{10, 25, 50, 75, 90, 95, 99, 99.9, 99.99} {
			fmt.Printf("  %5.2f%% in %.4f ms\n", p, float64(percentile(latencies, p))/float64(time.Millisecond))
		}
		fmt.Println("\nLatency:")
		fmt.Printf("  p50: %s\n", percentile(latencies, 50))
		fmt.Printf("  p95: %s\n", percentile(latencies, 95))
		fmt.Printf("  p99: %s\n", percentile(latencies, 99))
		fmt.Printf("  max: %s\n", latencies[len(latencies)-1])
	}

	report := runReport{
		StartedAt: start.UTC(), Target: reportTarget(cfg.target), Method: cfg.method,
		Duration: elapsed, Concurrency: *concurrency, RequestLimit: *requestLimit,
		TotalRequests: total, Accepted: okCount, Rejected: failed,
		RequestsPerSecond:   float64(okCount) / elapsed.Seconds(),
		ResponseMBPerSecond: float64(totalBytes) / elapsed.Seconds() / 1e6,
		StatusCodes:         statuses,
		ClientMemory: memoryReport{
			HeapInUseBytes:      memAfter.HeapInuse,
			TotalAllocatedBytes: memAfter.TotalAlloc - memBefore.TotalAlloc,
			MallocAllocations:   memAfter.Mallocs - memBefore.Mallocs,
		},
	}
	if len(latencies) > 0 {
		// Omit latency sections when no request produced a timing sample.
		report.Histogram = latencyHistogram(latencies)
		report.Latency = &latencyReport{
			P50: percentile(latencies, 50), P95: percentile(latencies, 95),
			P99: percentile(latencies, 99), Max: latencies[len(latencies)-1],
		}
		for _, p := range []float64{10, 25, 50, 75, 90, 95, 99, 99.9, 99.99} {
			report.Distribution = append(report.Distribution, latencyPoint{Percentile: p, Latency: percentile(latencies, p)})
		}
	}

	fmt.Println("\n========== Client Memory ==========")
	fmt.Printf("Heap in use: %.2f MiB\n", float64(memAfter.HeapInuse)/1024/1024)
	fmt.Printf("Total allocated: %.2f MiB\n", float64(memAfter.TotalAlloc-memBefore.TotalAlloc)/1024/1024)
	fmt.Printf("Malloc allocations: %d\n", memAfter.Mallocs-memBefore.Mallocs)
	fmt.Println("(These values belong to this tool, not Leoxy)")

	code := 0
	if failed > 0 {
		// Any status or transport/read error not accepted by -expect makes the command report failure.
		code = 1
	}

	var profileErr error
	if *pprofURL != "" {
		// Profiling is an optional follow-up request; benchmark results are still saved if it fails.
		if err := fs.SaveHeapProf(client, *pprofURL, *profileOut); err != nil {
			fmt.Fprintf(os.Stderr, "Heap profile failed: %v\n", err)
			profileErr = err
		} else {
			fmt.Printf("\nLeoxy heap profile saved %s\n", *profileOut)
			fmt.Printf("Analyze with: go tool pprof -top %s\n", *profileOut)
			report.HeapProfile = *profileOut
		}
	}
	if err := saveRunReport(report); err != nil {
		fmt.Fprintf(os.Stderr, "Benchmark report failed: %v\n", err)
		return 1
	}
	fmt.Println("\nBenchmark report saved under docs/bench")
	if profileErr != nil {
		return 1
	}

	return code
}
