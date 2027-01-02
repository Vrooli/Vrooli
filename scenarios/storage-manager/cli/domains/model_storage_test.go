package domains

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelStorageViews(t *testing.T) {
	const report = `{
		"observed_at":"2026-11-27T04:00:00Z",
		"coverage":{"status":"partial","scope":"known model roots"},
		"allocated_bytes":2147483648,
		"roots":[
			{"id":"managed/weights","owner":"managed","entry":"weights","status":"measured","policy":"automatic","allocated_bytes":2147483648},
			{"owner":"local","entry":"orphan","status":"partial","policy":"uncovered","policy_reason":"no declared owner"}
		],
		"comparison":{"status":"observed","prior_observed_at":"2026-11-26T04:00:00Z",
			"roots":[{"root_id":"managed/weights","allocated_delta_bytes":1073741824}]},
		"receipts":[{"outcome":"evicted"}]
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/storage/models" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, report)
	}))
	defer server.Close()
	var out bytes.Buffer
	command := modelStorageCommand(server.Client(), server.URL, &out)
	if err := command(nil); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, "known model roots") || !strings.Contains(text, "2.00 GiB") ||
		!strings.Contains(text, "managed / weights") || !strings.Contains(text, "uncovered") || !strings.Contains(text, "+1.00 GiB") {
		t.Fatalf("incomplete text projection: %s", text)
	}
	out.Reset()
	if err := command([]string{"--gaps"}); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); strings.Contains(text, "managed / weights") || !strings.Contains(text, "local / orphan") {
		t.Fatalf("gap filter returned the wrong rows: %s", text)
	}
	out.Reset()
	if err := command([]string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != report {
		t.Fatal("JSON omitted source evidence")
	}
}
