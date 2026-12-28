// Package security provides HTTP request body size enforcement.
package security

import (
	"bytes"
	"errors"
	"io"
	"net/http"
)

// Body limits request bodies to limitMB mebibytes. Unknown-length bodies are
// buffered and checked before the next handler runs so oversized uploads cannot
// partially reach application code.
func Body(limitMB int, next http.Handler) http.Handler {
	if limitMB <= 0 {
		return next
	}
	limit := int64(limitMB) * 1024 * 1024

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > limit {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		if r.Body != nil && r.Body != http.NoBody {
			if r.ContentLength < 0 {
				// Buffer unknown-length bodies to detect oversize input before dispatch
				// and to replay the checked bytes to the next handler.
				body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
				if err != nil {
					var maxBytesError *http.MaxBytesError
					if errors.As(err, &maxBytesError) {
						http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
					} else {
						http.Error(w, "invalid request body", http.StatusBadRequest)
					}
					return
				}
				_ = r.Body.Close()
				r.Body = io.NopCloser(bytes.NewReader(body))
				// Preserve unknown length when trailers exist because downstream code
				// still needs the request to retain trailer semantics.
				if len(r.Trailer) == 0 {
					r.ContentLength = int64(len(body))
				}
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
		}
		next.ServeHTTP(w, r)
	})
}
