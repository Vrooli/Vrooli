package main

import (
	"net/http"

	"github.com/vrooli/api-core/apihttp"
)

// HTTPResponse provides consistent response handling for legacy HTTP handlers.
// This reduces cognitive load by centralizing JSON encoding and status decisions.
type HTTPResponse struct {
	w http.ResponseWriter
}

// NewResponse creates an HTTPResponse for a legacy HTTP handler's writer.
func NewResponse(w http.ResponseWriter) *HTTPResponse {
	return &HTTPResponse{w: w}
}

// JSON writes a JSON response with the given status code.
// Use this for all successful responses.
func (r *HTTPResponse) JSON(status int, data interface{}) {
	if err := apihttp.WriteJSONResponse(r.w, status, data); err != nil {
		apihttp.ReportAPIResponseWriteFailure(nil, r.w, apihttp.APIResponseWriteFailure{
			Operation: "git-control-tower.http_response",
			Status:    status,
			Cause:     err,
		})
	}
}

// OK writes a 200 OK JSON response.
func (r *HTTPResponse) OK(data interface{}) {
	r.JSON(http.StatusOK, data)
}

// Error writes a JSON error response with the given status code and message.
func (r *HTTPResponse) Error(status int, message string) {
	r.JSON(status, errorResponse{Error: message})
}

// BadRequest writes a 400 Bad Request error response.
func (r *HTTPResponse) BadRequest(message string) {
	r.Error(http.StatusBadRequest, message)
}

// InternalError writes a 500 Internal Server Error response.
func (r *HTTPResponse) InternalError(message string) {
	r.Error(http.StatusInternalServerError, message)
}

// NotFound writes a 404 Not Found error response.
func (r *HTTPResponse) NotFound(message string) {
	r.Error(http.StatusNotFound, message)
}

// PayloadTooLarge writes a 413 Payload Too Large error response.
func (r *HTTPResponse) PayloadTooLarge(message string) {
	r.Error(http.StatusRequestEntityTooLarge, message)
}

// UnsupportedMediaType writes a 415 Unsupported Media Type error response.
func (r *HTTPResponse) UnsupportedMediaType(message string) {
	r.Error(http.StatusUnsupportedMediaType, message)
}

// ServiceUnavailable writes a 503 Service Unavailable response.
func (r *HTTPResponse) ServiceUnavailable(data interface{}) {
	r.JSON(http.StatusServiceUnavailable, data)
}

// UnprocessableEntity writes a 422 Unprocessable Entity response.
func (r *HTTPResponse) UnprocessableEntity(data interface{}) {
	r.JSON(http.StatusUnprocessableEntity, data)
}
