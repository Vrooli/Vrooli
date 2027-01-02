package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"secrets-manager-api/internal/testutil/mocks"
)

func TestCustodyRejectsSharedAccountAndInsecureFiles(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(accountEnv, u.Uid)
	t.Setenv("SECRETS_MANAGER_AGENT_ACCOUNT", u.Uid)
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	if _, _, err := custodyPath(); err == nil {
		t.Fatal("accepted same account")
	}
	if runtime.GOOS == "windows" {
		t.Skip("requires a private service ACL")
	}
	path := filepath.Join(dir, "custody.json")
	if err := initializeCustody(path, u.Uid, strings.NewReader(fixturePassphrase)); err != nil {
		t.Fatal(err)
	}
	if err := initializeCustody(path, u.Uid, strings.NewReader("another test phrase")); err == nil {
		t.Fatal("replaced existing custody")
	}
	c, err := loadCustody(path, u.Uid)
	if err != nil {
		t.Fatal(err)
	}
	p := passwordManagerWithKey(nil, c.Key, []byte(c.Verifier))
	if p.verifyPassphrase(fixturePassphrase) != nil {
		t.Fatal("correct phrase rejected")
	}
	if _, err := loadCustody(path, "other"); err == nil {
		t.Fatal("account mismatch")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCustody(path, u.Uid); err == nil {
		t.Fatal("public key file accepted")
	}
}

// [REQ:SEC-PROOF-001]
func TestVaultProofDenialsRecorded(t *testing.T) {
	withPolicyMode(t, newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "policy")}))
	db := openWorkspaceSecurityDB(t)
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "workspace-a")
	seedWorkspacePrincipal(t, db, "workspace-a", "owner-a", "owner", "owner-a-token", "active")
	s := newAPIServer(db, NewLogger("test"))
	router := s.routes()
	p := s.handlers.passwordManager.manager
	ctx := context.Background()
	if err := p.lock(ctx, "workspace-a", "private", false); err != nil {
		t.Fatal(err)
	}
	item, err := p.createItem(ctx, "workspace-a", "private", "owner-a", "", createItemInput{Type: "login", Name: "Invented", Fields: map[string]string{"password": "synthetic-marker"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.lock(ctx, "workspace-a", "private", true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		path := "/api/v1/vaults/private/unlock"
		input := map[string]string{"passphrase": fmt.Sprintf("incorrect-%d", i)}
		if i%2 == 1 {
			path = "/api/v1/assurance"
			input["operation"] = "reveal:" + item.ID
		}
		if i%4 < 2 {
			delete(input, "passphrase")
		}
		res := productionWorkspaceRequest(t, router, http.MethodPost, path, "workspace-a", "owner-a-token", input)
		if res.Code != http.StatusPreconditionRequired || strings.Contains(res.Body.String(), "synthetic-marker") {
			t.Fatalf("case %d returned %d", i, res.Code)
		}
	}
	events, err := p.listAudit(ctx, "workspace-a")
	if err != nil || len(events) != 100 {
		t.Fatalf("got %d denials: %v", len(events), err)
	}
	seen := map[string]bool{}
	for _, event := range events {
		if seen[event.ID] || event.Outcome != "denied" || event.IntegrityStatus != "verified" {
			t.Fatalf("unexpected audit event %+v", event)
		}
		seen[event.ID] = true
	}
	raw, _ := json.Marshal(events)
	if strings.Contains(string(raw), "synthetic-marker") || strings.Contains(string(raw), "incorrect-") {
		t.Fatal("audit contains sensitive input")
	}
	v, err := p.ensureVault(ctx, "workspace-a", "private")
	if err != nil || v.Status != "locked" {
		t.Fatal("proof failures changed lock")
	}
	t.Log("100 synthetic requests denied and 100 unique audit records verified")
}

func TestProofConcurrentConsumption(t *testing.T) {
	db := openWorkspaceSecurityDB(t)
	p := newPasswordManager(db)
	ctx := context.Background()
	op := approvalAssuranceOperation("synthetic")
	if _, _, err := p.issueAssurance(ctx, "w", "owner", op, ""); err == nil {
		t.Fatal("unbound approval token")
	}
	token, _, err := p.issueAssurance(ctx, "w", "owner", op, "digest")
	if err != nil {
		t.Fatal(err)
	}
	if p.consumeAssurance(ctx, "w", "owner", op, "other", token) == nil {
		t.Fatal("changed request accepted")
	}
	var wg sync.WaitGroup
	var successes atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Go(func() {
			if p.consumeAssurance(ctx, "w", "owner", op, "digest", token) == nil {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("successful uses: %d", successes.Load())
	}
}

// The isolated vault must resolve the same metadata-only host credential
// inventory as the public surface; without this wiring the tunnel shows an
// empty "Project keys" list while the direct origin shows it populated.
func TestPrivateVaultHandlersResolveHostCredentialInventory(t *testing.T) {
	h := newPrivateVaultHandlers(newPasswordManager(nil))
	if h.hostCredentials == nil {
		t.Fatal("private vault handlers must resolve the host credential inventory")
	}
}

// [REQ:SEC-PROOF-001]
func TestPrivateVaultStartsLocked(t *testing.T) {
	withPolicyMode(t, newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "policy")}))
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "synthetic-owner-token")
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	t.Setenv("APP_DATA_DIR", t.TempDir())
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	db, err := openDesktopDatabase(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := vaultCustody{Key: []byte("01234567890123456789012345678901"), Verifier: os.Getenv(proofHashEnv)}
	h, err := isolatedVaultHandler(db, c)
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Authorization": "Bearer synthetic-owner-token"}
	request := func(method, path string, body any, want int) {
		t.Helper()
		res := vaultRequestWithHeaders(t, h, method, "/api/v1"+path, body, headers)
		if res.Code != want {
			t.Fatalf("%s returned %d, want %d: %s", path, res.Code, want, res.Body.String())
		}
	}
	request("GET", "/audit", nil, 401)
	request("GET", "/health", nil, 200)
	request("POST", "/auth/register", nil, 404)
	request("POST", "/enrollment/complete", nil, 404)
	request("POST", "/vaults/personal/unlock", nil, 428)
	unlock := vaultRequest(t, h, "POST", "/api/v1/vaults/personal/unlock", map[string]string{"passphrase": fixturePassphrase})
	var session struct {
		Token string `json:"owner_token"`
	}
	if unlock.Code != 200 || json.Unmarshal(unlock.Body.Bytes(), &session) != nil || session.Token == "" {
		t.Fatal("private sign-in failed")
	}
	headers["Authorization"] = "Bearer " + session.Token
	request("GET", "/credentials/status", nil, 404)
	request("GET", "/settings/authorization", nil, 200)
	request("POST", "/assurance", map[string]string{"operation": "reveal:item"}, 428)
	request("POST", "/assurance", map[string]string{"operation": "reveal:item", "passphrase": fixturePassphrase}, 201)
	p := passwordManagerWithKey(db, c.Key, []byte(c.Verifier))
	token, _, err := p.issueAssurance(t.Context(), "workspace-a", "owner", "reveal:item", "digest")
	if err != nil {
		t.Fatal(err)
	}
	h, err = isolatedVaultHandler(db, c)
	if err != nil {
		t.Fatal(err)
	}
	request("GET", "/settings/authorization", nil, 401)
	if _, err := authorizationPolicy.SetMode(PolicyModeOpen, true); err != nil {
		t.Fatal(err)
	}
	open := vaultRequestWithHeaders(t, h, "GET", "/api/v1/vaults/personal/status", nil, map[string]string{"X-Workspace-ID": "local"})
	if open.Code != 200 || !strings.Contains(open.Body.String(), `"open":true`) {
		t.Fatalf("private open status: %d", open.Code)
	}
	if _, err := authorizationPolicy.SetMode(PolicyModeStrict, true); err != nil {
		t.Fatal(err)
	}
	v, err := p.ensureVault(t.Context(), "local", "personal")
	if err != nil || v.Status != "locked" {
		t.Fatal("service restart kept vault unlocked")
	}
	if p.consumeAssurance(t.Context(), "workspace-a", "owner", "reveal:item", "digest", token) == nil {
		t.Fatal("service restart kept proof valid")
	}
}

// [REQ:SEC-PROOF-001]
func TestProofUnavailableFailsClosedUnlessOpen(t *testing.T) {
	t.Setenv(proofHashEnv, "")
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", "0123456789012345678901234567890101234567890123456789012345678901")
	withPolicyMode(t, newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "policy")}))
	router := newAPIServer(nil, NewLogger("test")).routes()
	path := "/api/v1/vaults/sample/unlock"
	if got := vaultRequest(t, router, "POST", path, map[string]string{"passphrase": fixturePassphrase}); got.Code != 428 {
		t.Fatalf("unconfigured strict status %d", got.Code)
	}
	if _, err := authorizationPolicy.SetMode(PolicyModeOpen, false); err != nil {
		t.Fatal(err)
	}
	if got := vaultRequest(t, router, "POST", path, nil); got.Code != 200 {
		t.Fatalf("open status %d", got.Code)
	}
}

