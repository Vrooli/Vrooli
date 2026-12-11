package errorcontract

import (
	"log"
	"net/http"
	"strconv"

	"github.com/vrooli/api-core/apihttp"
	errorsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/errors"
)

// FailureLoggedHeader is an internal response marker used by the outer HTTP
// observer to avoid logging a canonical failure twice. The observer removes it
// before the response reaches the client.
const FailureLoggedHeader = "X-Web-Console-Internal-Failure-Logged"

type failureLogMarker interface {
	MarkFailureLogged()
}

// LogConnectOutcomeFailure records a domain failure returned inside a
// successful Connect response. The wire status stays 200; the catalog owns
// the failure status and category in the shared log record.
func LogConnectOutcomeFailure(logger apihttp.PrintfLogger, failure apihttp.APIFailure) {
	failure.ResponseStatus = http.StatusOK
	failure.Transport = apihttp.FailureTransportConnect
	LogFailure(nil, logger, failure)
}

// WriteResponse writes the canonical Web Console REST error envelope and its
// diagnostic headers. The catalog owns status, category, and recovery policy.
func WriteResponse(w http.ResponseWriter, code string, definition Definition, retry bool, details map[string]string) error {
	SetFailureHeaders(w, code, definition, retry)
	return apihttp.WriteJSONResponse(w, definition.Status, errorsv1.ErrorEnvelope{
		Message:  definition.Message,
		Code:     code,
		Details:  details,
		Category: definition.Category,
		Recovery: definition.Recovery,
		Retry:    retry,
	})
}

// SetFailureHeaders applies the catalog-backed metadata to custom response
// bodies that cannot use the standard ErrorEnvelope shape.
func SetFailureHeaders(w http.ResponseWriter, code string, definition Definition, retry bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Web-Console-Error-Code", code)
	w.Header().Set("X-Web-Console-Error-Category", definition.Category)
	w.Header().Set("X-Web-Console-Retry", strconv.FormatBool(retry))
	w.Header().Set("X-Web-Console-Recovery", definition.Recovery)
}

// WriteRequestFailure writes a catalog-backed error and one correlated log
// record. Details are safe, machine-readable response extensions. The shared
// log records cause type and Connect status, not arbitrary cause text.
func WriteRequestFailure(w http.ResponseWriter, r *http.Request, operation, code, message string, retry bool, details map[string]string, cause error) {
	definition, ok := Lookup(code)
	if !ok {
		code = "internal_error"
		definition, _ = Lookup(code)
	}
	if message != "" {
		definition.Message = message
	}
	requestID := r.Header.Get("X-Request-ID")
	LogFailure(w, nil, apihttp.APIFailure{
		Operation: operation, RequestID: requestID, Code: code,
		ResponseStatus: definition.Status, Retry: retry, Cause: cause,
	})
	if err := WriteResponse(w, code, definition, retry, details); err != nil {
		apihttp.ReportAPIResponseWriteFailure(log.Default(), w, apihttp.APIResponseWriteFailure{
			Operation: operation, RequestID: requestID, Status: definition.Status, Cause: err,
		})
	}
}

// LogFailure records catalog-backed failure semantics for an already
// observed request. It is also used when a proxy has committed the upstream
// response and can no longer replace it with an error envelope.
func LogFailure(w http.ResponseWriter, logger apihttp.PrintfLogger, failure apihttp.APIFailure) {
	definition, ok := Lookup(failure.Code)
	category, failureStatus := apihttp.FailureCategory(""), 0
	if ok {
		category, failureStatus = apihttp.FailureCategory(definition.Category), definition.Status
	} else if failure.Category.Valid() {
		category, failureStatus = failure.Category, failure.FailureStatus
		definition = Definition{Category: string(category), Status: failureStatus}
	} else {
		failure.Code = "internal_error"
		definition, _ = Lookup(failure.Code)
		category, failureStatus = apihttp.FailureCategory(definition.Category), definition.Status
	}
	if marker, ok := w.(failureLogMarker); ok {
		marker.MarkFailureLogged()
	}
	if w != nil && failure.ResponseStatus >= http.StatusBadRequest {
		SetFailureHeaders(w, failure.Code, definition, failure.Retry)
	}
	if failure.Transport == "" && w != nil {
		failure.Transport = apihttp.FailureTransportHTTP
	}
	failure.Category = category
	failure.FailureStatus = failureStatus
	if failure.ConnectCode == "" {
		failure.ConnectCode = ConnectCodeFromCause(failure.Cause)
	}
	apihttp.LogAPIFailure(logger, failure)
}
