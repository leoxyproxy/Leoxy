// Package common tests request logging, buffering, and log file handling.
package common

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// statusHandler returns a handler that writes a chosen status without extra behavior.
func statusHandler(status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	})
}

// TestRequestLoggerLogsOnlyClientAndServerErrors verifies successful responses do not create
// a log while 4xx and 5xx responses are written to the error log.
func TestRequestLoggerLogsOnlyClientAndServerErrors(t *testing.T) {
	for _, test := range []struct {
		status int
		logged bool
	}{
		{http.StatusOK, false},
		{http.StatusFound, false},
		{http.StatusBadRequest, true},
		{http.StatusNotFound, true},
		{http.StatusInternalServerError, true},
		{http.StatusBadGateway, true},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Chdir(t.TempDir())
			handler := RequestLogger(statusHandler(test.status))

			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
			closeRequestLoggerForTest(t, handler)

			if _, err := os.Stat("leoxy/log/request.log"); !os.IsNotExist(err) {
				t.Fatal("request.log must not be created")
			}
			data, err := os.ReadFile("leoxy/log/error.log")
			if test.logged {
				if err != nil || !strings.Contains(string(data), "GET /x") {
					t.Fatalf("error log missing entry: %v %s", err, data)
				}
				return
			}
			if !os.IsNotExist(err) {
				t.Fatalf("error.log should not exist for status %d", test.status)
			}
		})
	}
}

// TestRequestLoggerImplicitOKIsNotLogged checks a body write without WriteHeader counts as 200.
func TestRequestLoggerImplicitOKIsNotLogged(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	closeRequestLoggerForTest(t, handler)

	if _, err := os.Stat("leoxy/log/error.log"); !os.IsNotExist(err) {
		t.Fatal("error.log should not exist for an implicit 200")
	}
}

// TestRequestLoggerAddsRequestIDAndJSONFields checks response IDs and safe structured log fields.
func TestRequestLoggerAddsRequestIDAndJSONFields(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusBadRequest))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/items?id=secret", nil))
	closeRequestLoggerForTest(t, handler)

	requestID := response.Header().Get("X-Request-ID")
	if requestID == "" {
		t.Fatal("request ID was not returned")
	}
	data, err := os.ReadFile("leoxy/log/error.log")
	if err != nil {
		t.Fatalf("read error log: %v", err)
	}
	if strings.Contains(string(data), "secret") {
		t.Fatalf("query string leaked into log: %s", data)
	}
	var entry map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))[20:]), &entry); err != nil {
		t.Fatalf("parse error log: %v", err)
	}
	if entry["path"] != "/items" || entry["status"] != float64(http.StatusBadRequest) {
		t.Fatalf("unexpected log entry: %v", entry)
	}
	if entry["request_id"] != requestID {
		t.Fatalf("request ID = %v, want %s", entry["request_id"], requestID)
	}
}

// TestRequestLoggerReturnsRequestIDOnSuccess ensures successful responses receive an ID too.
func TestRequestLoggerReturnsRequestIDOnSuccess(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusOK))
	t.Cleanup(func() { _ = CloseRequestLogger(handler) })

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if response.Header().Get("X-Request-ID") == "" {
		t.Fatal("request ID missing on successful request")
	}
}

// TestRequestLoggerDoesNotBlockWhenQueueIsFull verifies a saturated log queue drops records
// instead of delaying request handlers.
func TestRequestLoggerDoesNotBlockWhenQueueIsFull(t *testing.T) {
	logger := &requestLogger{
		entries: make(chan logEntryRecord, 2),
		done:    make(chan struct{}),
	}
	handler := &requestLoggerHandler{next: statusHandler(http.StatusInternalServerError), logger: logger}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
		}
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("request path blocked on a full log queue")
	}
	if got := len(logger.entries); got != 2 {
		t.Fatalf("queued entries = %d, want 2", got)
	}
}

// TestRequestLoggerFlushesBufferedEntriesOnClose checks shutdown drains queued records to disk.
func TestRequestLoggerFlushesBufferedEntriesOnClose(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusInternalServerError))

	const total = 50
	for i := 0; i < total; i++ {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/flush", nil))
	}
	closeRequestLoggerForTest(t, handler)

	data, err := os.ReadFile("leoxy/log/error.log")
	if err != nil {
		t.Fatalf("read error log: %v", err)
	}
	if got := strings.Count(string(data), "GET /flush"); got != total {
		t.Fatalf("logged %d entries, want %d", got, total)
	}
}

// TestRequestLoggerConcurrentRequests verifies concurrent handlers can enqueue all records safely.
func TestRequestLoggerConcurrentRequests(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusInternalServerError))

	var wait sync.WaitGroup
	for i := 0; i < 20; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for j := 0; j < 50; j++ {
				handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/c", nil))
			}
		}()
	}
	wait.Wait()
	closeRequestLoggerForTest(t, handler)

	data, err := os.ReadFile("leoxy/log/error.log")
	if err != nil {
		t.Fatalf("read error log: %v", err)
	}
	if got := strings.Count(string(data), "GET /c"); got != 1000 {
		t.Fatalf("logged %d entries, want 1000", got)
	}
}

// TestRequestLoggerIgnoresRequestsAfterClose ensures a closed logger does not enqueue new work.
func TestRequestLoggerIgnoresRequestsAfterClose(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusInternalServerError))
	closeRequestLoggerForTest(t, handler)

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/late", nil))
}

// TestRequestLoggerCloseIsIdempotent checks repeated shutdown calls are safe.
func TestRequestLoggerCloseIsIdempotent(t *testing.T) {
	t.Chdir(t.TempDir())

	handler := RequestLogger(statusHandler(http.StatusInternalServerError))
	closeRequestLoggerForTest(t, handler)
	closeRequestLoggerForTest(t, handler)
}

// TestFormatEntryMarksErrors checks status, error flag, and duration are encoded consistently.
func TestFormatEntryMarksErrors(t *testing.T) {
	data := formatEntry(logEntryRecord{
		method:    http.MethodGet,
		path:      "/bad",
		requestID: "id1",
		status:    http.StatusBadGateway,
		duration:  1500 * time.Millisecond,
	})

	var entry map[string]interface{}
	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["error"] != true || entry["status"] != float64(http.StatusBadGateway) || entry["duration_ms"] != float64(1500) {
		t.Fatalf("unexpected entry: %v", entry)
	}
}

// BenchmarkLogFileWrite compares buffered persistent writes with opening and closing per record.
func BenchmarkLogFileWrite(b *testing.B) {
	for _, test := range []struct {
		name  string
		close bool
	}{
		{name: "persistent"},
		{name: "open_close_per_write", close: true},
	} {
		b.Run(test.name, func(b *testing.B) {
			file := logFile{path: filepath.Join(b.TempDir(), "error.log")}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				file.write(`{"method":"GET","path":"/app.css","status":500}`)
				if test.close {
					_ = file.close()
				}
			}
			b.StopTimer()
			_ = file.close()
		})
	}
}

// closeRequestLoggerForTest closes a handler's logger and fails the test on shutdown errors.
func closeRequestLoggerForTest(t *testing.T, handler http.Handler) {
	t.Helper()
	if err := CloseRequestLogger(handler); err != nil {
		t.Fatalf("close request logger: %v", err)
	}
}
