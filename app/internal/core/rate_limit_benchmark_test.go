// This file benchmarks request handling with isolated rate limit policies.
package core

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/elrefai99/Leoxy/app/internal/file"
	securitymiddleware "github.com/elrefai99/Leoxy/app/internal/security"
)

// benchmarkResponseWriter discards response output while satisfying http.ResponseWriter.
type benchmarkResponseWriter struct {
	header http.Header
}

// Header returns a lazily allocated header map for the benchmark response.
func (w *benchmarkResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

// Write discards the body because this benchmark measures middleware overhead only.
func (*benchmarkResponseWriter) Write([]byte) (int, error) { return 0, nil }

// WriteHeader discards the status code for the same middleware-only benchmark.
func (*benchmarkResponseWriter) WriteHeader(int) {}

// BenchmarkRateLimitIsolation compares shared global limiting with route and global middleware layers.
func BenchmarkRateLimitIsolation(b *testing.B) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.0.2.1:1000"
	response := &benchmarkResponseWriter{}
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	const rate = 1_000_000_000

	b.Run("before-shared-server-ip-and-global", func(b *testing.B) {
		handler := securitymiddleware.RateLimit(rate, rate, 0, 0, rate, rate, "global", next)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			handler.ServeHTTP(response, request)
		}
	})

	b.Run("after-global-and-route-ip", func(b *testing.B) {
		route := securitymiddleware.RateLimit(rate, rate, 0, 0, 0, 0, "/", next)
		handler := newHTTPRoot(route, route, securityForBenchmark(rate))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			handler.ServeHTTP(response, request)
		}
	})
}

// securityForBenchmark builds a global policy with enough capacity to avoid throttling benchmark traffic.
func securityForBenchmark(rate int) file.Security {
	return file.Security{GlobalRateLimit: rate, GlobalRateBurst: rate}
}
