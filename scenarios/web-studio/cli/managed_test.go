package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestManagedResumeAmendAndPin(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	root := t.TempDir()
	dir := filepath.Join(root, "planner")
	writeFile(t, filepath.Join(dir, "index.html"), "Presentation")
	writeFile(t, filepath.Join(dir, "versions", "v1", "index.html"), "One")
	writeFile(t, filepath.Join(dir, ".studio", "private"), "inputs")
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		calls = append(calls, r.Method+" "+body["label"])
		if len(calls) == 2 {
			http.Error(w, "retry", 500)
			return
		}
		if r.Method == "PATCH" && body["primaryLabel"] != "presentation" {
			t.Error(body)
		}
		fmt.Fprintf(w, `{"work":{"id":"planner"},"version":{"label":%q}}`, body["label"])
	}))
	defer server.Close()
	old := apiOverride
	defer func() { apiOverride = old }()
	apiOverride = server.URL
	if worksSync(root, nil, false, false) == nil {
		t.Fatal("expected partial failure")
	}
	if err := worksSync(root, nil, false, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".studio", "private"), "changed")
	if err := worksSync(root, nil, false, false); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(calls) != "[POST presentation POST v1 POST v1 PATCH ]" {
		t.Fatal(calls)
	}
	writeFile(t, filepath.Join(dir, "versions", "v1", "index.html"), "Updated")
	if err := worksSync(root, nil, false, false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 6 || calls[4] != "PUT " || calls[5] != "PUT " {
		t.Fatal(calls)
	}
}

func TestManagedMappings(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "Presentation")
	writeFile(t, filepath.Join(dir, "billing", "page.png"), "Proposal")
	c := workConfig{Versions: map[string]string{"billing-v2": "billing/page.png"}}
	plan, err := planFolder(dir, c)
	if err != nil || len(plan) != 2 || plan[1].Entry != "page.png" || plan[1].Media != "image" {
		t.Fatal(plan, err)
	}
	for _, rel := range []string{"../outside", "missing", "/tmp"} {
		c.Versions["billing-v2"] = rel
		if _, err = planFolder(dir, c); err == nil {
			t.Fatal(rel)
		}
	}
	writeFile(t, filepath.Join(dir, "work.json"), "{")
	if _, err = readWorkConfig(dir); err == nil {
		t.Fatal("invalid config ignored")
	}
}

func TestLegacyEntryRecovery(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	root := t.TempDir()
	dir := filepath.Join(root, "proposal")
	writeFile(t, filepath.Join(dir, "index.html"), "Menu")
	writeFile(t, filepath.Join(dir, "option.html"), "Other")
	hash, err := hashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	idx := &worksIndex{Works: map[string]worksIndexEntry{"proposal": {Hash: hash, WorkID: "design", Label: "v2"}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/versions/design--v2" {
			t.Error(r.Method, r.URL.Path)
		}
		fmt.Fprint(w, `{"version":{"entry":"index.html"}}`)
	}))
	defer server.Close()
	old := apiOverride
	defer func() { apiOverride = old }()
	apiOverride = server.URL
	row, err := syncOne(root, "proposal", idx, true)
	if err != nil || row["result"] != "unchanged" || idx.Works["proposal"].Entry != "" {
		t.Fatal(row, err)
	}
	writeFile(t, filepath.Join(dir, "work.json"), `{"entry":"option.html"}`)
	row, err = syncOne(root, "proposal", idx, true)
	if err != nil || row["result"] != "would-sync" {
		t.Fatal(row, err)
	}
}

func TestConcurrentSyncPublishesOnce(t *testing.T) {
	t.Log("[REQ:WS-P1-007]")
	root := t.TempDir()
	for _, id := range []string{"planner", "calendar"} {
		writeFile(t, filepath.Join(root, id, "index.html"), id)
	}
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		var in struct{ Title string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		fmt.Fprintf(w, `{"work":{"id":%q},"version":{"label":"v1"}}`, in.Title)
	}))
	defer server.Close()
	old := apiOverride
	defer func() { apiOverride = old }()
	apiOverride = server.URL
	var wg sync.WaitGroup
	for _, id := range []string{"planner", "calendar", "planner", "calendar"} {
		wg.Go(func() {
			if err := worksSync(root, []string{id}, false, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	idx, err := loadWorksIndex(root)
	if err != nil || len(idx.Works) != 2 || posts.Load() != 2 {
		t.Fatal(idx, err, posts.Load())
	}
}

func TestNumericSyncOrder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "Home")
	for _, label := range []string{"v10", "v2.10", "v2.1", "v2"} {
		writeFile(t, filepath.Join(dir, "versions", label, "index.html"), label)
	}
	plan, err := planFolder(dir, workConfig{})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, p := range plan {
		labels = append(labels, p.Label)
	}
	if fmt.Sprint(labels) != "[presentation v2 v2.1 v2.10 v10]" {
		t.Fatal(labels)
	}
}

func TestRepinAndInputsOnlySync(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "shop")
	writeFile(t, filepath.Join(dir, "index.html"), "Home")
	var writes []string
	var trace map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if err := json.NewEncoder(w).Encode(map[string]any{"version": map[string]any{"sourceHash": "hash", "trace": trace}}); err != nil {
				t.Error(err)
			}
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch r.Method {
		case "POST":
			writes = append(writes, "open-"+body["label"].(string))
		case "PATCH":
			writes = append(writes, "pin-"+body["primaryLabel"].(string))
		case "PUT":
			writes = append(writes, r.URL.Path)
			trace = body
		default:
			t.Error(r.Method)
		}
		fmt.Fprintf(w, `{"work":{"id":"shop"},"version":{"label":%q}}`, fmt.Sprint(body["label"]))
	}))
	defer server.Close()
	old := apiOverride
	defer func() { apiOverride = old }()
	apiOverride = server.URL
	idx := &worksIndex{Works: map[string]worksIndexEntry{}}
	check := func(label string, dry bool, want string) {
		t.Helper()
		writeFile(t, filepath.Join(dir, "work.json"), fmt.Sprintf(`{"label":%q}`, label))
		row, err := syncOne(root, "shop", idx, dry)
		if err != nil || row["result"] != want || row["label"] != label {
			t.Fatal(row, err)
		}
	}
	check("a", false, "synced")
	check("b", false, "synced")
	check("a", true, "would-sync")
	check("a", false, "synced")
	check("a", false, "unchanged")
	writeFile(t, filepath.Join(dir, ".studio", "inputs", "a.json"), `{"prompt":"new brief"}`)
	check("a", true, "would-sync")
	check("a", false, "synced")
	check("a", true, "unchanged")
	if fmt.Sprint(writes) != "[open-a pin-a open-b pin-b pin-a /api/v1/versions/shop--a/inputs]" {
		t.Fatal(writes)
	}
}

func TestRequestManifestDrift(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "design")
	writeFile(t, filepath.Join(dir, "index.html"), "Concept")
	writeFile(t, filepath.Join(dir, "work.json"), `{"workId":"studio","label":"v2","revises":"other"}`)
	path, err := inputPath(dir, "v2")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, `{"requestId":"design","requestWorkId":"studio","derivedFrom":"studio--v1"}`)
	if _, err := syncOne(root, "design", &worksIndex{}, true); err == nil || err.Error() != "work.json conflicts with composed request design" {
		t.Fatal(err)
	}
}
