package main

import "net/http"

// writeTargetProxyError keeps the browser and device proxy error contract
// consistent: catalog status/category/recovery, a safe response message, and a
// request-correlated failure log entry.
func writeTargetProxyError(w http.ResponseWriter, r *http.Request, operation, code, message string) {
	writeRequestCatalogError(w, r, operation, code, message)
}

func writeTargetProxyFailure(w http.ResponseWriter, r *http.Request, operation, code, message string, cause error) {
	writeRequestCatalogFailure(w, r, operation, code, message, cause)
}

func targetProviderError(status int) (code, message string) {
	switch status {
	case http.StatusBadRequest:
		return "invalid_argument", "The target service rejected the request"
	case http.StatusForbidden:
		return "permission_denied", "The target service denied the request"
	case http.StatusNotFound:
		return "target_not_found", "The requested target was not found"
	case http.StatusConflict:
		return "target_state_conflict", "The target is not in a state that allows this action"
	case http.StatusLocked:
		return "private_content", "Finish this private step in Chrome, then return here"
	case http.StatusServiceUnavailable:
		return "dependency_unavailable", "The target service is temporarily unavailable"
	default:
		return "target_provider_failed", "The target service could not complete the request"
	}
}
