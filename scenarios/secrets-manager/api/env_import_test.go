package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// [REQ:SEC-IMPORT-001]
func TestEnvPreviewCommitAndRetry(t *testing.T) {
	const source = "export FIRST_KEY=first-invented\n# comment\nSECOND_KEY='other invented = value'\n"
	db := openWorkspaceSecurityDB(t)
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	seedWorkspacePrincipal(t, db, "local", "owner", "owner", "owner-token", "active")
	server := newAPIServer(db, NewLogger("test"))
	p := server.handlers.passwordManager.manager
	ctx := context.Background()
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	router := server.routes()
	request := func(commit bool, proof string, want int) []envEntry {
		t.Helper()
		res := productionWorkspaceRequest(t, router, http.MethodPost, "/api/v1/vaults/personal/imports/env", "local", "owner-token", map[string]any{"source": source, "commit": commit, "passphrase": proof})
		if res.Code != want || strings.Contains(res.Body.String(), "invented") {
			t.Fatalf("unsafe import or unexpected status %d", res.Code)
		}
		if want != 200 {
			return nil
		}
		var result struct {
			Items     []envEntry
			Committed bool
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Committed != commit || len(result.Items) != 2 {
			t.Fatal("invalid report")
		}
		return result.Items
	}
	request(false, "", 200)
	request(true, "wrong", 428)
	if items, err := p.listItems(ctx, "local", "personal", "", false, 1, 100); err != nil || len(items) != 0 {
		t.Fatal("preview or failed proof wrote to the vault")
	}
	first := request(true, fixturePassphrase, 200)
	retry := request(true, fixturePassphrase, 200)
	items, err := p.exportItems(ctx, "local", "personal", nil, true)
	if err != nil || len(items) != 2 || first[0].ID == "" || retry[0].ID != first[0].ID {
		t.Fatal("retry created duplicates")
	}
	for _, item := range items {
		if item.Metadata.Who != itemWhoOnlyMe || item.Metadata.Type != "api_credential" || item.Metadata.Name == "SECOND_KEY" && item.Fields["token"] != "other invented = value" {
			t.Fatal("incorrect key import")
		}
	}
}

// [REQ:SEC-IMPORT-001]
func TestEnvironmentRejectsAmbiguousValuesAndDuplicates(t *testing.T) {
	for _, raw := range []string{"A=one\nA=two", "A=$B", "A=\"unclosed", "A=one # comment", "A=", "A=$(command)", "bad key=value"} {
		if _, err := parseEnvironment(raw); err == nil || strings.Contains(err.Error(), raw) {
			t.Fatal("unsafe import")
		}
	}
}
