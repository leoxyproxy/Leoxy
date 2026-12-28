// This file serves health endpoints and checks upstream readiness.
package health

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"
)

var (
	// probeTimeout limits each readiness request and the total group evaluation.
	probeTimeout = 3 * time.Second
	// cacheTTL avoids probing every upstream for each closely spaced health request.
	cacheTTL     = 5 * time.Second
)

// Ping returns the lightweight plain-text response used by the ping endpoint.
func Ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("PONG"))
}

// HealthProxy reports that the local proxy process is running.
func HealthProxy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// Readiness returns a handler that probes upstream groups and caches the result briefly.
// Every group must have at least one responding target for the proxy to be ready.
func Readiness(targetGroups [][]*url.URL) http.HandlerFunc {
	var mx sync.Mutex
	var checkedAt time.Time
	var cached bool

	client := &http.Client{
		Timeout: probeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Redirects are treated as availability responses rather than followed to another host.
	probe := func(ctx context.Context, target *url.URL) bool {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return false
		}
		response, err := client.Do(request)
		if err != nil {
			return false
		}
		_ = response.Body.Close()
		return response.StatusCode < http.StatusInternalServerError
	}

	// Probe peers concurrently; the buffered result channel lets remaining probes finish
	// after an early success without blocking their goroutines on a send.
	groupReady := func(ctx context.Context, targets []*url.URL) bool {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		results := make(chan bool, len(targets))
		for _, target := range targets {
			go func(target *url.URL) { results <- probe(ctx, target) }(target)
		}
		for range targets {
			if <-results {
				return true
			}
		}
		return false
	}

	// Serialize cache refreshes so concurrent health requests share one probe cycle.
	ready := func() bool {
		mx.Lock()
		defer mx.Unlock()
		if !checkedAt.IsZero() && time.Since(checkedAt) < cacheTTL {
			return cached
		}
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		result := true
		for _, targets := range targetGroups {
			if !groupReady(ctx, targets) {
				result = false
				break
			}
		}
		cached = result
		checkedAt = time.Now()
		return result
	}

	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !ready() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "unavailable"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}
