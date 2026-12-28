// Package common provides shared request metrics, logging, and client IP helpers.
package common

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// maxLogBytes bounds the active error log before it is rotated to a single backup.
const maxLogBytes int64 = 50 << 20
// maxRequestIDLength rejects oversized client-supplied identifiers before logging.
const maxRequestIDLength = 64
// logQueueSize bounds asynchronous log buffering so request handlers never wait for disk I/O.
const logQueueSize = 4096
// logBufferSize batches writes to reduce filesystem calls from the logger goroutine.
const logBufferSize = 64 * 1024

// statusWriter records response status and supports Flush and Unwrap; ResponseController can unwrap it.
type statusWriter struct {
	http.ResponseWriter
	status int
}

// statusWriters reuses wrappers between requests to avoid one allocation per response.
var statusWriters = sync.Pool{New: func() any { return new(statusWriter) }}

// acquireStatusWriter resets a pooled wrapper around the current response writer.
func acquireStatusWriter(w http.ResponseWriter) *statusWriter {
	writer := statusWriters.Get().(*statusWriter)
	writer.ResponseWriter = w
	writer.status = 0
	return writer
}

// releaseStatusWriter clears references before returning a wrapper to the pool.
func releaseStatusWriter(writer *statusWriter) {
	writer.ResponseWriter = nil
	writer.status = 0
	statusWriters.Put(writer)
}

