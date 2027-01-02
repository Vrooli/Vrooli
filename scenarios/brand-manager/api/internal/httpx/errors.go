// Package httpx holds shared HTTP response conventions for the REST endpoints.
package httpx

import (
	"encoding/json"
	"net/http"
)

// WriteError publishes a stable code and client-safe message. Older clients read
// the same message from error. Keep internal error causes in server logs.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message, "error": message})
}
