// This file configures and starts the HTTP, TCP, and UDP proxy servers.
package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/elrefai99/Leoxy/app/internal/common"
	"github.com/elrefai99/Leoxy/app/internal/file"
	health "github.com/elrefai99/Leoxy/app/internal/http_server/Health"
	tcp "github.com/elrefai99/Leoxy/app/internal/http_server/TCP"
	udp "github.com/elrefai99/Leoxy/app/internal/http_server/UDP"
	"github.com/elrefai99/Leoxy/app/internal/http_server/proxy"
	"github.com/elrefai99/Leoxy/app/internal/http_server/shared"
	securitymiddleware "github.com/elrefai99/Leoxy/app/internal/security"
	"github.com/elrefai99/Leoxy/app/internal/watcher"
)

// once prevents repeated Run calls from recreating the default configuration.
var once sync.Once

// Run loads and validates configuration, registers proxy routes, and serves requests.
// It also coordinates stream listeners and shuts them down when the HTTP server exits.
func Run() {
	once.Do(func() {
		// Create the default file at most once even if Run is invoked repeatedly in-process.
		if err := file.CreateConfig(); err != nil {
			log.Fatal(err)
		}
	})

	cfg, err := file.Load()
	if err != nil {
		log.Fatal(err)
	}
	if err := file.Validate(cfg); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}
	if err := configureRuntimeProfiling(); err != nil {
		log.Fatalf("invalid profiling configuration: %v", err)
	}
	shared.ProxyTransport = shared.NewProxyTransport(
		time.Duration(cfg.Server.Timeout.Connect)*time.Second,
		time.Duration(cfg.Server.Timeout.Request)*time.Second,
	)
	sec := cfg.Server.Security

	trustedProxyCIDRs, err := common.ParseCIDRs(sec.TrustedProxyCIDRs)
	if err != nil {
		log.Fatalf("invalid trusted proxy CIDR: %v", err)
	}
	internalCIDRs, err := common.ParseCIDRs(sec.InternalCIDRs)
	if err != nil {
		log.Fatalf("invalid internal CIDR: %v", err)
	}

	metrics := common.NewMetrics()
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", health.Ping)
	mux.HandleFunc("/health/live", health.HealthProxy)
	mux.Handle("/metrics", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(metrics.Handler)))

	if os.Getenv("LEOXY_PPROF") == "true" {
		// Profiling endpoints are registered only when explicitly enabled and remain internal-only.
		registerPprof(mux, internalCIDRs)
	}

	mux.Handle("/leoxy", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "docs/html/index.html")
	})))

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, ShutdownSignals()...)
	defer signal.Stop(shutdown)

	done := make(chan struct{})
	if cfg.Watcher.Status == "on" {
		// Feed watcher memory samples into the same metrics endpoint used by HTTP handlers.
		watcher.Start(watcher.Options{
			Project:     cfg.Watcher.ProjectName,
			LimitMB:     cfg.Watcher.MemoryLimitMB,
			Interval:    time.Duration(cfg.Watcher.IntervalSeconds) * time.Second,
			Cooldown:    time.Duration(cfg.Watcher.CooldownSeconds) * time.Second,
			HeapProfile: cfg.Watcher.HeapProfile,
			WebhookURL:  cfg.Watcher.WebhookURL,
		}, func(sample watcher.Sample) {
			metrics.SetMemory(sample.MemoryBytes)
		}, done)
	}

	var closeOnce sync.Once
	stop := func() { closeOnce.Do(func() { close(done) }) }
	defer stop()

	var streams sync.WaitGroup
	var healthTargets [][]*url.URL

	for _, resource := range cfg.Upstream {
		protocol := strings.ToLower(strings.TrimSpace(resource.Protocol))
		if protocol == "tcp" || protocol == "udp" {
			// Stream routes use their own listener and policy; they do not enter the HTTP mux.
			policy, err := shared.NewStreamPolicy(resource.Security.AllowCIDRs, resource.Security.DenyCIDRs, resource.Security.MaxConnsPerIP)
			if err != nil {
				log.Fatalf("invalid stream policy for %q: %v", resource.Name, err)
			}
			if protocol == "tcp" {
				if err := startTCP(&streams, resource, policy, done); err != nil {
					log.Fatalf("start TCP listener for %q: %v", resource.Name, err)
				}
			} else {
				if err := startUDP(&streams, resource, policy, done); err != nil {
					log.Fatalf("start UDP listener for %q: %v", resource.Name, err)
				}
			}
			continue
		}
		// HTTP target groups are retained for readiness checks after their routes are registered.
		healthTargets = append(healthTargets, registerHTTP(mux, sec, resource, trustedProxyCIDRs))
	}
	mux.Handle("/health/ready", securitymiddleware.InternalOnly(internalCIDRs, health.Readiness(healthTargets)))

	// Apply global access control around the mux after endpoint-specific middleware is registered.
	protected, err := securitymiddleware.AccessControlWithJWT(
		sec.AllowCIDRs,
		sec.DenyCIDRs,
		sec.AllowedMethods,
		sec.AllowedPaths,
		sec.APIKeys,
		sec.JWTSecret,
		sec.JWTIssuer,
		sec.JWTAudience,
		sec.RequireMTLS,
		mux,
		sec.TrustedProxyCIDRs...,
	)
	if err != nil {
		log.Fatal(err)
	}
	root := newHTTPRoot(mux, protected, sec)

	tlsConfig, err := buildTLS(sec)
	if err != nil {
		log.Fatal(err)
	}

	requestLogger := common.RequestLoggerWithSkip(metrics.MiddlewareWithRoute(root, func(r *http.Request) string {
		_, pattern := mux.Handler(r)
		return pattern
	}), trustedProxyCIDRs, cfg.Server.Logging.SkipPaths)
	// The deferred close runs when Run returns and lets the logger drain queued records.
	defer func() {
		if err := common.CloseRequestLogger(requestLogger); err != nil {
			log.Printf("close request logger: %v", err)
		}
	}()

	httpServer := &http.Server{
		Addr:              listenAddress(cfg.Server.Host, cfg.Server.Port),
		Handler:           requestLogger,
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Duration(cfg.Server.Timeout.Read) * time.Second,
		WriteTimeout:      time.Duration(cfg.Server.Timeout.Write) * time.Second,
		IdleTimeout:       time.Duration(cfg.Server.Timeout.Idle) * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("Leoxy listening on %s (tls=%t)", httpServer.Addr, tlsConfig != nil)
		if tlsConfig != nil {
			serverErrors <- httpServer.ListenAndServeTLS(sec.TLSCert, sec.TLSKey)
			return
		}
		serverErrors <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		// Stop background stream listeners when the HTTP server exits.
		stop()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server stopped: %v", err)
		}
	case <-shutdown:
		stop()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
		}
	}
	streams.Wait()
}

