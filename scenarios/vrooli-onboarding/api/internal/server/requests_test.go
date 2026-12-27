package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newJSONRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func recordRequest(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func doPost(t *testing.T, srv *Server, path, body string) *httptest.ResponseRecorder {
	return fakecomputer.Do(t, srv, http.MethodPost, path, body)
}

func doGet(t *testing.T, srv *Server, path string) *httptest.ResponseRecorder {
	return fakecomputer.Do(t, srv, http.MethodGet, path, "")
}

func requireStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, want, w.Body.String())
	}
}

func decodeJSON(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatal(err)
	}
}
