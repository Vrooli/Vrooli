package access

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateSourceParity(t *testing.T) {
	h := Workspace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, path := range []string{"/api/v1/studio/projects", "/api/v1/studio/runs", "/api/v1/review/items", "/api/v1/jobs/facts", "/api/v1/prose/documents/get", "/vrooli.prose_studio.v1.prose.ProseStudioService/GetDocument"} {
		for _, method := range []string{"GET", "POST"} {
			for _, tc := range []struct {
				host, forward, site string
				want                int
			}{
				{"localhost", "", "same-origin", 204}, {"localhost", "203.0.113.3", "", 403}, {"external.example", "", "", 403}, {"localhost", "", "cross-site", 403},
			} {
				r := httptest.NewRequest(method, "http://"+tc.host+path, nil)
				r.RemoteAddr = "127.0.0.1:5678"
				if tc.forward != "" {
					r.Header.Set("X-Forwarded-For", tc.forward)
				}
				r.Header.Set("Sec-Fetch-Site", tc.site)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("%s %s %+v: got %d", method, path, tc, w.Code)
				}
			}
		}
	}
}
