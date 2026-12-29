package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type appFixture struct {
	*mockRuntime
	calls []string
}

func (f *appFixture) InstalledApp(ctx context.Context, action string, req AppRequest) (AppStatus, error) {
	f.calls = append(f.calls, action+" "+req.App)
	if req.App == "broken" {
		return AppStatus{}, errors.New("private failure path")
	}
	return AppStatus{Running: true, Port: 17213, Instance: "launch-marker"}, nil
}

func TestInstalledAppRequests(t *testing.T) {
	const req = `{"app":"wellbeing"}`
	for _, tc := range []struct {
		name, method, url, body string
		code                    int
	}{
		{"missing authority", "POST", "/apps/start", req, 401},
		{"browser", "POST", "/apps/stop", req, 400},
		{"fetch", "POST", "/apps/window", req, 400},
		{"status query", "GET", "/apps/status", req, 405},
		{"arbitrary action", "POST", "/apps/run", req, 400},
		{"query", "POST", "/apps/start?url=/", req, 400},
		{"relative", "POST", "/apps/start", `{"app":"wellbeing","path":"../../api"}`, 400},
		{"unscoped", "POST", "/apps/start", `{"app":"../wellbeing"}`, 400},
		{"arguments", "POST", "/apps/start", `{"app":"wellbeing","args":[]}`, 400},
		{"instance to start", "POST", "/apps/start", `{"app":"wellbeing","instance":"stale"}`, 400},
		{"path to stop", "POST", "/apps/stop", `{"app":"wellbeing","path":"/tmp"}`, 400},
		{"multiple", "POST", "/apps/start", req + req, 400},
		{"oversized", "POST", "/apps/start", req + strings.Repeat(" ", 16<<10), 400},
		{"start", "POST", "/apps/start", req, 200},
		{"status", "POST", "/apps/status", req, 200},
		{"window", "POST", "/apps/window", req, 200},
		{"stop", "POST", "/apps/stop", req, 200},
		{"refused", "POST", "/apps/start", `{"app":"broken"}`, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &appFixture{mockRuntime: &mockRuntime{}}
			h := testHandler(f, "fixture")
			r := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			if tc.code != 401 {
				r.Header.Set("Authorization", "Bearer fixture")
			}
			r.Header.Set("Content-Type", "application/json")
			if tc.name == "browser" {
				r.Header.Set("Origin", "null")
			}
			if tc.name == "fetch" {
				r.Header.Set("Sec-Fetch-Site", "same-origin")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.code || (len(f.calls) > 0) != (tc.code == 200 || tc.code == 409) {
				t.Fatalf("code %d, calls %v, body %s", w.Code, f.calls, w.Body.String())
			}
			if w.Code == http.StatusOK && (w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "launch-marker") != (tc.name == "window")) {
				t.Fatal("unexpected authority or cache policy")
			}
			if strings.Contains(w.Body.String(), "private failure path") {
				t.Fatal("exposed underlying error")
			}
		})
	}
}
