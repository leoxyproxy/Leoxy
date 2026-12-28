// This file builds benchmark HTTP requests and runs them concurrently.
package benchmark

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// newRequest builds one request, including optional chunking and custom headers.
func newRequest(ctx context.Context, cfg config) (*http.Request, error) {
	var body io.Reader
	if len(cfg.payload) > 0 {
		body = bytes.NewReader(cfg.payload)
	}
	req, err := http.NewRequestWithContext(ctx, cfg.method, cfg.target, body)
	if err != nil {
		return nil, err
	}
	if cfg.chunked && len(cfg.payload) > 0 {
		// A negative content length tells net/http to stream the body with chunked encoding.
		req.Body = io.NopCloser(bytes.NewReader(cfg.payload))
		req.ContentLength = -1
		req.GetBody = nil
	}
	for _, header := range cfg.headers {
		key, value, _ := strings.Cut(header, ":")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if strings.EqualFold(key, "Host") {
			// Host is a request field in net/http, not a normal entry in Header.
			req.Host = value
			continue
		}
		req.Header.Add(key, value)
	}
	return req, nil
}

// worker sends requests until the shared context expires or the request limit is reached.
func worker(ctx context.Context, client *http.Client, cfg config, attempts *atomic.Int64, out *result) {
	for ctx.Err() == nil {
		// The atomic reservation keeps concurrent workers from exceeding the shared request cap.
		if cfg.limit > 0 && attempts.Add(1) > cfg.limit {
			return
		}
		req, err := newRequest(ctx, cfg)
		if err != nil {
			out.statuses[0]++
			return
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			out.statuses[0]++
			out.latencies = append(out.latencies, time.Since(start))
			continue
		}
		// Drain responses so connections can be reused and count transferred body bytes.
		n, readErr := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		out.latencies = append(out.latencies, time.Since(start))
		if readErr != nil {
			out.statuses[0]++
			continue
		}
		out.statuses[resp.StatusCode]++
		out.bytes += uint64(n)
	}
}
