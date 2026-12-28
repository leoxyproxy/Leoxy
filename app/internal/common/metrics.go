// Package common provides shared request metrics, logging, and client IP helpers.
package common

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// requestMetricKey groups request totals by method and registered route pattern.
type requestMetricKey struct {
	method string
	route  string
}

// requestMetricSnapshot is a stable copy of a request counter for sorted output.
type requestMetricSnapshot struct {
	key   requestMetricKey
	count uint64
}

// statusMetricSnapshot is a stable copy of a response status counter for output.
type statusMetricSnapshot struct {
	status int
	count  uint64
}

// Metrics stores concurrent request, status, duration, and memory measurements.
type Metrics struct {
	requests    sync.Map
	status      sync.Map
	requestTime atomic.Int64
	memoryBytes atomic.Uint64
}

// SetMemory updates the latest process-memory gauge value.
func (metrics *Metrics) SetMemory(value uint64) {
	metrics.memoryBytes.Store(value)
}

// NewMetrics returns an empty metrics registry ready for middleware use.
func NewMetrics() *Metrics {
	return &Metrics{}
}

// Middleware records requests using the route pattern selected by net/http.
func (metrics *Metrics) Middleware(next http.Handler) http.Handler {
	return metrics.MiddlewareWithRoute(next, func(r *http.Request) string { return r.Pattern })
}

// MiddlewareWithRoute records request totals, response status, and elapsed time.
// routeFor should return stable templates so metric labels do not grow per URL.
func (metrics *Metrics) MiddlewareWithRoute(next http.Handler, routeFor func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		writer := acquireStatusWriter(w)
		defer releaseStatusWriter(writer)
		next.ServeHTTP(writer, r)

		status := writer.status
		if status == 0 {
			status = http.StatusOK
		}
		elapsed := time.Since(started)
		route := routeFor(r)
		if route == "" {
			route = "unmatched"
		}
		requests, statuses := metrics.counters(requestMetricKey{method: r.Method, route: route}, status)
		requests.Add(1)
		statuses.Add(1)
		metrics.requestTime.Add(int64(elapsed))
	})
}

// counters finds or creates the atomic counters for one method/route and status pair.
func (metrics *Metrics) counters(key requestMetricKey, status int) (*atomic.Uint64, *atomic.Uint64) {
	var requests *atomic.Uint64
	if counter, ok := metrics.requests.Load(key); ok {
		requests = counter.(*atomic.Uint64)
	} else {
		storedKey := requestMetricKey{method: strings.Clone(key.method), route: strings.Clone(key.route)}
		counter, _ := metrics.requests.LoadOrStore(storedKey, new(atomic.Uint64))
		requests = counter.(*atomic.Uint64)
	}

	var statuses *atomic.Uint64
	if counter, ok := metrics.status.Load(status); ok {
		statuses = counter.(*atomic.Uint64)
	} else {
		counter, _ := metrics.status.LoadOrStore(status, new(atomic.Uint64))
		statuses = counter.(*atomic.Uint64)
	}
	return requests, statuses
}

// Handler writes the current measurements in Prometheus text exposition format.
// It snapshots values before sorting so requests can keep updating counters.
func (metrics *Metrics) Handler(w http.ResponseWriter, r *http.Request) {
	requests := make([]requestMetricSnapshot, 0)
	metrics.requests.Range(func(key, value any) bool {
		requests = append(requests, requestMetricSnapshot{key: key.(requestMetricKey), count: value.(*atomic.Uint64).Load()})
		return true
	})
	statuses := make([]statusMetricSnapshot, 0)
	metrics.status.Range(func(status, value any) bool {
		statuses = append(statuses, statusMetricSnapshot{status: status.(int), count: value.(*atomic.Uint64).Load()})
		return true
	})
	requestTime := metrics.requestTime.Load()
	memoryBytes := metrics.memoryBytes.Load()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	if _, err := fmt.Fprintln(w, "# TYPE leoxy_requests_total counter"); err != nil {
		return
	}
	sort.Slice(requests, func(i, j int) bool {
		if requests[i].key.method == requests[j].key.method {
			return requests[i].key.route < requests[j].key.route
		}
		return requests[i].key.method < requests[j].key.method
	})
	for _, request := range requests {
		if _, err := fmt.Fprintf(w, "leoxy_requests_total{route=%q} %d\n", request.key.method+" "+request.key.route, request.count); err != nil {
			return
		}
	}

	if _, err := fmt.Fprintln(w, "# TYPE leoxy_responses_total counter"); err != nil {
		return
	}
	sort.Slice(statuses, func(i, j int) bool { return statuses[i].status < statuses[j].status })
	for _, response := range statuses {
		if _, err := fmt.Fprintf(w, "leoxy_responses_total{status=%q} %d\n", fmt.Sprint(response.status), response.count); err != nil {
			return
		}
	}

	_, _ = fmt.Fprintf(w, "leoxy_request_duration_seconds_total %f\n", time.Duration(requestTime).Seconds())
	_, _ = fmt.Fprintln(w, "# TYPE leoxy_memory_bytes gauge")
	_, _ = fmt.Fprintf(w, "leoxy_memory_bytes %d\n", memoryBytes)
}
