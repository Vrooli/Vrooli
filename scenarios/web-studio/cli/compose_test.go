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
	if err := os.WriteFile(file, []byte(`[{"kind":"skill","resourceId":"typography","revision":"v1"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := confirmInputs([]string{root, "v2", "--uses", file, "--model", "provider/designer", "--execution", "run-23"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if changed, err := syncInputs(root, "studio", "v2", false); err != nil || changed != (i == 0) {
			t.Fatal(err)
		}
	}
	if saved["model"] != "provider/designer" || saved["executionId"] != "run-23" {
		t.Fatal(saved)
	}
	uses := saved["resourceUses"].([]any)
	if len(uses) != 1 || uses[0].(map[string]any)["confirmed"] != true || saved["skills"] != nil {
		t.Fatal(saved)
	}
	prompt, _ := saved["prompt"].(string)
	for _, required := range []string{"including a new feature", "capture the current screen", "real components and styles", "Compare before and after", "ordinary path without the feature", "standalone work"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("composed design brief dropped %q", required)
		}
	}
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

func TestDecisionInputs(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	dir := t.TempDir()
	file := filepath.Join(dir, "inputs.json")
	field := `{"id":"new","label":"Scale","group":"Layout","value":[false,null,{"n":9007199254740993}],"origin":"user","source":"spec","guidance":"Keep scale"}`
	doc := `{"version":1,"fields":[` + field + `]}`
	if err := os.WriteFile(file, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{dir, "new", "--brief", file, "--decisions", file}
	for mode, want := range map[string]string{"online": "primary online exemplars", "local": "Do not access online sources", "off": "Skip research"} {
		call := args
		if mode != "online" {
			call = append(call, "--research", mode)
		}
		if err := composeInputs(call); err != nil {
			t.Fatal(err)
		}
		trace, err := readInputs(dir, "new")
		if err != nil {
			t.Fatal(err)
		}
		prompt, _ := trace["prompt"].(string)
		if trace["research"] != mode || !strings.Contains(prompt, want) || !strings.Contains(prompt, "Layout / Scale (user, spec): [false,null,") || !strings.Contains(prompt, "\n  Keep scale") {
			t.Fatal(prompt)
		}
		raw, err := json.Marshal(trace["designDecisions"])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "9007199254740993") {
			t.Fatal(string(raw))
		}
	}
	if err := composeInputs(append(args, "--research", "invalid")); err == nil {
		t.Fatal("accepted invalid mode")
	}
	for _, bad := range []string{`{"version":2,"fields":[]}`, `{"version":1,"fields":[{}]}`, `{"version":1,"fields":[` + field + "," + field + `]}`} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err := composeInputs(args); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestComposeHonorsEmbeddedResearchPolicy(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "request.json")
	if err := os.WriteFile(file, []byte(`{"version":1,"research":"local","fields":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{dir, "local", "--brief", file, "--decisions", file}
	if err := composeInputs(args); err != nil {
		t.Fatal(err)
	}
	trace, err := readInputs(dir, "local")
	if err != nil || trace["research"] != "local" || strings.Contains(trace["prompt"].(string), "primary online exemplars") {
		t.Fatal("local policy ignored", err)
	}
	if composeInputs(append(args, "--research", "online")) == nil {
		t.Fatal("conflicting policy accepted")
	}
}

func TestMotionSelection(t *testing.T) {
	dir := t.TempDir()
	brief := filepath.Join(dir, "brief")
	if err := os.WriteFile(brief, []byte("Revise trail selection"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{dir, "draft", "--brief", brief}
	for _, mode := range []string{"auto", "still", "quiet", "expressive", "immersive"} {
		call := args
		if mode != "auto" {
			call = append(call, "--motion", mode)
		}
		if err := composeInputs(call); err != nil {
			t.Fatal(err)
		}
		trace, err := readInputs(dir, "draft")
		if err != nil || trace["motion"] != mode || !strings.Contains(trace["prompt"].(string), "legacy screens") || !strings.Contains(trace["prompt"].(string), "reduced motion") {
			t.Fatalf("bad motion trace %v %v", mode, err)
		}
		if !strings.Contains(trace["prompt"].(string), "judge the surrounding interface separately") {
			t.Fatal("the preview must not stand in for a review of its host interface")
		}
	}
	doc := []byte(`{"fields":[{"id":"motionPolicy","value":{"id":"quiet"}}]}`)
	if mode, _, err := motionInstruction("", doc); err != nil || mode != "quiet" {
		t.Fatal(mode, err)
	}
	if _, _, err := motionInstruction("still", doc); err == nil {
		t.Fatal("conflicting modes accepted")
	}
	if _, _, err := motionInstruction("wrong", nil); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestAmbitionSelection(t *testing.T) {
	dir := t.TempDir()
	brief := filepath.Join(dir, "brief")
	if err := os.WriteFile(brief, []byte("Sell the suite"), 0600); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]string{"": "smallest change that meets the brief", "showpiece": "Compose every section differently"} {
		args := []string{dir, "draft", "--brief", brief}
		if mode != "" {
			args = append(args, "--ambition", mode)
		}
		if err := composeInputs(args); err != nil {
			t.Fatal(err)
		}
		trace, err := readInputs(dir, "draft")
		if err != nil || !strings.Contains(trace["prompt"].(string), want) {
			t.Fatalf("ambition %q did not reach the prompt: %v", mode, err)
		}
	}
	pinned := []byte(`{"fields":[{"id":"ambition","value":{"id":"showpiece"}}]}`)
	if mode, _, err := ambitionInstruction("", pinned); err != nil || mode != "showpiece" {
		t.Fatal(mode, err)
	}
	if _, _, err := ambitionInstruction("standard", pinned); err == nil {
		t.Fatal("conflicting ambition accepted")
	}
	if _, _, err := ambitionInstruction("huge", nil); err == nil {
		t.Fatal("unknown ambition accepted")
	}
}

func TestSavedRequestInputs(t *testing.T) {
	root := t.TempDir()
	old := apiOverride
	defer func() { apiOverride = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/api/v1/briefs/design":
			w.Write([]byte(`{"id":"design","workId":"studio","parentLabel":"v1","prompt":"  exact assignment\n","brief":{"research":"Local references only","motion":"quiet"}}`))
		case "/api/v1/works/studio/brief?label=v1":
			w.Write([]byte(`{"label":"v1","notes":"prior review"}`))
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	args := []string{root, "v2", "--request", "design", "--api-url", srv.URL}
	manifest := func(raw string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "work.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{`{"workId":"other","label":"v2","revises":"v1"}`, `{"workId":"studio","label":"v2"}`, `{"workId":"studio","label":"other","revises":"v1"}`} {
		manifest(bad)
		if composeInputs(args) == nil {
			t.Fatal(bad)
		}
	}
	manifest(`{"workId":"studio","label":"v2","revises":"v1"}`)
	for _, conflict := range [][]string{{"--brief", "file"}, {"--research", "online"}, {"--from", "other--v1"}, {"--motion", "still"}} {
		if composeInputs(append(args, conflict...)) == nil {
			t.Fatal(conflict)
		}
	}
	if err := composeInputs(args); err != nil {
		t.Fatal(err)
	}
	trace, err := readInputs(root, "v2")
	if err != nil || trace["requestId"] != "design" || trace["motion"] != "quiet" || trace["research"] != "local" || trace["derivedFrom"] != "studio--v1" || !strings.Contains(trace["prompt"].(string), "prior review") {
		t.Fatal(err, trace)
	}
	for _, raw := range trace["blocks"].([]any) {
		b := raw.(map[string]any)
		if b["kind"] == "brief" && b["prompt"] == "  exact assignment\n" {
			return
		}
	}
	t.Fatal("missing exact request")
}
