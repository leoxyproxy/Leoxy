package benchmark

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// headerFlags accepts repeatable request header command-line arguments.
type headerFlags []string

func (h *headerFlags) String() string {
	return strings.Join(*h, ", ")
}

func (h *headerFlags) Set(value string) error {
	if !strings.Contains(value, ":") {
		return fmt.Errorf("header %q must be in Key: Value form", value)
	}
	*h = append(*h, value)
	return nil
}

// config stores the request options shared by benchmark workers.
type config struct {
	target  string
	method  string
	headers []string
	payload []byte
	chunked bool
	limit   int64
}

// result collects one worker's status counts, latencies, and response bytes.
type result struct {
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