func TestPrivateSiteIsSameOriginAndServesOnlyInstalledAssets(t *testing.T) {
	const host = "127.0.0.1:19191"
	files := fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}, "assets/app.js": {Data: []byte("fixture")}, "custody.json": {Data: []byte("never-public")}}
	h, err := privateSite(http.NotFoundHandler(), files, host)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target, origin, content string
		status                  int
	}{
		{"/vault", "", "private-vault", 200},
		{"/assets/app.js", "", "fixture", 200},
		{"/custody.json", "", "", 404},
		{"/api/v1/assurance", "https://untrusted.invalid", "", 403},
		{"/api/v1/unknown", "http://" + host, "", 404},
	} {
		r := httptest.NewRequest("GET", "http://"+host+tc.target, nil)
		r.Header.Set("Origin", tc.origin)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.content) || strings.Contains(res.Body.String(), "never-public") {
			t.Fatalf("%s status %d", tc.target, res.Code)
		}
	}
}

func TestPrivateSiteAcceptsOnlyConfiguredHTTPSOrigin(t *testing.T) {
	const edge = "https://devices.example.test"
	files := fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}}
	for _, invalid := range []string{"http://example.test", "https://*.test", "https://devices.example.test/forward", "https://user@example.test"} {
		t.Setenv("SECRETS_MANAGER_VAULT_HTTPS_ORIGIN", invalid)
		if _, err := privateSite(http.NotFoundHandler(), files, "127.0.0.1:19191"); err == nil {
			t.Fatal("accepted invalid origin")
		}
	}
	t.Setenv("SECRETS_MANAGER_VAULT_HTTPS_ORIGIN", edge)
	h, err := privateSite(http.NotFoundHandler(), files, "127.0.0.1:19191")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, origin string
		want         int
	}{{edge, edge, 200}, {edge, "https://other.test", 403}, {"https://other.test", edge, 403}} {
		request := httptest.NewRequest("GET", tc.host+"/", nil)
		request.Header.Set("Origin", tc.origin)
		request.Header.Set("X-Forwarded-Host", "devices.example.test")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		if response.Code != tc.want {
			t.Fatalf("%s: %d", tc.host, response.Code)
		}
	}
}
