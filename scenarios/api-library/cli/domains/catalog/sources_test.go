package catalog

import (
	"github.com/vrooli/cli-core/cliapptest"
	"net/http"
	"strings"
	"testing"
)

func TestSourceCheck(t *testing.T) {
	const good = `{"expected":1,"sources":[{"source":"https://example.org","status":"current","comparison":"matches","fetched_at":"2026-12-10"}]}`
	for _, response := range []string{good, `{"sources":[]}`, strings.Replace(good, "1,", "2,", 1), strings.Replace(good, "matches", "changed", 1), strings.Replace(good, "current", "failed", 1), strings.Replace(good, "current", "disabled", 1)} {
		app := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/integration-sources" {
				t.Error(r.URL)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(response))
		}))
		var out strings.Builder
		err := sources(app, []string{"--check", "--json"}, &out)
		if (err == nil) != (response == good) || strings.TrimSpace(out.String()) != response {
			t.Fatal(out.String(), err)
		}
	}
}
