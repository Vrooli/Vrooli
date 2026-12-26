package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/devrouting"
)

func TestLeasedSignalInventory(t *testing.T) {
	handler := signalInventory(devrouting.Workspace{DataDir: t.TempDir()})
	for _, path := range []string{"/api/v1/agent/scenarios/tidiness-manager", "/api/v1/agent/scenarios/not-in-corpus", "/api/v1/scan/light"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if path != "/api/v1/agent/scenarios/tidiness-manager" {
			if w.Code != 404 {
				t.Fatal("unapproved route available")
			}
			continue
		}
		var result struct {
			Files []inventoryFile `json:"files"`
		}
		if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		lengths := map[int]bool{}
		for _, f := range result.Files {
			if f.Path == "" || f.Lines <= 0 || f.TotalIssues != 0 {
				t.Fatalf("invalid inventory: %+v", f)
			}
			lengths[f.Lines] = true
		}
		if len(lengths) < 2 {
			t.Fatal("at least two line counts are needed to exercise sorting")
		}
	}
}
