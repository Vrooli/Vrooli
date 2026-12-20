package catalog

import (
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
)

func TestSourceCheck(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const good = `{"expected":1,"sources":[{"source":"https://example.org","status":"current","comparison":"matches","fetched_at":"2026-12-10","bundled":{"sha256":"` + hash + `","entries":1},"observed":{"sha256":"` + hash + `","entries":1}}]}`
	missingObserved := strings.Replace(good, `,"observed":{"sha256":"`+hash+`","entries":1}`, "", 1)
	missingBundleHash := strings.Replace(good, `"sha256":"`+hash+`"`, `"sha256":""`, 1)
	conflictingObserved := strings.Replace(good, `"sha256":"`+hash+`","entries":1`, `"sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","entries":1`, 1)
	entryCountMismatch := strings.Replace(good, `"observed":{"sha256":"`+hash+`","entries":1}`, `"observed":{"sha256":"`+hash+`","entries":2}`, 1)
	for _, response := range []string{good, missingObserved, missingBundleHash, conflictingObserved, entryCountMismatch, `{"sources":[]}`, strings.Replace(good, `"expected":1`, `"expected":2`, 1), strings.Replace(good, "matches", "changed", 1), strings.Replace(good, "current", "failed", 1), strings.Replace(good, "current", "disabled", 1)} {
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
