package library

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

// Every advertised method and path must reach the real owner gate before
// it tries to read a library or a blob. Empty dependencies are deliberate.
func TestLibraryEndpointsReachTheOwnerGate(t *testing.T) {
	h := NewHandler(nil, nil, nil, nil)
	params := regexp.MustCompile(`\{[^}]+\}`)
	for _, endpoint := range Endpoints {
		t.Run(endpoint.ID, func(t *testing.T) {
			path := params.ReplaceAllString(endpoint.Path, "1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(endpoint.Method, path, nil))
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Errorf("%s %s reached HTTP %d before authentication", endpoint.Method, path, w.Code)
			}
		})
	}
}
