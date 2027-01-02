package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// [REQ:SEC-EXT-004]
func TestNativeWindowOneUseAndCodeNeverSeed(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_NATIVE_HOST_TOKEN", "native-host-test-token")
	api := newAPIServer(nil, NewLogger("native-window"))
	router := api.routes()
	post := func(path string, body any, status int) string {
		t.Helper()
		response := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/"+path, body, map[string]string{"X-Workspace-ID": "local", "X-Secrets-Manager-Native-Host-Token": "native-host-test-token"})
		if response.Code != status {
			t.Fatalf("%s status %d: %s", path, response.Code, response.Body)
		}
		return response.Body.String()
	}
	post("vaults/personal/unlock", map[string]string{"passphrase": fixturePassphrase}, 200)
	const seed = "JBSWY3DPEHPK3PXP"
	const origin = "https://bird.example"
	var item VaultItem
	err := json.Unmarshal([]byte(post("vaults/personal/items", createItemInput{Type: "login", Name: "Bird", Username: "flower", URI: origin + "/login?ticket=private", Fields: map[string]string{"password": "fixture-secret", "totp": seed}}, 201)), &item)
	if err != nil {
		t.Fatal(err)
	}
	enrollment := nativeHostEnrollmentInput{ExtensionID: "extension-fixture", Origin: origin}
	body := post("native-host/window", enrollment, 200)
	if strings.Contains(body, seed) || strings.Contains(body, "fixture-secret") || strings.Contains(body, "private") || !strings.Contains(body, "hasCode") {
		t.Fatal("window leaked fields or omitted code availability")
	}
	post("native-host/enroll", enrollment, 200)
	scope := nativeHostUnlockInput{ExtensionID: enrollment.ExtensionID, WorkspaceID: "local", Origin: origin, TabID: "1", FrameID: "frame-0", DocumentID: "doc", ItemID: item.ID, Revision: item.Revision, Field: "totp"}
	var grant map[string]string
	if err := json.Unmarshal([]byte(post("native-host/owner-use", scope, 201)), &grant); err != nil {
		t.Fatal(err)
	}
	scope.GrantID = grant["grant_id"]
	post("native-host/unlock", scope, 200)
	var response map[string]any
	if err := json.Unmarshal([]byte(post("native-host/fill", scope, 200)), &response); err != nil {
		t.Fatal(err)
	}
	if code, _ := response["credential"].(string); len(code) != 6 || code == seed {
		t.Fatal("expected only a six-digit code")
	}
	post("native-host/fill", scope, 403)
	post("native-host/update", nativeHostSaveInput{ExtensionID: scope.ExtensionID, WorkspaceID: scope.WorkspaceID, VaultID: "personal", Origin: origin, TabID: "1", FrameID: "frame-0", DocumentID: "doc", ItemID: item.ID, Revision: item.Revision, Name: item.Name, URI: origin, Password: "fixture-replacement"}, 200)
	if !strings.Contains(post("native-host/window", enrollment, 200), "hasCode") {
		t.Fatal("password update removed code")
	}
	var card VaultItem
	if err := json.Unmarshal([]byte(post("vaults/personal/items", createItemInput{Type: "card", Name: "Test card", URI: origin, Fields: map[string]string{"number": "invented-number", "notes": "not-for-page"}}, 201)), &card); err != nil {
		t.Fatal(err)
	}
	scope.Field, scope.ItemID, scope.Revision, scope.GrantID = "card", card.ID, card.Revision, ""
	if err := json.Unmarshal([]byte(post("native-host/owner-use", scope, 201)), &grant); err != nil {
		t.Fatal(err)
	}
	scope.GrantID = grant["grant_id"]
	post("native-host/fill", scope, 428)
	scope.Passphrase = fixturePassphrase
	filled := post("native-host/fill", scope, 200)
	if !strings.Contains(filled, "invented-number") || strings.Contains(filled, "not-for-page") {
		t.Fatal("card release exceeded its payment fields")
	}
	var key VaultItem
	if err := json.Unmarshal([]byte(post("vaults/personal/items", createItemInput{Type: "api_credential", Name: "Metered", URI: origin, Fields: map[string]string{"token": "fixture-key"}}, 201)), &key); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(post("native-host/window", enrollment, 200), "Metered") {
		t.Fatal("unmetered key missing")
	}
	if _, err := api.handlers.passwordManager.manager.keyBudget(t.Context(), "local", key.ID, &keyLimit{Cost: 1, Limit: 10}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(post("native-host/window", enrollment, 200), "Metered") {
		t.Fatal("brokered key offered in window")
	}
	scope.Field, scope.ItemID, scope.Revision, scope.GrantID = "token", key.ID, key.Revision, ""
	post("native-host/owner-use", scope, 403)
	post("vaults/personal/lock", nil, 200)
	if strings.Contains(post("native-host/window", enrollment, 200), "flower") {
		t.Fatal("locked vault returned login")
	}
}

// [REQ:SEC-BROWSER-001]
func TestNativeDriverPauseStopsUseUntilResume(t *testing.T) {
	p, item, g := credentialUseFixture(t)
	executor := &recordingBrowserExecutor{}
	p.SetTrustedBrowserExecutor(executor)
	ctx := t.Context()
	in := browserUseInput{GrantID: g.ID, ItemID: item.ID, Origin: "https://login.example.test", Account: item.Username, DocumentID: "document-1", Allowed: []string{"login", "submit"}}
	s, err := p.createBrowserSession(ctx, "workspace-a", "agent-a", in)
	if err != nil {
		t.Fatal(err)
	}
	fill := func() error {
		_, err := p.browserAction(ctx, s.Workspace, s.Actor, s.ID, browserActionInput{Action: "fill", Origin: s.Origin, DocumentID: s.DocumentID})
		return err
	}
	if err := fill(); err != nil {
		t.Fatal(err)
	}
	if err := p.setDrivingPaused(ctx, "workspace-b", g.ID, true); err == nil {
		t.Fatal("cross-workspace pause")
	}
	if err := p.setDrivingPaused(ctx, s.Workspace, g.ID, true); err != nil {
		t.Fatal(err)
	}
	if p.driverStates(s.Workspace)[g.ID] != "paused" || len(executor.cleared) == 0 || fill() == nil {
		t.Fatal("pause did not clear and block")
	}
	if _, err := p.createBrowserSession(ctx, s.Workspace, s.Actor, in); err == nil {
		t.Fatal("replacement lease while paused")
	}
	if err := p.setDrivingPaused(ctx, s.Workspace, g.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := fill(); err != nil {
		t.Fatal(err)
	}
}

// [REQ:SEC-EXT-004]
func TestNativeSaveFollowupIsBoundToOriginalDocumentAndRevision(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_NATIVE_HOST_TOKEN", "native-host-test-token")
	api := newAPIServer(nil, NewLogger("native-save"))
	manager := api.handlers.passwordManager.manager
	router := api.routes()
	post := func(path string, body any, want int) []byte {
		t.Helper()
		result := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/"+path, body, map[string]string{"X-Workspace-ID": "local", "X-Secrets-Manager-Native-Host-Token": "native-host-test-token"})
		if result.Code != want {
			t.Fatalf("%s returned %d, want %d", path, result.Code, want)
		}
		return result.Body.Bytes()
	}
	post("vaults/personal/unlock", map[string]string{"passphrase": fixturePassphrase}, 200)
	const origin = "https://save.example"
	const extension = "extension-fixture"
	post("native-host/enroll", nativeHostEnrollmentInput{ExtensionID: extension, Origin: origin}, 200)
	save := func(kind string) map[string]any {
		t.Helper()
		body := nativeHostSaveInput{ExtensionID: extension, WorkspaceID: "local", VaultID: "personal", Kind: kind, Origin: origin, URI: origin, Name: "Fixture", TabID: "1", FrameID: "frame-0", DocumentID: "doc", Password: "invented"}
		var item nativeHostMetadataRecord
		if err := json.Unmarshal(post("native-host/save", body, 201), &item); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"extension_id": extension, "workspace_id": "local", "item_id": item.ItemID, "item_revision": item.Revision, "origin": origin, "tab_id": "1", "frame_id": "frame-0", "document_id": "doc", "action": "undo"}
	}
	const path = "native-host/after-save"
	first := save("login")
	second := save("login")
	post(path, first, 403)
	second["document_id"] = "moved"
	post(path, second, 403)
	second["document_id"] = "doc"
	second["action"] = "some_agents"
	post(path, second, 403)
	second["action"] = "undo"
	post(path, second, 200)
	post(path, second, 403)
	if item, err := manager.metadata(t.Context(), "local", "personal", second["item_id"].(string)); err != nil || !item.Trashed {
		t.Fatal("undo did not move login to bin")
	}
	key := save("api_credential")
	key["action"] = "some_agents"
	post(path, key, 428)
	key["passphrase"] = fixturePassphrase
	post(path, key, 200)
	post(path, key, 403)
	if item, err := manager.metadata(t.Context(), "local", "personal", key["item_id"].(string)); err != nil || item.Who != itemWhoSomeAgents {
		t.Fatal("audience was not updated")
	}
	later := save("login")
	if _, err := manager.setItemWho(t.Context(), "local", "personal", "local-owner", later["item_id"].(string), itemWhoSomeAgents); err != nil {
		t.Fatal(err)
	}
	post(path, later, 403)
	expired := save("login")
	entry := [2]string{"local", extension}
	receipt, _ := manager.nativeSaves.Load(entry)
	old := receipt.(nativeSaveReceipt)
	old.Until = time.Now().Add(-time.Second)
	manager.nativeSaves.Store(entry, old)
	post(path, expired, 403)
}

func TestNativeDecisionsKeepHandoffDigestPrivateSession(t *testing.T) {
	original := []accessRequest{
		{Kind: "hands", SessionID: "protected-driver-id", Status: "owner_turn", RequestDigest: "signed-request"},
		{Kind: "money", Status: "pending", Proposal: fixtureProposal()},
		{Kind: "money", Status: "authorized", Proposal: fixtureProposal()},
		{Kind: "hands", Status: "returned"},
	}
	decisions := nativeDecisions(original)
	if len(decisions) != 2 || decisions[0].RequestDigest != "signed-request" || decisions[0].SessionID != "" || original[0].SessionID != "protected-driver-id" {
		t.Fatal("handoff projection exposed the session, lost the digest or mutated the source")
	}
	if decisions[1].Proposal == nil || *decisions[1].Proposal != *fixtureProposal() {
		t.Fatal("changed money proposal")
	}
}

// [REQ:SEC-EXT-004] The extension's supported operations must be discoverable.
func TestNativeHostEndpointInventory(t *testing.T) {
	data, err := os.ReadFile("../.vrooli/endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Endpoints []struct{ Path, Method string }
	}
	if err := json.Unmarshal(data, &inventory); err != nil {
		t.Fatal(err)
	}
	documented := map[string]int{}
	for _, entry := range inventory.Endpoints {
		if strings.HasPrefix(entry.Path, "/native-host/") {
			documented[entry.Method+" "+entry.Path]++
		}
	}
	router := mux.NewRouter()
	(&passwordManagerHandlers{}).nativeHostRegisterRoutes(router)
	err = router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, err := route.GetPathTemplate()
		if err != nil {
			return err
		}
		methods, err := route.GetMethods()
		if err != nil {
			return err
		}
		for _, method := range methods {
			documented[method+" "+path]--
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, delta := range documented {
		if delta != 0 {
			t.Errorf("%s inventory minus routes = %d", key, delta)
		}
	}
}
