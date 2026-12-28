// Package security tests rejection of invalid or missing authentication settings.
package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// okHandler provides a minimal successful next handler for access-control tests.
func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
}

// TestAccessControlRejectsEmptyAPIKey catches unusable credentials at setup time.
func TestAccessControlRejectsEmptyAPIKey(t *testing.T) {
	if _, err := AccessControl(nil, nil, nil, nil, []string{""}, "", false, okHandler()); err == nil {
		t.Fatal("expected error for empty api key")
	}
}

// TestAccessControlRejectsShortJWTSecret enforces the minimum signing-key length.
func TestAccessControlRejectsShortJWTSecret(t *testing.T) {
	if _, err := AccessControl(nil, nil, nil, nil, nil, "short", false, okHandler()); err == nil {
		t.Fatal("expected error for short jwt secret")
	}
}

// TestAccessControlMissingKeyIsUnauthorized checks that configured auth cannot be omitted.
func TestAccessControlMissingKeyIsUnauthorized(t *testing.T) {
	handler, err := AccessControl(nil, nil, nil, nil, []string{"secret"}, "", false, okHandler())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

// TestAccessControlRejectsTrace confirms the TRACE method is always blocked.
func TestAccessControlRejectsTrace(t *testing.T) {
	handler, err := AccessControl(nil, nil, nil, nil, nil, "", false, okHandler())
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodTrace, "/", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}
