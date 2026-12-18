// Package httpjson writes JSON responses and records failures that otherwise
// disappear when clients disconnect or response serialization fails.
package httpjson

import (
	"encoding/json"
	"io"
	"log/slog"
)

// Encode writes value as a JSON response and logs response write failures.
// Headers and status codes remain the caller's responsibility.
func Encode(w io.Writer, value any) {
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("failed to write JSON response", "error", err)
	}
}
