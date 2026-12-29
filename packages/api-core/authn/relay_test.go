package authn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRelayForwardsOnlyTheCallersOwnAuthority(t *testing.T) {
	type seen struct{ session, agent, cookie, body string }
	var got *seen
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = &seen{r.Header.Get("X-Vrooli-Local-Session"), r.Header.Get("X-Agent-Identity-Token"), r.Header.Get("Cookie"), string(body)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"aborted"}`))
	}))
	defer target.Close()

	const read, write, free = "/x.Tasks/List", "/x.Tasks/Delete", "/x.Tasks/Plan"
	relay := &Relay{
		Auth:    Config{Providers: []Provider{NewPersonalLocalProviderWithSessionToken("secret")}},
		Routes:  []RelayRoute{{Target: "x", Procedure: read, Capability: "x:read", Look: true}, {Target: "x", Procedure: write, Capability: "x:write"}, {Target: "x", Procedure: free, Capability: "x:write", Free: true}},
		Resolve: func(context.Context, string) (string, error) { return target.URL, nil },
	}
	relay.MayLook = func(r *http.Request) error {
		if r.Header.Get("X-Outside") != "" {
			return errors.New("not here")
		}
		return nil
	}
	relay.MayChange = relay.MayLook
	for _, tc := range []struct {
		name, path string
		header     map[string]string
		reaches    bool
		session    string
		status     int
	}{
		{"signed-in change", write, map[string]string{"X-Vrooli-Local-Session": "secret"}, true, "secret", http.StatusConflict},
		{"change without proof", write, nil, false, "", http.StatusUnauthorized},
		{"change with a wrong proof", write, map[string]string{"X-Vrooli-Local-Session": "guess"}, false, "", http.StatusUnauthorized},
		{"look without proof", read, map[string]string{"Cookie": "a=b"}, true, "", http.StatusConflict},
		{"look with proof", read, map[string]string{"X-Vrooli-Local-Session": "secret"}, true, "secret", http.StatusConflict},
		{"look this app does not allow", read, map[string]string{"X-Outside": "1"}, false, "", http.StatusUnauthorized},
		{"such a look with a proof the other app takes", read, map[string]string{"X-Outside": "1", "X-Vrooli-Local-Session": "secret"}, false, "", http.StatusUnauthorized},
		{"agent", read, map[string]string{"X-Agent-Identity-Token": "a"}, false, "", http.StatusUnauthorized},
		{"free change without proof", free, map[string]string{"Cookie": "a=b"}, true, "", http.StatusConflict},
		{"free change, signed in", free, map[string]string{"X-Vrooli-Local-Session": "secret"}, true, "secret", http.StatusConflict},
		{"free change this app does not allow", free, map[string]string{"X-Outside": "1"}, false, "", http.StatusUnauthorized},
		{"free change by an agent", free, map[string]string{"X-Agent-Identity-Token": "a"}, false, "", http.StatusUnauthorized},
		{"an agent's operation", free, map[string]string{"X-Agent-Operation-Token": "a"}, false, "", http.StatusUnauthorized},
		{"unlisted procedure", "/x.Tasks/Drop", map[string]string{"X-Vrooli-Local-Session": "secret"}, false, "", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got = nil
			r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"a":1}`))
			r.RemoteAddr = "127.0.0.1:9"
			r.Header.Set("Content-Type", "application/json")
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			relay.ServeHTTP(w, r)
			if (got != nil) != tc.reaches || w.Code != tc.status {
				t.Fatalf("reached=%v status=%d body=%s", got != nil, w.Code, w.Body)
			}
			if got != nil && (got.session != tc.session || got.cookie != "" || got.agent != "" || got.body != `{"a":1}`) {
				t.Fatalf("forwarded %+v", got)
			}
		})
	}
}

func TestRelayKeepsAProgramsOwnErrorFromThePage(t *testing.T) {
	relay := &Relay{
		Auth:    Config{Providers: []Provider{NewPersonalLocalProviderWithSessionToken("secret")}},
		Routes:  []RelayRoute{{Target: "x", Procedure: "/x.Tasks/List", Capability: "x:read"}},
		Resolve: func(context.Context, string) (string, error) { return "", errors.New("exec: not found in $PATH") },
	}
	r := httptest.NewRequest(http.MethodPost, "/x.Tasks/List", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "127.0.0.1:9"
	r.Header.Set("X-Vrooli-Local-Session", "secret")
	w := httptest.NewRecorder()
	relay.ServeHTTP(w, r)
	if body := w.Body.String(); w.Code != http.StatusServiceUnavailable || strings.Contains(body, "PATH") || !strings.Contains(body, "x is not running") {
		t.Fatalf("%d %s", w.Code, body)
	}
}