// registerPprof mounts the standard runtime profiling handlers behind the internal CIDR check.
func registerPprof(mux *http.ServeMux, internalCIDRs []*net.IPNet) {
	mux.Handle("/debug/pprof/", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(pprof.Index)))
	mux.Handle("/debug/pprof/profile", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(pprof.Profile)))
	mux.Handle("/debug/pprof/symbol", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(pprof.Symbol)))
	mux.Handle("/debug/pprof/trace", securitymiddleware.InternalOnly(internalCIDRs, http.HandlerFunc(pprof.Trace)))
}

// configureRuntimeProfiling applies optional mutex and blocking profiler rates from the environment.
// Invalid or negative values fail startup instead of silently disabling profiling.
func configureRuntimeProfiling() error {
	if value := os.Getenv("LEOXY_MUTEX_PROFILE_FRACTION"); value != "" {
		fraction, err := strconv.Atoi(value)
		if err != nil || fraction < 0 {
			return fmt.Errorf("LEOXY_MUTEX_PROFILE_FRACTION must be a non-negative integer")
		}
		runtime.SetMutexProfileFraction(fraction)
	}
	if value := os.Getenv("LEOXY_BLOCK_PROFILE_RATE"); value != "" {
		rate, err := strconv.Atoi(value)
		if err != nil || rate < 0 {
			return fmt.Errorf("LEOXY_BLOCK_PROFILE_RATE must be a non-negative integer")
		}
		runtime.SetBlockProfileRate(rate)
	}
	return nil
}

// newHTTPRoot applies global rate limiting while allowing liveness checks through during overload.
func newHTTPRoot(mux, protected http.Handler, security file.Security) http.Handler {
	limited := securitymiddleware.RedisTokenBucketRateLimitWithTLS(
		security.RedisConnect,
		security.RedisAddr,
		security.RedisPassword,
		security.RedisDB,
		security.RedisTLS,
		security.GlobalRateLimit,
		security.GlobalRateBurst,
		"leoxy:global",
		security.RedisFailOpen,
		protected,
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Keep liveness checks available during overload so they can report process health.
		if r.URL.Path == "/ping" || r.URL.Path == "/health/live" {
			mux.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	})
}

// listenAddress joins host and port while preserving an already combined address.
func listenAddress(host, port string) string {
	port = strings.TrimSpace(port)
	if port == "" {
		port = "80"
	}
	if strings.Contains(port, ":") {
		return port
	}
	return net.JoinHostPort(strings.TrimSpace(host), port)
}

// buildTLS returns nil when TLS is not configured, otherwise it prepares TLS and optional client verification.
func buildTLS(sec file.Security) (*tls.Config, error) {
	if sec.TLSCert == "" || sec.TLSKey == "" {
		return nil, nil
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if sec.ClientCA != "" {
		pem, err := os.ReadFile(sec.ClientCA)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("client_ca contains no valid certificates")
		}
		config.ClientCAs = pool
		config.ClientAuth = tls.VerifyClientCertIfGiven
		if sec.RequireMTLS {
			// Required mTLS rejects connections that omit a valid client certificate.
			config.ClientAuth = tls.RequireAndVerifyClientCert
		}
	}
	return config, nil
}

