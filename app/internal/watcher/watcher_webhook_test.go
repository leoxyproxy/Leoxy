// This file tests webhook payloads, delivery, redirects, and destination validation.
package watcher

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// TestNotifyPostsReport verifies webhook delivery uses POST and sends the report JSON.
func TestNotifyPostsReport(t *testing.T) {
	// Verify the method and JSON payload observed by a local HTTP server.
	var received Report
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	if err := Notify(server.Client(), server.URL, Report{Project: "demo", MemoryBytes: 42}); err != nil {
		t.Fatal(err)
	}
	if received.Project != "demo" || received.MemoryBytes != 42 {
		t.Fatalf("unexpected payload: %+v", received)
	}
}

// TestNotifyReportsServerError checks non-success responses become delivery errors.
func TestNotifyReportsServerError(t *testing.T) {
	// Non-success webhook responses must be surfaced as delivery errors.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	if err := Notify(server.Client(), server.URL, Report{}); err == nil {
		t.Fatal("expected error for http 500")
	}
}

// TestNotifyDoesNotFollowRedirects ensures a webhook redirect cannot trigger a second request.
func TestNotifyDoesNotFollowRedirects(t *testing.T) {
	// A redirect must not cause a second request to its destination.
	privateRequests := 0
	private := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		privateRequests++
	}))
	defer private.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, private.URL, http.StatusFound)
	}))
	defer redirect.Close()

	if err := Notify(redirect.Client(), redirect.URL, Report{}); err == nil {
		t.Fatal("expected error for redirect response")
	}
	if privateRequests != 0 {
		t.Fatal("redirect destination received a request")
	}
}

// TestWebhookClientRejectsPrivateDestination blocks requests to loopback destinations.
func TestWebhookClientRejectsPrivateDestination(t *testing.T) {
	// Even a reachable loopback server must be blocked by the hardened client.
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	defer server.Close()

	if err := Notify(webhookClient(server.Client()), server.URL, Report{}); err == nil {
		t.Fatal("expected private destination to be rejected")
	}
	if requests != 0 {
		t.Fatal("private destination received a request")
	}
}

// TestPublicWebhookIP checks private and special-use addresses are rejected while public addresses pass.
func TestPublicWebhookIP(t *testing.T) {
	// Cover representative private/special-use ranges and a public IPv4 address.
	for _, address := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fc00::1"} {
		if publicWebhookIP(netip.MustParseAddr(address)) {
			t.Errorf("publicWebhookIP(%s) = true", address)
		}
	}
	if !publicWebhookIP(netip.MustParseAddr("8.8.8.8")) {
		t.Error("publicWebhookIP(8.8.8.8) = false")
	}
}
