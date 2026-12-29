package shops

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebsiteBuildOnlyComparesMatchingReadyLocalServices(t *testing.T) {
	const app = "landing-page-business-suite"
	build := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, api, service string
		ready              bool
		want               string
	}{
		{"match", build, app + "-api", true, build},
		{"wrong service", build, "other-api", true, ""},
		{"partial build", strings.Repeat("b", 64), app + "-api", true, ""},
		{"not ready", build, app + "-api", false, ""},
		{"invalid", "latest", app + "-api", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := func(name, hash string, ready bool) int {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/health" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
						t.Errorf("unexpected probe %s", r.URL)
					}
					_, _ = fmt.Fprintf(w, `{"service":%q,"build_identity":"sha256:%s","readiness":%t}`, name, hash, ready)
				}))
				t.Cleanup(srv.Close)
				return srv.Listener.Addr().(*net.TCPAddr).Port
			}
			ports := map[string]int{"UI_PORT": service(app+"-ui", build, true), "API_PORT": service(tc.service, tc.api, tc.ready)}
			got := localWebsiteBuild(t.Context(), func(_ context.Context, slug, key string) (int, error) {
				if slug != app {
					t.Errorf("wrong owner %s", slug)
				}
				return ports[key], nil
			})
			if got != tc.want {
				t.Errorf("build %q want %q", got, tc.want)
			}
		})
	}
}
