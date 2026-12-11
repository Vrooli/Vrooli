package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func dispatchTestRequest(t *testing.T, ts *TestServer, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	ts.router.ServeHTTP(response, req)
	return response
}
