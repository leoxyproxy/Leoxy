// Package security tests request body size and trailer handling.
package security

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
)

// TestBodyRejectsOversizedRequest ensures a declared body over the limit never reaches the handler.
func TestBodyRejectsOversizedRequest(t *testing.T) {
	handler := Body(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("next handler should not be called")
	}))

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("body"))
	req.ContentLength = 2 * 1024 * 1024
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)

	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
}

// TestBodyAllowsRequestWithinLimit verifies ordinary request bodies continue to the next handler.
func TestBodyAllowsRequestWithinLimit(t *testing.T) {
	called := false
	handler := Body(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("body"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)

	if !called {
		t.Fatal("next handler was not called")
	}
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
}

// TestBodyRejectsOversizedUnknownLengthBeforeCallingNext checks streamed input
// is fully size-checked before downstream code is invoked.
func TestBodyRejectsOversizedUnknownLengthBeforeCallingNext(t *testing.T) {
	called := false
	handler := Body(1, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", 1024*1024+1)))
	req.ContentLength = -1
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusRequestEntityTooLarge)
	}
	if called {
		t.Fatal("next handler should not be called")
	}
}

// TestBodyRejectsUnreadableUnknownLengthBeforeCallingNext distinguishes body read
// failures from size-limit failures and prevents dispatch after either failure.
func TestBodyRejectsUnreadableUnknownLengthBeforeCallingNext(t *testing.T) {
	called := false
	handler := Body(1, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	req := httptest.NewRequest(http.MethodPost, "/", iotest.ErrReader(errors.New("read failed")))
	req.ContentLength = -1
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if called {
		t.Fatal("next handler should not be called")
	}
}

// TestBodyPreservesUnknownLengthWhenTrailersPresent verifies buffering does not
// change unknown ContentLength when request trailers must remain available.
func TestBodyPreservesUnknownLengthWhenTrailersPresent(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{"nonempty", "hello"},
		{"empty", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var gotLength int64
			var gotBody string
			handler := Body(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotLength = r.ContentLength
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatal(err)
				}
				gotBody = string(data)
				w.WriteHeader(http.StatusOK)
			}))
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(test.body))
			req.ContentLength = -1
			req.Trailer = http.Header{"X-Checksum": nil}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			if gotLength != -1 {
				t.Fatalf("ContentLength = %d, want -1", gotLength)
			}
			if gotBody != test.body {
				t.Fatalf("body = %q, want %q", gotBody, test.body)
			}
		})
	}
}