// Unwrap exposes the underlying writer to middleware that supports ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// WriteHeader records the last status passed through this wrapper.
func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Write records the implicit 200 status when the handler writes without WriteHeader.
func (w *statusWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

// Flush records an implicit success and forwards flushing when the underlying writer supports it.
func (w *statusWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// logFile owns a buffered append-only file and tracks its current size for rotation.
type logFile struct {
	path   string
	file   *os.File
	writer *bufio.Writer
	size   int64
}

// close flushes pending data, closes the file, and returns both failures if present.
func (l *logFile) close() error {
	if l.file == nil {
		return nil
	}
	flushErr := l.writer.Flush()
	closeErr := l.file.Close()
	l.file = nil
	l.writer = nil
	return errors.Join(flushErr, closeErr)
}

// flush sends buffered data to disk; a failed writer is closed so later writes can reopen it.
func (l *logFile) flush() {
	if l.writer == nil {
		return
	}
	if err := l.writer.Flush(); err != nil {
		_ = l.file.Close()
		l.file = nil
		l.writer = nil
		log.Printf("flush log file %s: %v", l.path, err)
	}
}

// open creates or appends to the log and initializes its size from existing contents.
func (l *logFile) open() bool {
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Printf("open log file %s: %v", l.path, err)
		return false
	}
	l.size = 0
	if info, err := file.Stat(); err == nil {
		l.size = info.Size()
	}
	l.file = file
	l.writer = bufio.NewWriterSize(file, logBufferSize)
	return true
}

// write appends a timestamped line and rotates the active file after it reaches its size cap.
func (l *logFile) write(message string) {
	if l.file == nil && !l.open() {
		return
	}
	if l.size >= maxLogBytes {
		_ = l.close()
		_ = os.Rename(l.path, l.path+".1")
		if !l.open() {
			return
		}
	}
	n, err := l.writer.WriteString(time.Now().Format("2006/01/02 15:04:05 ") + message + "\n")
	l.size += int64(n)
	if err != nil {
		_ = l.file.Close()
		l.file = nil
		l.writer = nil
		log.Printf("write log file %s: %v", l.path, err)
	}
}

// logEntryRecord contains only the request fields written to the error log.
type logEntryRecord struct {
	method    string
	path      string
	ip        string
	requestID string
	status    int
	duration  time.Duration
}

// requestLogger coordinates a bounded producer queue and its single file-writer goroutine.
type requestLogger struct {
	mutex    sync.RWMutex
	failed   logFile
	entries  chan logEntryRecord
	done     chan struct{}
	closeErr error
	closed   bool
}

// requestLoggerHandler adds request IDs and queues failed responses for logging.
type requestLoggerHandler struct {
	next    http.Handler
	logger  *requestLogger
	trusted []*net.IPNet
}

// ServeHTTP propagates a valid request ID, runs the handler, and queues only error responses.
func (h *requestLoggerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if !validRequestID(requestID) {
		requestID = newRequestID()
	}
	r.Header.Set("X-Request-ID", requestID)
	w.Header().Set("X-Request-ID", requestID)
	start := time.Now()
	writer := acquireStatusWriter(w)
	defer releaseStatusWriter(writer)

	h.next.ServeHTTP(writer, r)

	status := writer.status
	if status == 0 {
		status = http.StatusOK
	}
	if status < http.StatusBadRequest {
		return
	}
	h.logger.write(logEntryRecord{
		method:    r.Method,
		path:      r.URL.Path,
		ip:        GetClientIP(r, h.trusted),
		requestID: requestID,
		status:    status,
		duration:  time.Since(start),
	})
}

// Close stops accepting entries, drains the queue, and waits for the file to close.
func (h *requestLoggerHandler) Close() error {
	h.logger.mutex.Lock()
	if !h.logger.closed {
		h.logger.closed = true
		close(h.logger.entries)
	}
	h.logger.mutex.Unlock()
	<-h.logger.done
	return h.logger.closeErr
}

// CloseRequestLogger closes handlers that expose a Close method and ignores other handlers.
func CloseRequestLogger(handler http.Handler) error {
	if closer, ok := handler.(interface{ Close() error }); ok {
		return closer.Close()
	}
	return nil
}

// requestSequence supplies process-local fallback request IDs.
var requestSequence uint64

// RequestLogger creates an error logger that uses direct peer addresses.
func RequestLogger(next http.Handler) http.Handler {
	return RequestLoggerWithSkip(next, nil, nil)
}

// RequestLoggerTrusted creates an error logger that resolves client IPs through trusted proxies.
func RequestLoggerTrusted(next http.Handler, trusted []*net.IPNet) http.Handler {
	return RequestLoggerWithSkip(next, trusted, nil)
}

// RequestLoggerWithSkip starts the asynchronous error logger. The skip argument
// remains for compatibility; responses at 400 or above are eligible for logging,
// though a full queue can drop records.
func RequestLoggerWithSkip(next http.Handler, trusted []*net.IPNet, _ []string) http.Handler {
	dir := "leoxy/log"
	if err := os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	logger := &requestLogger{
		failed:  logFile{path: filepath.Join(dir, "error.log")},
		entries: make(chan logEntryRecord, logQueueSize),
		done:    make(chan struct{}),
	}
	go logger.writeLoop()

	return &requestLoggerHandler{next: next, logger: logger, trusted: trusted}
}

// formatEntry serializes safe request metadata as JSON, falling back to a short
// method/path message if encoding unexpectedly fails.
func formatEntry(record logEntryRecord) string {
	entry := map[string]interface{}{
		"method":      record.method,
		"path":        record.path,
		"remote_ip":   record.ip,
		"status":      record.status,
		"status_text": http.StatusText(record.status),
		"duration_ms": record.duration.Milliseconds(),
		"request_id":  record.requestID,
		"error":       record.status >= http.StatusBadRequest,
		"message":     record.method + " " + record.path,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return record.method + " " + record.path
	}
	return string(data)
}

// write queues a record without blocking the request path and drops it if the bounded queue is full.
func (logger *requestLogger) write(record logEntryRecord) {
	logger.mutex.RLock()
	defer logger.mutex.RUnlock()
	if logger.closed {
		return
	}
	select {
	case logger.entries <- record:
	default:
	}
}

// writeLoop drains queued records, flushes when caught up, and closes the file on shutdown.
func (logger *requestLogger) writeLoop() {
	for record := range logger.entries {
		logger.failed.write(formatEntry(record))
		if len(logger.entries) == 0 {
			logger.failed.flush()
		}
	}
	logger.closeErr = logger.failed.close()
	close(logger.done)
}

// validRequestID allows bounded ASCII identifiers that are safe to echo and log.
func validRequestID(value string) bool {
	if value == "" || len(value) > maxRequestIDLength {
		return false
	}
	for _, c := range value {
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		digit := c >= '0' && c <= '9'
		if !letter && !digit && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

// newRequestID returns a compact base-36 identifier from an atomic process counter.
func newRequestID() string {
	return strconv.FormatUint(atomic.AddUint64(&requestSequence, 1), 36)
}
