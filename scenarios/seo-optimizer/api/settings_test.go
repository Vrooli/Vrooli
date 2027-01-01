package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// [REQ:SEO-CONTROLS]
func TestSettingsValidateBeforeAccessingStorage(t *testing.T) {
	original := workspaceAccessPolicy
	defer func() { workspaceAccessPolicy = original }()
	var err error
	workspaceAccessPolicy, err = accessPolicy(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, origin, body string
		code                 int
	}{
		{"PUT", "http://attacker.test", "{}", 403},
		{"PUT", "", "{}", 400},
		{"PUT", "", `{"policy":{},"account":{}}`, 400},
		{"PUT", "", `{"account":{"name":"Example","role":"admin"}}`, 400},
		{"PUT", "", `{"account":{"name":"Example"}} {}`, 400},
		{"POST", "", "", 400},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(test.method, "http://localhost/api/v1/settings?check=http://example.test", strings.NewReader(test.body))
		r.RemoteAddr = "127.0.0.1:54321"
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		settingsHandler(nil)(w, r)
		if w.Code != test.code {
			t.Errorf("%s: got %d, want %d (%s)", test.body, w.Code, test.code, w.Body.String())
		}
	}
}

func TestSettingsHealthNoRedirectAndNoProjectData(t *testing.T) {
	status := 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/health" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request")
		}
		w.Header().Set("Location", "/other")
		w.WriteHeader(status)
	}))
	defer server.Close()
	if !settingsHealth(t.Context(), server.URL) {
		t.Fatal("missed healthy peer")
	}
	status = 302
	if settingsHealth(t.Context(), server.URL) {
		t.Fatal("accepted redirect")
	}
}
