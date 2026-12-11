package middleware

import (
	"net/http"
	"strings"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/sirupsen/logrus"
)

// NewPrivacySafeRequestLogger records request shape and timing without query
// strings or owner session identifiers. Request bodies and headers are never
// read, so receipts, cookies, SDP, clipboard, and input stay outside logs.
func NewPrivacySafeRequestLogger(logger *logrus.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wrapped := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
			started := time.Now()
			defer func() {
				logger.WithFields(logrus.Fields{
					"method":      r.Method,
					"path":        safeRequestPath(r.URL.Path),
					"status":      wrapped.Status(),
					"bytes":       wrapped.BytesWritten(),
					"duration_ms": time.Since(started).Milliseconds(),
				}).Info("HTTP request")
			}()
			next.ServeHTTP(wrapped, r)
		})
	}
}

func safeRequestPath(path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		if i >= 2 && parts[i-2] == "ws" && parts[i-1] == "sessions" {
			parts[i] = ":session"
		}
		if i >= 4 && parts[i-4] == "api" && parts[i-3] == "v1" && parts[i-2] == "recordings" && parts[i-1] == "live" {
			if parts[i] == "session" && i+1 < len(parts) {
				parts[i+1] = ":session"
			} else if parts[i] != "" {
				parts[i] = ":session"
			}
		}
		if i >= 3 && parts[i-3] == "api" && parts[i-2] == "v1" && parts[i-1] == "browser" && parts[i] == "sessions" && i+1 < len(parts) {
			parts[i+1] = ":session"
		}
	}
	return strings.Join(parts, "/")
}
