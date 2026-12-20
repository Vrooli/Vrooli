package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// [REQ:VT-REQ-001] [REQ:VT-REQ-002] [REQ:VT-REQ-003] [REQ:VT-REQ-004]
// [REQ:VT-REQ-005] [REQ:VT-REQ-006] [REQ:VT-REQ-007]
// A complete campaign lifecycle exercises the real routes and local storage.
// Every write, sync and delete is scoped to this test's disposable workspace.
func TestCampaignFirstVisitJourney(t *testing.T) {
	initTestStorageRoot(t, t.TempDir())
	project := t.TempDir()
	addFile := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(project, name), []byte("package example\n// "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	addFile("first.go")
	router := newRouter()
	request := func(method, path string, input any, status int, result any) {
		t.Helper()
		var body bytes.Buffer
		if input != nil {
			if err := json.NewEncoder(&body).Encode(input); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "/api/v1/campaigns"+path, &body)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, res.Code, status, res.Body.String())
		}
		if result != nil {
			if err := json.NewDecoder(res.Body).Decode(result); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
		}
	}

	var created, fetched Campaign
	// This project lives under a temporary root, which production defaults exclude.
	request("POST", "", CreateCampaignRequest{
		Name: "new-user", FromAgent: "journey",
		Patterns: []string{"*.go"}, Location: &project,
		ExcludePatterns: []string{"**/.git/**"},
	}, http.StatusCreated, &created)
	path := "/" + created.ID.String()
	request("GET", path, nil, http.StatusOK, &fetched)
	if fetched.ID != created.ID || fetched.Name != "new-user" || len(fetched.TrackedFiles) != 1 {
		t.Fatalf("campaign creation did not persist the discovered file: %#v", fetched)
	}
	addFile("second.go")
	var sync SyncResult
	request("POST", path+"/structure/sync", StructureSyncRequest{Patterns: []string{"*.go"}}, http.StatusOK, &sync)
	if sync.Added != 1 || sync.Total != 2 {
		t.Fatalf("unexpected sync result: %#v", sync)
	}

	first := func(order string) TrackedFile {
		t.Helper()
		var response struct {
			Files []TrackedFile `json:"files"`
		}
		request("GET", path+"/prioritize/"+order+"?limit=1", nil, http.StatusOK, &response)
		if len(response.Files) != 1 || response.Files[0].FilePath == "" {
			t.Fatalf("%s returned %#v", order, response.Files)
		}
		return response.Files[0]
	}
	visited := first("least-visited")
	request("POST", path+"/visit", map[string]any{"files": []string{visited.FilePath}, "context": "first-visit", "agent": "new-user"}, http.StatusOK, nil)
	for _, order := range []string{"least-visited", "most-stale"} {
		if next := first(order); next.FilePath == visited.FilePath || next.VisitCount != 0 {
			t.Fatalf("%s did not prioritize the unvisited file after visiting %s: %#v", order, visited.FilePath, next)
		}
	}
	var coverage struct {
		Total   int     `json:"total_files"`
		Visited int     `json:"visited_files"`
		Percent float64 `json:"coverage_percentage"`
	}
	request("GET", path+"/coverage", nil, http.StatusOK, &coverage)
	if coverage.Total != 2 || coverage.Visited != 1 || coverage.Percent != 50 {
		t.Fatalf("coverage after the first visit: %#v", coverage)
	}
	request("DELETE", path, nil, http.StatusOK, nil)
	request("GET", path, nil, http.StatusNotFound, nil)
}
