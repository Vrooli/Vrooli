package catalog

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTempoService(t *testing.T) {
	for _, tc := range []struct{ direct, reload, body, want string }{
		{"registered", "disabled", `{"service":"treasury-api","readiness":true}`, "registered"},
		{"disabled", "registered", `{"service":"treasury-api","readiness":true}`, "disabled"},
		{"", "", "{}", "unknown"},
		{"registered", "registered", `{"service":"treasury-api","readiness":false}`, "unknown"},
		{"registered", "registered", `{"service":"other","readiness":true}`, "unknown"},
		{"registered", "untrusted", `{"service":"treasury-api","readiness":true}`, "unknown"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RequestURI() != "/health" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected health request")
			}
			w.Header().Set("Vrooli-Rail-Tempo-Mpp", tc.direct)
			w.Header().Set("Vrooli-Rail-Openrouter-Tempo", tc.reload)
			w.Write([]byte(tc.body))
		}))
		got := readTempoService(t.Context(), srv.URL)
		srv.Close()
		if got.Direct != tc.want || (got.Next == "") != (tc.want == "registered") {
			t.Fatal(got)
		}
	}
}
