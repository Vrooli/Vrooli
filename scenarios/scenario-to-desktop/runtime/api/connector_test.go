package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type connectorFixture struct {
	*mockRuntime
	starts int
}

func (f *connectorFixture) ConnectorPort(start bool) (int, error) {
	if start {
		f.starts++
	}
	return 21242, nil
}
func TestConnectorRequiresAuthenticatedExplicitActivation(t *testing.T) {
	rt := &connectorFixture{mockRuntime: &mockRuntime{}}
	h := testHandler(rt, "fixture")
	for _, tc := range []struct {
		method, path, token string
		code, starts        int
	}{
		{"POST", "/managed-connector", "", 401, 0},
		{"GET", "/managed-connector", "fixture", 200, 0},
		{"POST", "/managed-connector?port=123", "fixture", 400, 0},
		{"POST", "/managed-connector", "fixture", 200, 1},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || rt.starts != tc.starts {
			t.Fatalf("%s: status %d starts %d", tc.path, w.Code, rt.starts)
		}
		if w.Code == http.StatusOK && w.Header().Get("Cache-Control") != "no-store" {
			t.Error("cached port")
		}
	}
}
