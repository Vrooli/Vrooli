//go:build integration

package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// This optional test contacts real public servers for protocol discovery.
// It uses a disposable Hub, no live account, and no tool inputs.
func TestPublicMCPDiscoveryLive(t *testing.T) {
	if os.Getenv("INTEGRATION_HUB_LIVE_PUBLIC_MCP") != "1" {
		t.Skip("set INTEGRATION_HUB_LIVE_PUBLIC_MCP=1 to contact the public MCP servers")
	}
	h, _ := testHub(t)
	h.now = time.Now
	checks := newMCPChecks(h)
	request := func(method, id string) []mcpcatalog.PublicHealth {
		t.Helper()
		payload := ""
		if id != "" {
			b, err := json.Marshal(map[string]string{"id": id})
			if err != nil {
				t.Fatal(err)
			}
			payload = string(b)
		}
		r := httptest.NewRequest(method, "/api/v1/integrations/mcp-checks", strings.NewReader(payload)).WithContext(humanContext("test-owner"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		checks.ServeHTTP(w, r)
		var rows []mcpcatalog.PublicHealth
		if method == "GET" {
			var snapshot mcpcatalog.PublicHealthSnapshot
			if json.Unmarshal(w.Body.Bytes(), &snapshot) != nil || snapshot.SchemaVersion != 1 || snapshot.Total != len(snapshot.Rows) {
				t.Fatal("invalid health snapshot")
			}
			rows = snapshot.Rows
		} else if json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatal("invalid check result")
		}
		if w.Code != 200 || len(rows) == 0 {
			t.Fatalf("check returned %d", w.Code)
		}
		return rows
	}
	before := request("GET", "")
	for _, row := range before {
		if row.State != "not_probed" {
			t.Fatal("expected empty test store")
		}
		request("POST", row.ID)
	}
	checks = newMCPChecks(h)
	after := request("GET", "")
	if len(after) != len(before) {
		t.Fatal("catalog changed during checks")
	}
	for _, row := range after {
		t.Logf("%s: %s", row.ID, row.State)
		if row.State != "protocol_ok" || row.CheckedAt == "" {
			t.Errorf("%s did not match the expected tool list", row.ID)
		}
	}
}
