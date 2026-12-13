// Package httpx writes the shared error envelope for Planner REST endpoints.
package httpx

import (
	"encoding/json"
	"net/http"

	errorsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
)

// Canonical error codes. Handlers reach for these constants rather than
// open-coding the strings so the wire-side vocabulary stays narrow.
// Add new codes here as the API surface grows; document each one.
const (
	// CodeInvalidRequest covers all client-side parse / validation
	// failures (malformed JSON, missing required field, unknown field).
	CodeInvalidRequest = "invalid_request"

	// CodeNotFound is the canonical 404 code. Use when a resource
	// identifier resolves to nothing rather than for "endpoint missing".
	CodeNotFound = "not_found"

	// CodeUnauthenticated covers requests that lack a verified owner.
	CodeUnauthenticated = "unauthenticated"

	// CodeAborted covers a request that could not apply because its revision
	// or other precondition changed. Callers should refresh before retrying.
	CodeAborted = "aborted"

	// CodeAlreadyExists covers a create or identity request that conflicts
	// with an existing record.
	CodeAlreadyExists = "already_exists"

	// CodeInternal is the catch-all 500 code. Pair with a server-side
	// log line carrying the underlying error; the wire message stays
	// human-safe.
	CodeInternal = "internal"
)

// WriteError encodes the string-only ErrorEnvelope as JSON. Invalid UTF-8 is
// replaced during encoding so a malformed label cannot change the HTTP status.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(&errorsv1.ErrorEnvelope{Code: code, Message: message})
}
