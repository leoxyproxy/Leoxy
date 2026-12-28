// This file selects healthy upstreams and configures the load-balanced reverse proxy.
package proxy

import (
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"context"

	"github.com/elrefai99/Leoxy/app/internal/common"
	"github.com/elrefai99/Leoxy/app/internal/http_server/shared"
)

// targetCooldown temporarily excludes a failed upstream before it is retried.
const targetCooldown = 10 * time.Second

// targetID identifies an upstream by the URL components used for dialing.
type targetID struct {
	// scheme distinguishes secure and plain HTTP endpoints sharing a host name.
	scheme string
	// host includes the port, so each dial destination has its own health state.
	host   string
}

// targetHealth stores the expiry time for temporarily unavailable upstreams.
type targetHealth struct {
	// mutex protects the cooldown map from concurrent proxy requests.
	mutex     sync.Mutex
	// downUntil maps failed targets to the time their cooldown ends.
	downUntil map[targetID]time.Time
}

// newTargetHealth creates an empty cooldown registry for upstreams.
func newTargetHealth() *targetHealth {
	return &targetHealth{downUntil: make(map[targetID]time.Time)}
}

// targetKey creates a stable health key that ignores request paths and queries.
func targetKey(target *url.URL) targetID {
	return targetID{scheme: target.Scheme, host: target.Host}
}

// isDown reports whether a target is still inside its failure cooldown window.
func (h *targetHealth) isDown(key targetID) bool {
	if h == nil {
		return false
	}
	h.mutex.Lock()
	defer h.mutex.Unlock()
	until, ok := h.downUntil[key]
	if !ok {
		return false
	}
	// Expired entries are removed lazily when selection next checks this target.
	if time.Now().After(until) {
		delete(h.downUntil, key)
		return false
	}
	return true
}

// markDown starts a fresh cooldown after a target fails.
func (h *targetHealth) markDown(key targetID) {
	if h == nil {
		return
	}
	h.mutex.Lock()
	defer h.mutex.Unlock()
	h.downUntil[key] = time.Now().Add(targetCooldown)
}

// pickTarget round-robins over healthy targets, falling back to all targets if none are healthy.
func pickTarget(targets []*url.URL, counter *uint64, health *targetHealth) *url.URL {
	n := atomic.AddUint64(counter, 1) - 1
	healthy := uint64(0)
	for _, target := range targets {
		if !health.isDown(targetKey(target)) {
			healthy++
		}
	}
	// Keeping fallback selection active lets the proxy recover even while every target
	// is in cooldown; a successful request can then restore service naturally.
	if healthy == 0 {
		return targets[n%uint64(len(targets))]
	}
	skip := n % healthy
	for _, target := range targets {
		if health.isDown(targetKey(target)) {
			continue
		}
		if skip == 0 {
			return target
		}
		skip--
	}
	return targets[n%uint64(len(targets))]
}

// LoadBalancedProxyHandler adapts a configured load-balanced proxy to ServeMux routes.
func LoadBalancedProxyHandler(prefix string, targets []*url.URL, forwardIP bool, trustedProxyCIDRs ...[]*net.IPNet) http.HandlerFunc {
	return NewLoadBalancedProxy(targets, forwardIP, trustedProxyCIDRs...).ServeHTTP
}

// NewLoadBalancedProxy builds a reverse proxy with target selection and safe forwarding headers.
func NewLoadBalancedProxy(targets []*url.URL, forwardIP bool, trustedProxyCIDRs ...[]*net.IPNet) *httputil.ReverseProxy {
	var trusted []*net.IPNet
	if len(trustedProxyCIDRs) > 0 {
		trusted = trustedProxyCIDRs[0]
	}
	health := newTargetHealth()
	proxy := &httputil.ReverseProxy{
		Transport:  loadBalancedTransport{targets: targets, base: shared.ProxyTransport, health: health},
		BufferPool: sharedBufferPool,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// A canceled client request no longer has a response recipient to notify.
			if errors.Is(err, context.Canceled) {
				return
			}
			// Preserve the specific status for requests rejected by the body-size middleware.
			var maxBytesError *http.MaxBytesError
			if errors.As(err, &maxBytesError) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			log.Printf("upstream request failed: %v", err)
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
				return
			}
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}

	var next uint64
	proxy.Rewrite = func(pr *httputil.ProxyRequest) {
		r := pr.In
		target := pickTarget(targets, &next, health)
		// Forwarding headers supplied by clients are trusted only through configured proxy CIDRs.
		clientIP := r.RemoteAddr
		if len(trusted) > 0 {
			clientIP = common.GetClientIP(r, trusted)
		}
		if host, _, err := net.SplitHostPort(clientIP); err == nil {
			clientIP = host
		}
		proto := shared.RequestScheme(r)
		if len(trusted) > 0 && common.IsTrustedPeer(r, trusted) {
			if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded == "http" || forwarded == "https" {
				proto = forwarded
			}
		}
		// Remove identity headers before setting proxy-derived values to prevent spoofing.
		originalHost := r.Host
		pr.SetURL(target)
		pr.Out.Header.Del("Forwarded")
		pr.Out.Header.Del("CF-Connecting-IP")
		pr.Out.Header.Del("X-Real-IP")
		pr.Out.Header.Del("X-API-Key")
		pr.Out.Header.Set("X-Forwarded-For", clientIP)
		pr.Out.Header.Set("X-Forwarded-Proto", proto)
		pr.Out.Header.Set("X-Forwarded-Host", originalHost)
		if forwardIP {
			pr.Out.Header.Set("X-Real-IP", clientIP)
		}
	}
	return proxy
}

// loadBalancedTransport retries eligible failed requests against another healthy target.
type loadBalancedTransport struct {
	// targets are the configured alternatives eligible for failover.
	targets []*url.URL
	// base performs the actual network round trip.
	base    http.RoundTripper
	// health excludes targets that recently failed from retry selection.
	health  *targetHealth
}

// isDialError distinguishes connection setup failures from errors after a request is sent.
func isDialError(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

// RoundTrip makes the initial request and retries only when replaying it is safe.
func (t loadBalancedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err == nil {
		return resp, nil
	}
	if r.Context().Err() != nil {
		return nil, err
	}
	// Body-bearing requests are replayable only when net/http can recreate their body.
	replayable := r.Body == nil || r.Body == http.NoBody || r.GetBody != nil
	dial := isDialError(err)
	retry := replayable && (shared.RetryableMethod(r.Method) || dial)
	if dial || retry {
		t.health.markDown(targetKey(r.URL))
	}
	if !retry || len(t.targets) < 2 {
		return nil, err
	}

	// Try each alternative at most once; retain the last transport error if all fail.
	for _, target := range t.targets {
		if target.Host == r.URL.Host && target.Scheme == r.URL.Scheme {
			continue
		}
		if t.health.isDown(targetKey(target)) {
			continue
		}
		next := r.Clone(r.Context())
		next.URL.Scheme = target.Scheme
		next.URL.Host = target.Host
		next.Host = target.Host
		if r.GetBody != nil {
			body, bodyErr := r.GetBody()
			if bodyErr != nil {
				continue
			}
			next.Body = body
		}
		resp, err = t.base.RoundTrip(next)
		if err == nil {
			return resp, nil
		}
		if r.Context().Err() != nil {
			return nil, err
		}
		t.health.markDown(targetKey(target))
	}
	return nil, err
}
