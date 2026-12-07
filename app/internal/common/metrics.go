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

type requestMetricKey struct {
	method string
	route  string
}

type requestMetricSnapshot struct {
	key   requestMetricKey
	count uint64
}

type statusMetricSnapshot struct {
	status int
	count  uint64
}

type Metrics struct {
	mutex       sync.RWMutex
	requests    map[requestMetricKey]*atomic.Uint64
	status      map[int]*atomic.Uint64
	requestTime atomic.Int64
	memoryBytes atomic.Uint64
}

func (metrics *Metrics) SetMemory(value uint64) {
	metrics.memoryBytes.Store(value)
}

func NewMetrics() *Metrics {
	return &Metrics{
		requests: make(map[requestMetricKey]*atomic.Uint64),
		status:   make(map[int]*atomic.Uint64),
	}
}

func (metrics *Metrics) Middleware(next http.Handler) http.Handler {
	return metrics.MiddlewareWithRoute(next, func(r *http.Request) string { return r.Pattern })
}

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

func (metrics *Metrics) counters(key requestMetricKey, status int) (*atomic.Uint64, *atomic.Uint64) {
	metrics.mutex.RLock()
	requests := metrics.requests[key]
	statuses := metrics.status[status]
	metrics.mutex.RUnlock()
	if requests != nil && statuses != nil {
		return requests, statuses
	}

	metrics.mutex.Lock()
	if requests == nil {
		requests = metrics.requests[key]
		if requests == nil {
			key.method = strings.Clone(key.method)
			key.route = strings.Clone(key.route)
			requests = new(atomic.Uint64)
			metrics.requests[key] = requests
		}
	}
	if statuses == nil {
		statuses = metrics.status[status]
		if statuses == nil {
			statuses = new(atomic.Uint64)
			metrics.status[status] = statuses
		}
	}
	metrics.mutex.Unlock()
	return requests, statuses
}

func (metrics *Metrics) Handler(w http.ResponseWriter, r *http.Request) {
	metrics.mutex.RLock()
	requests := make([]requestMetricSnapshot, 0, len(metrics.requests))
	for key, counter := range metrics.requests {
		requests = append(requests, requestMetricSnapshot{key: key, count: counter.Load()})
	}
	statuses := make([]statusMetricSnapshot, 0, len(metrics.status))
	for status, counter := range metrics.status {
		statuses = append(statuses, statusMetricSnapshot{status: status, count: counter.Load()})
	}
	requestTime := metrics.requestTime.Load()
	memoryBytes := metrics.memoryBytes.Load()
	metrics.mutex.RUnlock()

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
