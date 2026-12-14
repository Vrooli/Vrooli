package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/apihttp"
	errorsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/errors"
	"web-console/internal/errorcontract"
	"web-console/session"

	"github.com/gorilla/mux"
)

// DOC: docs/internal/ERROR_SEMANTICS.md
// DOC: docs/internal/SEAMS.md#axis-3-error-codes-recovery-api-ui

type ErrorResponse = errorsv1.ErrorEnvelope

// writeJSON encodes data as a JSON response with the given HTTP status code.
// The response boundary owns write-failure reporting because the response may
// already be partially written.
func writeJSON(w http.ResponseWriter, status int, data any) {
	if err := apihttp.WriteJSONResponse(w, status, data); err != nil {
		apihttp.ReportAPIResponseWriteFailure(log.Default(), w, apihttp.APIResponseWriteFailure{
			RequestID: w.Header().Get("X-Request-ID"), Status: status, Cause: err,
		})
	}
}

// writeNoStoreJSON is the shared response boundary for sensitive or
// user-specific JSON that must not be cached by browsers or proxies.
func writeNoStoreJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, data)
}

// writeCatalogError writes and logs one catalog-backed REST failure. The
// message parameter may add safe context, such as a resource ID.
func writeCatalogError(w http.ResponseWriter, r *http.Request, code, message string) {
	writeRequestCatalogFailure(w, r, requestCatalogOperation(r), code, message, nil)
}

// writeCatalogFailure writes and logs one catalog-backed REST failure.
func writeCatalogFailure(w http.ResponseWriter, r *http.Request, code, message string, cause error) {
	writeRequestCatalogFailure(w, r, requestCatalogOperation(r), code, message, cause)
}

// requestCatalogOperation derives a stable diagnostic operation for legacy
// handlers that use the catalog helpers instead of naming each action. Route
// templates keep resource IDs out of the operation label; direct handler calls
// without a matched route retain the generic fallback.
func requestCatalogOperation(r *http.Request) string {
	if r == nil {
		return "api.catalog"
	}
	route := mux.CurrentRoute(r)
	if route == nil {
		return "api.catalog"
	}
	template, err := route.GetPathTemplate()
	if err != nil || template == "" {
		return "api.catalog"
	}
	path := strings.Trim(strings.ReplaceAll(template, "/", "."), ".")
	if path == "" {
		return "api.catalog"
	}
	return "rest." + strings.ToLower(r.Method) + "." + path
}

func catalogError(code string) errorcontract.Definition {
	if ae, ok := errorcontract.Lookup(code); ok {
		return ae
	}
	return errorcontract.Definition{
		Status:   http.StatusInternalServerError,
		Category: apihttp.FailureCategoryInternal,
		Recovery: "Share the request reference with server logs",
	}
}

// writeRequestCatalogError emits the canonical REST error and one correlated
// failure log entry. Use it for action endpoints so their category/code are
// searchable by the same request ID displayed to the operator.
func writeRequestCatalogError(w http.ResponseWriter, r *http.Request, operation, code, message string) {
	writeRequestCatalogFailure(w, r, operation, code, message, nil)
}

// writeRequestCatalogFailure records a known internal cause without exposing it
// in the response. Use it when the boundary has a useful dependency or storage
// error that should be correlated with the user-facing request reference.
func writeRequestCatalogFailure(w http.ResponseWriter, r *http.Request, operation, code, message string, cause error) {
	errorcontract.WriteRequestFailure(w, r, operation, code, message, retrySafeReadFailure(r, code), nil, cause)
}

// Retry a failed read only when the catalog identifies a server-side
// dependency failure. Mutations stay opt-in because their replay safety is
// owned by the action contract, not inferred from the error code.
func retrySafeReadFailure(r *http.Request, code string) bool {
	// Starting a terminal is a side effect even when reached via a GET
	// (for example a connection upgrade). Never advise replaying a spawn.
	if r == nil || r.Method != http.MethodGet || code == "pty_spawn_failed" {
		return false
	}
	definition, ok := errorcontract.Lookup(code)
	return ok && definition.Category == apihttp.FailureCategoryDependency && definition.Status >= http.StatusInternalServerError
}

func logRequestCatalogFailure(r *http.Request, operation, code string, responseStatus int, retry bool, cause error) {
	var responseWriter http.ResponseWriter
	if r != nil {
		if observed, ok := r.Context().Value(responseObservationKey{}).(*observedResponseWriter); ok {
			responseWriter = observed
		}
	}
	errorcontract.LogFailure(responseWriter, nil, apihttp.APIFailure{
		Operation: operation, RequestID: getRequestID(r), Code: code,
		Transport: apihttp.FailureTransportHTTP, ResponseStatus: responseStatus,
		Retry: retry, Cause: cause,
	})
}

// logCatalogFailure records a catalog-backed failure at a non-HTTP boundary,
// such as an already-upgraded WebSocket. requestID is the same ID returned by
// the request middleware; transport identifies the boundary that observed it.
func logCatalogFailure(requestID, operation, code string, transport apihttp.FailureTransport, responseStatus int, retry bool, cause error) {
	errorcontract.LogFailure(nil, nil, apihttp.APIFailure{
		Operation: operation, RequestID: requestID, Code: code,
		Transport: transport, ResponseStatus: responseStatus, Retry: retry, Cause: cause,
	})
}

func logBackgroundCatalogFailure(operation, operationID, code, resourceID string, cause error) {
	errorcontract.LogFailure(nil, nil, apihttp.APIFailure{
		Operation: operation, OperationID: operationID, Code: code,
		Transport: apihttp.FailureTransportBackground, ResourceID: resourceID, Cause: cause,
	})
}

func writeRequestBodyError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeRequestCatalogError(w, r, operation, "request_too_large", "Request body exceeds the allowed size")
		return
	}
	writeRequestCatalogError(w, r, operation, "invalid_body", "Request body is not valid JSON")
}

// decodeJSON reads r.Body into dst, writing a request-aware body failure and
// returning false when decoding fails. Callers should return on false.
func decodeJSON(w http.ResponseWriter, r *http.Request, operation string, dst any) bool {
	if r.Body != nil {
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
			writeRequestBodyError(w, r, operation, err)
			return false
		}
	}
	return true
}

// lookupSession extracts the {id} path variable, looks up the session, and
// writes a "session_not_found" error if it doesn't exist. Returns nil when
// the session was not found (callers should return immediately).
func (s *Server) lookupSession(w http.ResponseWriter, r *http.Request) *session.Session {
	id := mux.Vars(r)["id"]
	sess, ok := s.sessions.Get(id)
	if !ok {
		writeCatalogError(w, r, "session_not_found",
			"Session "+sanitizeID(id)+" not found")
		return nil
	}
	return sess
}

// sanitizeID truncates and cleans an ID for safe inclusion in user-facing messages.
// Prevents log injection and overly long values in error responses.
func sanitizeID(id string) string {
	// Strip control characters
	clean := strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, id)
	if len(clean) > 40 {
		clean = clean[:40] + "..."
	}
	return clean
}
