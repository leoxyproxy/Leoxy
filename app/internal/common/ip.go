// Package common provides shared request metrics, logging, and client IP helpers.
package common

import (
	"net"
	"net/http"
	"strings"
)

// GetIpAddress returns the direct remote address because no proxy networks are trusted.
func GetIpAddress(r *http.Request) string {
	return GetClientIP(r, nil)
}

// IsTrustedPeer reports whether the socket peer belongs to a configured CIDR.
func IsTrustedPeer(r *http.Request, trusted []*net.IPNet) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && contains(trusted, ip)
}

// GetClientIP reads forwarding headers only when the direct peer is trusted,
// walking X-Forwarded-For from the nearest proxy hop outward.
func GetClientIP(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remoteIP := net.ParseIP(host)
	if remoteIP == nil || !contains(trusted, remoteIP) {
		return host
	}

	// The nearest proxy is at the right edge; skip trusted hops until the first
	// untrusted address identifies the client.
	addresses := forwardedFor(r.Header.Get("X-Forwarded-For"))
	for i := len(addresses) - 1; i >= 0; i-- {
		candidate := net.ParseIP(addresses[i])
		if candidate == nil {
			return host
		}
		if !contains(trusted, candidate) {
			return candidate.String()
		}
	}
	if len(addresses) == 0 {
		for _, name := range []string{"X-Real-IP", "CF-Connecting-IP"} {
			if candidate := net.ParseIP(strings.TrimSpace(r.Header.Get(name))); candidate != nil {
				return candidate.String()
			}
		}
	}
	return host
}

// ParseCIDRs trims and parses each network string, returning no partial result on error.
func ParseCIDRs(values []string) ([]*net.IPNet, error) {
	result := make([]*net.IPNet, 0, len(values))
	for _, value := range values {
		_, network, err := net.ParseCIDR(strings.TrimSpace(value))
		if err != nil {
			return nil, err
		}
		result = append(result, network)
	}
	return result, nil
}

// forwardedFor splits a comma-separated proxy chain and removes empty entries.
func forwardedFor(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			result = append(result, strings.TrimSpace(part))
		}
	}
	return result
}

// contains reports whether any network contains the supplied IP address.
func contains(networks []*net.IPNet, ip net.IP) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
