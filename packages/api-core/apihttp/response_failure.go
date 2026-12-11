package apihttp

import (
	"log"
	"net/http"
)

// APIResponseWriteFailure describes an API response that could not be fully
// encoded or delivered. Cause messages are never logged; only their type is.
type APIResponseWriteFailure struct {
	Operation string
	RequestID string
	Status    int
	Cause     error
}

// APIResponseWriteFailureReporter lets an outer HTTP observer provide route
// metadata and suppress duplicate reports when it already saw the failed write.
type APIResponseWriteFailureReporter interface {
	ReportAPIResponseWriteFailure(APIResponseWriteFailure) bool
}

// ReportAPIResponseWriteFailure prefers request-scoped metadata from the
// response observer, then falls back to the supplied fields.
func ReportAPIResponseWriteFailure(logger PrintfLogger, w http.ResponseWriter, failure APIResponseWriteFailure) {
	if reporter, ok := w.(APIResponseWriteFailureReporter); ok && reporter.ReportAPIResponseWriteFailure(failure) {
		return
	}
	LogAPIResponseWriteFailure(logger, failure)
}

// LogAPIResponseWriteFailure writes the shared, privacy-safe HTTP response
// failure record. It is separate from api_failure because a response write can
// fail after the underlying action has already succeeded.
func LogAPIResponseWriteFailure(logger PrintfLogger, failure APIResponseWriteFailure) {
	if logger == nil {
		logger = log.Default()
	}
	operation := safeFailureOperation(failure.Operation)
	if operation == "" {
		operation = "api.unclassified"
	}
	logger.Printf("api_response_write_failed operation=%q request_id=%q status=%d transport=%q cause_type=%q",
		operation, safeFailureToken(failure.RequestID, maxFailureTokenLength), failure.Status, FailureTransportHTTP, safeCauseType(failure.Cause))
}
