// Package httpx holds the production HTTP-boundary helpers REST handlers
// in this scenario share: the typed error envelope writer and the proto
// response writer for deliberate REST exceptions.
//
// Distinct from internal/testutil/httpx — that sibling holds the
// test-side LiveServer harness. Both packages live under the same
// "httpx" name because they're both HTTP-boundary helpers; Go imports
// by full path, so the duplicate base name is ergonomic, not a clash.
//
// Resist generalising into a god-helper grab bag. Connect-RPC owns
// proto-typed unary JSON. Helpers here are for deliberate REST edges
// such as multipart uploads.
package httpx

import (
	"log/slog"
	"net/http"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

// Canonical error codes. Handlers reach for these constants rather than
// open-coding the strings so the wire-side vocabulary stays narrow.
// Add new codes here as the API surface grows; document each one.
const (
	// CodeInvalidRequest covers all client-side parse / validation
	// failures (malformed JSON, missing required field, unknown field).
	CodeInvalidRequest = "invalid_request"

	// CodeUnauthenticated covers requests lacking an accepted identity.
	CodeUnauthenticated = "unauthenticated"

	// CodeSpendLimit blocks online work before a charge. It carries no
	// purchase requirement. CodeModelMissing can lead to a local install.
	CodeSpendLimit   = "spend_limit"
	CodeModelMissing = "model_missing"

	// CodeConflict means the requested change disagrees with current state.
	CodeConflict = "conflict"

	// CodeNotFound is the canonical 404 code. Use when a resource
	// identifier resolves to nothing rather than for "endpoint missing".
	CodeNotFound = "not_found"

	// CodeInternal is the catch-all 500 code. Pair with a server-side
	// log line carrying the underlying error; the wire message stays
	// human-safe.
	CodeInternal = "internal"

	// CodeForbidden is the canonical 403 code. Use when a request is well-formed
	// but policy refuses it (e.g. the Responsible-Use deployment gate requiring a
	// consent affirmation for an identity-altering op on the public tier).
	CodeForbidden = "forbidden"

	// CodeHouseholdLicenseRequired means Studio can pause the batch before
	// this row, retain completed changes and offer offline restoration.
	CodeHouseholdLicenseRequired = "household_license_required"

	// CodeRateLimited is the canonical 429 code. Use when a tier's abuse throttle
	// rejects a request that would otherwise be allowed.
	CodeRateLimited = "rate_limited"

	// CodeUnavailable is the 503 code for a technical dependency the request needs
	// (e.g. the required safety reviewer timed out or has no weights). It is
	// deliberately distinct from CodeForbidden: a policy refusal and an
	// unavailable reviewer are different outcomes for the caller and for model
	// quality accounting.
	CodeUnavailable = "unavailable"
)

// WriteError serialises a proto-typed ErrorEnvelope as the response
// body and sets the status code. Content-Type is set to application/json
// because protojson.Marshal returns canonical JSON, not protobuf binary.
//
// Handlers reach for WriteError on every non-2xx path so the wire
// vocabulary stays consistent. Translation from typed sentinels (e.g.,
// notes.ErrNoteNotFound, notes.ErrInvalidNote) to (status, code,
// message) tuples is the handler's responsibility — this writer just
// emits.
//
// # Why no logger seam here
//
// WriteError is a package-level function called from every handler;
// threading a *log.Logger through every callsite would impose seam
// overhead for a branch that cannot fire in practice (the marshal
// failure below is unreachable for the ErrorEnvelope shape — no
// oneofs, no recursion, no Any, no large payloads). The fallback
// uses the global log package by intent, gated by a comment so a
// scenario adding a new envelope shape remembers to revisit if the
// new shape introduces a real failure mode. If that day comes, the
// right move is to thread the logger; do not silently drop the log.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	envelope := &sharedv1.ErrorEnvelope{
		Code:    code,
		Message: message,
	}
	body, err := protojson.Marshal(envelope)
	if err != nil {
		// Unreachable for the current ErrorEnvelope shape (see header
		// comment). If a future shape change makes this firable, the
		// scenario MUST thread a logger through WriteError instead of
		// keeping this global-log fallback.
		slog.Warn("httpx.WriteError: protojson marshal failed", "error", err)
		body = []byte(`{"code":"internal","message":"error envelope marshal failed"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// WriteProto serialises msg as proto JSON for REST endpoints whose response
// metadata is still proto-typed. Connect-RPC handlers do not use this helper.
func WriteProto(w http.ResponseWriter, status int, msg proto.Message) {
	body, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(msg)
	if err != nil {
		slog.Warn("httpx.WriteProto: protojson marshal failed", "error", err)
		WriteError(w, http.StatusInternalServerError, CodeInternal, "response marshal failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
