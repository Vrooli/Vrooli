// Package httpjson writes JSON responses and records failures that otherwise
// disappear when clients disconnect or response serialization fails.
package httpjson

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
)

// Encode writes value as a JSON response and logs response write failures.
// Headers and status codes remain the caller's responsibility.
func Encode(w io.Writer, value any) {
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("failed to write JSON response", "error", err)
	}
}

// Error writes the standard JSON error envelope used by API Library routes.
// The caller owns cache and other route-specific headers.
func Error(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	Encode(w, struct {
		Error string `json:"error"`
	}{Error: message})
}
