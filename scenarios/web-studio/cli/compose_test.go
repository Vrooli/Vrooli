package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeAndSyncEvidence(t *testing.T) {
	t.Log("[REQ:WS-P0-006] [REQ:WS-P1-001] [REQ:WS-P2-005]")
	root := t.TempDir()
	file := filepath.Join(root, "brief.txt")
	if err := os.WriteFile(file, []byte("Keep the navigation"), 0o600); err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/api/v1/works/studio/brief?label=v1":
			if err := json.NewEncoder(w).Encode(map[string]string{"notes": "retain feedback"}); err != nil {
				t.Error(err)
			}
		case "/api/v1/versions/studio--v2":
			if err := json.NewEncoder(w).Encode(map[string]any{"version": map[string]any{"sourceHash": "hash", "trace": saved}}); err != nil {
				t.Error(err)
			}
		case "/api/v1/versions/studio--v2/inputs":
			writes++
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			if err := json.NewEncoder(w).Encode(map[string]bool{"saved": true}); err != nil {
				t.Error(err)
			}
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	old := apiOverride
	defer func() { apiOverride = old }()
	if err := composeInputs([]string{root, "v2", "--brief", file, "--from", "studio--v1", "--api-url", srv.URL, "--skills", "typography, polish"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if changed, err := syncInputs(root, "studio", "v2", false); err != nil || changed != (i == 0) {
			t.Fatal(err)
		}
	}
	prompt, _ := saved["prompt"].(string)
	if writes != 1 || saved["sourceHash"] != "hash" || !strings.Contains(prompt, "retain feedback") || !strings.Contains(prompt, "Keep the navigation") || !strings.Contains(prompt, "typography, polish") {
		t.Fatal(writes, saved)
	}
	if _, err := inputPath(root, "../other"); err == nil {
		t.Fatal("label escaped folder")
	}
}

func TestPageHistoryFromBrief(t *testing.T) {
	t.Log("[REQ:WS-P2-005]")
	trace := map[string]any{"kind": "generation", "derivedFrom": "shop--cart-a"}
	if revisionParent(trace, "shop", "cart-b") != "cart-a" || revisionParent(trace, "shop", "cart-a") != "" || revisionParent(trace, "another", "cart-b") != "" {
		t.Fatal("unexpected revision lineage")
	}
}
