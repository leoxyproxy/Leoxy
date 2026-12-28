// Package security provides HTTP authentication, access control, and rate limiting.
package security

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/elrefai99/Leoxy/app/internal/common"
	"github.com/golang-jwt/jwt/v5"
)

// minJWTSecretLength rejects JWT signing secrets shorter than 256 bits of input.
const minJWTSecretLength = 32

// AccessControl builds middleware that checks client networks, methods, paths,
// API keys or a JWT, and optionally a verified client certificate before dispatch.
func AccessControl(allow, deny []string, methods, paths, apiKeys []string, jwtSecret string, requireMTLS bool, next http.Handler, trustedProxyCIDRs ...string) (http.Handler, error) {
	return accessControl(allow, deny, methods, paths, apiKeys, jwtSecret, "", "", requireMTLS, next, trustedProxyCIDRs...)
}

// AccessControlWithJWT is AccessControl with optional JWT issuer and audience checks.
func AccessControlWithJWT(allow, deny []string, methods, paths, apiKeys []string, jwtSecret, jwtIssuer, jwtAudience string, requireMTLS bool, next http.Handler, trustedProxyCIDRs ...string) (http.Handler, error) {
	return accessControl(allow, deny, methods, paths, apiKeys, jwtSecret, jwtIssuer, jwtAudience, requireMTLS, next, trustedProxyCIDRs...)
}

// accessControl validates policy configuration once, then applies checks to each
// request in an order that rejects network and routing violations early.
func accessControl(allow, deny []string, methods, paths, apiKeys []string, jwtSecret, jwtIssuer, jwtAudience string, requireMTLS bool, next http.Handler, trustedProxyCIDRs ...string) (http.Handler, error) {
	if jwtSecret != "" && len(jwtSecret) < minJWTSecretLength {
		return nil, errors.New("jwt_secret must be at least 32 bytes")
	}
	for _, key := range apiKeys {
		if strings.TrimSpace(key) == "" {
			return nil, errors.New("api_keys must not contain empty values")
		}
	}
	allowed, err := networks(allow)
	if err != nil {
		return nil, err
	}
	denied, err := networks(deny)
	if err != nil {
		return nil, err
	}
	methodSet := set(methods)
	trusted, err := networks(trustedProxyCIDRs)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Forwarding headers are trusted only when the direct peer is in this list.
		ip := net.ParseIP(common.GetClientIP(r, trusted))
		for _, network := range denied {
			if ip != nil && network.Contains(ip) {
				http.Error(w, "access denied", http.StatusForbidden)
				return
			}
		}
		if len(allowed) > 0 {
			matched := false
			for _, network := range allowed {
				if ip != nil && network.Contains(ip) {
					matched = true
					break
				}
			}
			if !matched {
				http.Error(w, "access denied", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodTrace || (len(methodSet) > 0 && !methodSet[r.Method]) {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if len(paths) > 0 && !matchesPath(path.Clean(r.URL.Path), paths) {
			http.NotFound(w, r)
			return
		}
		// Check both supported API-key locations while allowing Authorization to
		// carry a JWT instead of an API key.
		apiKeyValid := validAPIKey(r.Header.Get("Authorization"), apiKeys) || validAPIKey(r.Header.Get("X-API-Key"), apiKeys)
		jwtValid := jwtSecret != "" && validJWT(r.Header.Get("Authorization"), jwtSecret, jwtIssuer, jwtAudience)
		if (len(apiKeys) > 0 || jwtSecret != "") && !apiKeyValid && !jwtValid {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		// Remove Leoxy's own bearer key before the request reaches an upstream.
		if validAPIKey(r.Header.Get("Authorization"), apiKeys) {
			r.Header.Del("Authorization")
		}
		if requireMTLS && (r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.VerifiedChains) == 0) {
			http.Error(w, "client certificate required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}

// networks parses CIDR strings into network masks and stops at the first invalid value.
func networks(values []string) ([]*net.IPNet, error) {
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

// set uppercases configured method names before storing them in the policy lookup map.
func set(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		result[strings.ToUpper(strings.TrimSpace(value))] = true
	}
	return result
}

// matchesPath reports whether any configured glob matches the cleaned request path.
func matchesPath(value string, patterns []string) bool {
	for _, pattern := range patterns {
		if matched, _ := path.Match(pattern, value); matched {
			return true
		}
	}
	return false
}

// validAPIKey compares fixed-size hashes so a mismatch does not reveal how many
// leading bytes of a configured key matched.
func validAPIKey(value string, keys []string) bool {
	value = strings.TrimSpace(strings.TrimPrefix(value, "Bearer "))
	if value == "" {
		return false
	}
	sum := sha256.Sum256([]byte(value))
	matched := 0
	for _, key := range keys {
		expected := sha256.Sum256([]byte(key))
		matched |= subtle.ConstantTimeCompare(sum[:], expected[:])
	}
	return matched == 1
}

// validJWT accepts only HS256 tokens with required expiration and configured
// issuer or audience claims; a small leeway tolerates clock skew.
func validJWT(value, secret, issuer, audience string) bool {
	options := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30 * time.Second),
	}
	if issuer != "" {
		options = append(options, jwt.WithIssuer(issuer))
	}
	if audience != "" {
		options = append(options, jwt.WithAudience(audience))
	}
	token, err := jwt.Parse(strings.TrimSpace(strings.TrimPrefix(value, "Bearer ")), func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(secret), nil
	}, options...)
	return err == nil && token.Valid
}
