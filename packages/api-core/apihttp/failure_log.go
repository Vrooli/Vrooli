package apihttp

import (
	"fmt"
	"log"
	"strings"
)

const (
	maxFailureOperationLength = 128
	maxFailureTokenLength     = 128
	maxFailureCodeLength      = 80
	maxConnectCodeLength      = 64
)

type (
	// FailureTransport is the bounded set of API boundaries used in failure logs.
	FailureTransport string
	// FailureCategory is the bounded set of categories used in failure logs.
	FailureCategory string
)

const (
	FailureCategoryValidation    = "validation"
	FailureCategoryAuthorization = "authorization"
	FailureCategoryResourceLimit = "resource_limit"
	FailureCategoryDependency    = "dependency"
	FailureCategoryInternal      = "internal"

	FailureTransportUnspecified FailureTransport = "unspecified"
	FailureTransportHTTP        FailureTransport = "http"
	FailureTransportConnect     FailureTransport = "connect"
	FailureTransportWebSocket   FailureTransport = "websocket"
	FailureTransportBrowser     FailureTransport = "browser"
	FailureTransportBackground  FailureTransport = "background"
)

// Valid reports whether category is one of the bounded failure categories.
func (category FailureCategory) Valid() bool {
	switch category {
	case FailureCategoryValidation, FailureCategoryAuthorization, FailureCategoryResourceLimit, FailureCategoryDependency, FailureCategoryInternal:
		return true
	default:
		return false
	}
}

// PrintfLogger is the minimal log sink shared by API HTTP middleware. The
// standard log.Logger satisfies it, as do scenario loggers with Printf.
type PrintfLogger interface {
	Printf(format string, args ...any)
}

// APIFailure is the structured, transport-neutral context for a rejected API
// operation. Scenario code owns the values and mappings; this type only logs
// them consistently. Telemetry identifiers must be stable tokens; the logger
// omits unsafe or oversized values. Cause supplies diagnostic type information.
// Its message is never logged because arbitrary errors can contain secrets or
// user data.
type APIFailure struct {
	Operation      string
	RequestID      string
	Code           string
	Category       FailureCategory
	Retry          bool
	FailureStatus  int
	ResponseStatus int
	Transport      FailureTransport
	ConnectCode    string
	OperationID    string
	ResourceID     string
	ClientEventID  string
	Cause          error
}

// LogAPIFailure writes one quoted key-value record for an API failure. It fills
// missing operation, code, and category fields, omits unsafe or oversized
// correlation values, and normalizes unknown transports, so telemetry
// dimensions remain queryable. A nil logger uses the standard logger.
func LogAPIFailure(logger PrintfLogger, failure APIFailure) {
	if logger == nil {
		logger = log.Default()
	}
	failure.Operation = safeFailureOperation(failure.Operation)
	if failure.Operation == "" {
		failure.Operation = "api.unclassified"
	}
	failure.Code = safeFailureToken(failure.Code, maxFailureCodeLength)
	if failure.Code == "" {
		failure.Code = "unknown_error"
	}
	failure.RequestID = safeFailureToken(failure.RequestID, maxFailureTokenLength)
	failure.ConnectCode = safeFailureToken(failure.ConnectCode, maxConnectCodeLength)
	failure.OperationID = safeFailureToken(failure.OperationID, maxFailureTokenLength)
	failure.ResourceID = safeFailureToken(failure.ResourceID, maxFailureTokenLength)
	failure.ClientEventID = safeFailureToken(failure.ClientEventID, maxFailureTokenLength)
	if !failure.Category.Valid() {
		failure.Category = FailureCategoryInternal
	}
	switch failure.Transport {
	case FailureTransportHTTP, FailureTransportConnect, FailureTransportWebSocket, FailureTransportBrowser, FailureTransportBackground:
	default:
		failure.Transport = FailureTransportUnspecified
	}
	logger.Printf("api_failure operation=%q request_id=%q error_code=%q category=%q retry=%t failure_status=%d response_status=%d transport=%q connect_code=%q operation_id=%q resource_id=%q client_event_id=%q cause_type=%q",
		failure.Operation, failure.RequestID, failure.Code, failure.Category,
		failure.Retry, failure.FailureStatus, failure.ResponseStatus,
		failure.Transport, failure.ConnectCode, failure.OperationID, failure.ResourceID, failure.ClientEventID, safeCauseType(failure.Cause))
}

func safeFailureOperation(value string) string {
	return safeFailureValue(value, maxFailureOperationLength, "._:-/{}*")
}

func safeFailureToken(value string, maxLength int) string {
	return safeFailureValue(value, maxLength, "._:-")
}

func safeFailureValue(value string, maxLength int, additionalASCII string) string {
	if len(value) == 0 || len(value) > maxLength || !isASCIIAlphaNumeric(value[0]) {
		return ""
	}
	for i := 1; i < len(value); i++ {
		if isASCIIAlphaNumeric(value[i]) || strings.IndexByte(additionalASCII, value[i]) >= 0 {
			continue
		}
		return ""
	}
	return value
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

func safeCauseType(cause error) string {
	if cause == nil {
		return ""
	}
	return fmt.Sprintf("%T", cause)
}
