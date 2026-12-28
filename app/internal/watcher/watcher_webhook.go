// This file sends watcher reports to configured webhooks and validates destinations.
package watcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"
)

// Notify posts report as JSON and returns request, HTTP status, or body-close errors.
// Redirects are treated as responses so the request cannot be forwarded elsewhere.
func Notify(client *http.Client, target string, report Report) error {
	client = noWebhookRedirects(client)
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	var notifyErr error
	if response.StatusCode >= http.StatusMultipleChoices {
		notifyErr = fmt.Errorf("webhook returned http %d", response.StatusCode)
	}
	return errors.Join(notifyErr, response.Body.Close())
}

// noWebhookRedirects copies the client settings and prevents following redirects.
func noWebhookRedirects(client *http.Client) *http.Client {
	copy := *client
	copy.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &copy
}

// webhookClient builds a direct client that accepts only addresses passing publicWebhookIP's explicit checks.
// It dials the checked IP itself to avoid resolving the hostname again after validation.
func webhookClient(client *http.Client) *http.Client {
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		transport, _ = http.DefaultTransport.(*http.Transport)
	}
	transport = transport.Clone()
	// Bypass proxy configuration so the address checked below is the actual dial target.
	transport.Proxy = nil
	transport.DialTLSContext = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		// Reject the full answer set if any result fails publicWebhookIP's validity and address-class checks.
		for _, ip := range ips {
			if !publicWebhookIP(ip) {
				return nil, fmt.Errorf("webhook destination resolves to a non-public address")
			}
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("webhook destination did not resolve")
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
	copy := *client
	copy.Transport = transport
	return noWebhookRedirects(&copy)
}

// publicWebhookIP accepts valid global-unicast addresses excluding private, loopback, link-local, multicast, and unspecified addresses.
func publicWebhookIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
}
