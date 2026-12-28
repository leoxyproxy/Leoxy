// This file parses and validates HTTP upstream URLs.
package proxy

import (
	"fmt"
	"net/url"
	"strings"
)

// ParseHTTPUpstreamURL accepts only absolute HTTP(S) URLs with a non-empty host.
func ParseHTTPUpstreamURL(value string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return nil, err
	}
	target.Scheme = strings.ToLower(target.Scheme)
	// Normalize scheme casing before enforcing the supported protocols and authority.
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("upstream URL must use http or https and include a host")
	}
	return target, nil
}
