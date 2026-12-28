// This file builds stream access policies and tracks active connections by client.
package shared

import (
	"net"
	"sync"

	"github.com/elrefai99/Leoxy/app/internal/common"
)

// StreamPolicy applies IP allow/deny rules and tracks concurrent stream counts.
type StreamPolicy struct {
	// allow is empty for unrestricted access; otherwise one CIDR must match.
	allow    []*net.IPNet
	// deny always takes precedence over allow.
	deny     []*net.IPNet
	// maxPerIP limits simultaneous TCP connections or UDP sessions per address.
	maxPerIP int
	// mutex makes the active count check and reservation atomic.
	mutex    sync.Mutex
	// active records reserved slots by normalized client IP.
	active   map[string]int
}

// NewStreamPolicy parses CIDR rules once and initializes per-client counters.
func NewStreamPolicy(allow, deny []string, maxPerIP int) (*StreamPolicy, error) {
	allowed, err := common.ParseCIDRs(allow)
	if err != nil {
		return nil, err
	}
	denied, err := common.ParseCIDRs(deny)
	if err != nil {
		return nil, err
	}
	return &StreamPolicy{allow: allowed, deny: denied, maxPerIP: maxPerIP, active: make(map[string]int)}, nil
}

// Acquire checks an address and reserves a slot; callers must Release successful keys.
func (p *StreamPolicy) Acquire(addr net.Addr) (string, bool) {
	host := addrHost(addr)
	// A nil policy is the explicit no-restrictions configuration used by callers.
	if p == nil {
		return host, true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", false
	}
	// Deny rules take precedence even when the same address matches an allow rule.
	for _, network := range p.deny {
		if network.Contains(ip) {
			return "", false
		}
	}
	if len(p.allow) > 0 && !within(p.allow, ip) {
		return "", false
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if p.maxPerIP > 0 && p.active[host] >= p.maxPerIP {
		return "", false
	}
	p.active[host]++
	return host, true
}

// Release decrements the active connection count for a host after a stream closes.
func (p *StreamPolicy) Release(host string) {
	if p == nil {
		return
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if p.active[host] <= 1 {
		delete(p.active, host)
		return
	}
	p.active[host]--
}

// addrHost extracts the IP component used to group connection counts by client.
func addrHost(addr net.Addr) string {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}

// within reports whether any configured CIDR contains ip.
func within(networks []*net.IPNet, ip net.IP) bool {
	for _, network := range networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
