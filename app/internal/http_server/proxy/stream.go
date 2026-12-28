// This file configures HTTP handlers to support long-lived streaming responses.
package proxy

import (
	"net/http"
	"strings"
	"time"
)

// ExtendStreaming clears the response write deadline for Server-Sent Event streams.
func ExtendStreaming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Long-lived event streams must outlive the server's ordinary write timeout.
		if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			controller := http.NewResponseController(w)
			_ = controller.SetWriteDeadline(time.Time{})
		}
		next.ServeHTTP(w, r)
	})
}
