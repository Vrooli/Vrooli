package devrouting_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/devrouting"
)

func TestControlPlaneAndTestModeStayLocal(t *testing.T) {
	called := false
	mux := devrouting.LocalMux{ServeMux: http.NewServeMux()}
	mux.Handle("/dev/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name       string
		remoteAddr string
		host       string
		headers    map[string]string
		want       int
	}{
		{"direct local", "127.0.0.1:4000", "127.0.0.1:8080", nil, http.StatusOK},
		{"remote peer", "203.0.113.5:4000", "127.0.0.1:8080", nil, http.StatusNotFound},
		{"direct nonlocal host", "127.0.0.1:4000", "nooch.example.com", nil, http.StatusNotFound},
		{"forwarded through proxy", "127.0.0.1:4000", "127.0.0.1:8080", map[string]string{"X-Forwarded-For": "203.0.113.5", "X-Forwarded-Host": "nooch.example.com"}, http.StatusNotFound},
		{"loopback proxy headers", "127.0.0.1:4000", "127.0.0.1:8080", map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "localhost:20002"}, http.StatusNotFound},
		{"local browser origin", "127.0.0.1:4000", "127.0.0.1:8080", map[string]string{"Origin": "http://localhost:20002"}, http.StatusNotFound},
		{"local browser fetch metadata", "127.0.0.1:4000", "127.0.0.1:8080", map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(http.MethodPost, "/dev/route", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.want || called != (tc.want == http.StatusOK) {
				t.Fatalf("status=%d called=%t want=%d", rec.Code, called, tc.want)
			}
		})
	}

	t.Run("test mode markers", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			remoteAddr string
			target     string
			headers    map[string]string
			want       int
		}{
			{"local marked", "127.0.0.1:4000", "/api", map[string]string{apihttp.TestModeHeader: "1"}, http.StatusNoContent},
			{"remote marked", "127.0.0.1:4000", "/api", map[string]string{apihttp.TestModeHeader: "1", "X-Forwarded-For": "203.0.113.5"}, http.StatusForbidden},
			{"remote query marked", "127.0.0.1:4000", "/api?" + apihttp.TestModeWebSocketQuery + "=1", map[string]string{"X-Forwarded-Host": "nooch.example.com"}, http.StatusForbidden},
			{"remote unmarked", "127.0.0.1:4000", "/api", map[string]string{"X-Forwarded-For": "203.0.113.5"}, http.StatusNoContent},
			{"local browser marked", "127.0.0.1:4000", "/api", map[string]string{apihttp.TestModeHeader: "1", "Origin": "http://localhost:20002"}, http.StatusForbidden},
			{"local UI consuming lease", "127.0.0.1:4000", "/api", map[string]string{
				apihttp.TestModeHeader: "1", apihttp.TestLeaseHeader: "synthetic",
				"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "localhost:20002",
				"Origin": "http://localhost:20002", "Sec-Fetch-Site": "same-origin",
			}, http.StatusNoContent},
		} {
			t.Run(tc.name, func(t *testing.T) {
				hit := false
				handler := devrouting.LocalTestMode(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					hit = true
					w.WriteHeader(http.StatusNoContent)
				}))
				req := httptest.NewRequest(http.MethodPost, tc.target, strings.NewReader(""))
				req.RemoteAddr = tc.remoteAddr
				req.Host = "127.0.0.1:8080"
				for key, value := range tc.headers {
					req.Header.Set(key, value)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != tc.want || hit != (tc.want == http.StatusNoContent) {
					t.Fatalf("status=%d hit=%t want=%d", rec.Code, hit, tc.want)
				}
			})
		}
	})
}
