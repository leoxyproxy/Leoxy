// This file defines benchmark request options and accepted status handling.
package benchmark

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// headerFlags accepts repeatable request header command-line arguments.
type headerFlags []string

// String joins headers for flag package display and diagnostics.
func (h *headerFlags) String() string {
	return strings.Join(*h, ", ")
}

// Set validates and appends one repeatable Key: Value header argument.
func (h *headerFlags) Set(value string) error {
	if !strings.Contains(value, ":") {
		return fmt.Errorf("header %q must be in Key: Value form", value)
	}
	*h = append(*h, value)
	return nil
}

// config stores the request options shared by benchmark workers.
type config struct {
	// target and method identify the destination and verb used by each worker.
	target  string
	method  string
	// headers and payload are copied into each request; chunked controls body framing.
	headers []string
	payload []byte
	chunked bool
	// A non-positive limit leaves the run bounded by duration alone.
	limit   int64
}

// result collects one worker's status counts, latencies, and response bytes.
type result struct {
	// Each worker owns one result and mutates these fields without synchronization until it exits.
	latencies []time.Duration
	statuses  map[int]uint64
	bytes     uint64
}

// parseExpect converts a comma-separated list of accepted HTTP statuses.
func parseExpect(value string) (map[int]bool, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	expected := map[int]bool{}
	for _, part := range strings.Split(value, ",") {
		code, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("invalid status %q", part)
		}
		// A map makes status acceptance constant-time during result aggregation.
		expected[code] = true
	}
	return expected, nil
}

// accepted applies explicit expected codes or defaults to 2xx and 3xx.
func accepted(status int, expected map[int]bool) bool {
	if expected != nil {
		return expected[status]
	}
	return status >= 200 && status < 400
}