// startTCP binds one TCP listener and runs its proxy loop until the shared stop channel closes.
func startTCP(streams *sync.WaitGroup, resource file.Upstream, policy *shared.StreamPolicy, done <-chan struct{}) error {
	listener, err := net.Listen("tcp", strings.TrimSpace(resource.Listen))
	if err != nil {
		return fmt.Errorf("listen on %s: %w", resource.Listen, err)
	}
	target := strings.TrimSpace(resource.ServerURL)
	streams.Add(1)
	go func() {
		defer streams.Done()
		log.Printf("TCP proxy %q listening on %s -> %s", resource.Name, listener.Addr(), target)
		if err := tcp.RunTCPProxy(listener, target, policy, done); err != nil {
			log.Printf("TCP proxy %q stopped: %v", resource.Name, err)
		}
	}()
	return nil
}

// startUDP binds one UDP socket and runs its session-based proxy loop until shutdown.
func startUDP(streams *sync.WaitGroup, resource file.Upstream, policy *shared.StreamPolicy, done <-chan struct{}) error {
	addr, err := net.ResolveUDPAddr("udp", strings.TrimSpace(resource.Listen))
	if err != nil {
		return fmt.Errorf("resolve listen address %s: %w", resource.Listen, err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", resource.Listen, err)
	}
	target := strings.TrimSpace(resource.ServerURL)
	streams.Add(1)
	go func() {
		defer streams.Done()
		log.Printf("UDP proxy %q listening on %s -> %s", resource.Name, conn.LocalAddr(), target)
		if err := udp.RunUDPProxy(conn, target, policy, done); err != nil {
			log.Printf("UDP proxy %q stopped: %v", resource.Name, err)
		}
	}()
	return nil
}

// registerHTTP validates upstream targets, composes route security, and mounts the resulting handler.
// It returns valid targets for readiness checks; an empty group is returned when no target is usable.
func registerHTTP(mux *http.ServeMux, global file.Security, resource file.Upstream, defaultTrusted []*net.IPNet) []*url.URL {
	serverURLs := resource.Servers
	if len(serverURLs) == 0 && resource.ServerURL != "" {
		serverURLs = []string{resource.ServerURL}
	}

	targets := make([]*url.URL, 0, len(serverURLs))
	for _, serverURL := range serverURLs {
		target, err := proxy.ParseHTTPUpstreamURL(serverURL)
		if err != nil {
			log.Printf("invalid upstream %q: %v", serverURL, err)
			continue
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		log.Printf("upstream %q has no valid servers", resource.Name)
		return nil
	}

	// Route-specific trusted proxy ranges override the server-wide defaults.
	prefix := file.NormalizePath(resource.Path)
	security := resource.Security
	trustedValues := global.TrustedProxyCIDRs
	trusted := defaultTrusted
	if len(security.TrustedProxyCIDRs) > 0 {
		trustedValues = security.TrustedProxyCIDRs
		var err error
		trusted, err = common.ParseCIDRs(trustedValues)
		if err != nil {
			log.Fatalf("invalid trusted proxy CIDR for %q: %v", resource.Name, err)
		}
	}
	if security.MaxBody <= 0 {
		security.MaxBody = resource.Body
	}
	if security.MaxBody <= 0 {
		security.MaxBody = global.MaxBody
	}
	// Body limiting runs inside access control and before proxying, so oversized requests never reach upstreams.
	var handler = proxy.ExtendStreaming(proxy.LoadBalancedProxyHandler(prefix, targets, resource.IP, trusted))
	handler = securitymiddleware.Body(security.MaxBody, handler)
	secured, err := securitymiddleware.AccessControlWithJWT(
		security.AllowCIDRs,
		security.DenyCIDRs,
		security.AllowedMethods,
		security.AllowedPaths,
		security.APIKeys,
		security.JWTSecret,
		security.JWTIssuer,
		security.JWTAudience,
		security.RequireMTLS,
		handler,
		trustedValues...,
	)
	if err != nil {
		log.Fatalf("invalid security configuration for %q: %v", resource.Name, err)
	}
	rateLimit, rateLimitBurst := security.RateLimit, security.RateLimitBurst
	// The root route keeps its configured limits; other routes inherit global limits when unset.
	if prefix != "/" && rateLimit <= 0 {
		rateLimit, rateLimitBurst = global.RateLimit, global.RateLimitBurst
	}
	handler = securitymiddleware.RateLimit(
		rateLimit,
		rateLimitBurst,
		security.RouteRateLimit,
		security.RouteRateBurst,
		0,
		0,
		prefix,
		secured,
		trusted,
	)

	if prefix == "/" {
		mux.Handle("/", handler)
	} else {
		// Register both exact-prefix and subtree patterns so requests with and without a trailing slash work.
		mux.Handle(prefix, handler)
		mux.Handle(prefix+"/", handler)
	}
	return targets
}
