// Package testutil provides isolated HTTP fixtures for API Library CLI tests.
package testutil

import (
	"net/http"
	"net/http/httptest"
)

type RoundTripFunc func(*http.Request) (*http.Response, error)

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// JSON provides a response with a readable body for either local or external calls.
func JSON(status int, body string) *http.Response {
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.WriteString(body)
	return w.Result()
}
