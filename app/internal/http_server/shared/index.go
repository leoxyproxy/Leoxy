// This file provides shared HTTP transport, request scheme, and retry helpers.
package shared

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"
)

// IsClosedError identifies the expected error returned after closing a network socket.
func IsClosedError(err error) bool {
	return errors.Is(err, net.ErrClosed)
}

// ProxyTransport is the shared upstream transport used by HTTP reverse proxies.
var ProxyTransport = NewProxyTransport(10*time.Second, 60*time.Second)

// NewProxyTransport builds a reusable transport with bounded connection and response waits.
func NewProxyTransport(connectTimeout, responseHeaderTimeout time.Duration) *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   connectTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		DisableCompression:    true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// RequestScheme reports the scheme of the connection received by the proxy.
func RequestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// RetryableMethod reports methods that can be repeated without replaying a body.
func RetryableMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}
