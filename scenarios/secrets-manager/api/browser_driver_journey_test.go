package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
)

// The BAS Chromium integration suite supplies an isolated real driver.
func TestBrowserCredentialJourneyThroughProtectedDriver(t *testing.T) { // [REQ:SEC-BROWSER-001]
	driverURL := os.Getenv("BAS_PROTECTED_DRIVER_FIXTURE_URL")
	if driverURL == "" {
		t.Skip("requires the BAS Chromium integration fixture")
	}
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "fixture-owner-token")
	runID := "124adc3c-dbd8-4dd3-8f6f-32185b6436db"
	const otherRun = "99bc4095-798a-463c-95a2-43607fb93609"
	var issuer *httputil.ReverseProxy
	proof := "fixture-proof"
	if os.Getenv("BAS_USE_RUN_ISSUER_FIXTURE") == "1" {
		var input struct {
			URL   string
			RunID string `json:"run_id"`
		}
		if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
			t.Fatal("issued identity fixture input is missing or invalid")
		}
		target, err := url.Parse(input.URL)
		proof = os.Getenv(cliutil.EnvIdentityToken)
		if err != nil || target.Scheme != "http" || target.Hostname() != "127.0.0.1" || input.RunID == "" || proof == "" {
			t.Fatal("issued identity fixture requires a loopback issuer and run proof")
		}
		issuer = httputil.NewSingleHostReverseProxy(target)
		runID = input.RunID
	}
	verifier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Token string }
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/identity/verify" || json.NewDecoder(r.Body).Decode(&request) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		run, workspace := "", "workspace-a"
		switch request.Token {
		case proof:
			if issuer != nil {
				body, _ := json.Marshal(map[string]string{"token": request.Token})
				forward := r.Clone(r.Context())
				forward.Body = io.NopCloser(bytes.NewReader(body))
				forward.ContentLength = int64(len(body))
				forward.Header.Del("Content-Length")
				issuer.ServeHTTP(w, forward)
				return
			}
			run = runID
		case "other-proof":
			run = otherRun
		case "foreign-workspace-proof":
			run, workspace = runID, "workspace-b"
		case "unbound-workspace-proof":
			run, workspace = runID, ""
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"valid": run != "", "claims": map[string]string{"run_id": run, "workspace_id": workspace},
		})
	}))
	defer verifier.Close()
	filled := make(chan struct{}, 1)
	cleared := make(chan struct{}, 1)
	submitted := make(chan bool, 2)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submitted" && r.Method == http.MethodPost {
			matched := r.PostFormValue("password") == "browser-password"
			select {
			case submitted <- matched:
			default:
			}
			if !matched {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "fixture_auth", Value: "fixture-private-cookie", Path: "/", HttpOnly: true})
			http.Redirect(w, r, "/account", http.StatusSeeOther)
			return
		}
		if r.URL.Path == "/api/tasks/pending" {
			cookie, err := r.Cookie("fixture_auth")
			if err != nil || cookie.Value != "fixture-private-cookie" || r.Method != http.MethodGet {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"title":"fixture-private-account-data"},{"title":"fixture-private-account-data"}]`))
			return
		}
		if r.URL.Path == "/account" {
			cookie, err := r.Cookie("fixture_auth")
			if err != nil || cookie.Value != "fixture-private-cookie" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><p id="signed-in">fixture-private-account-data</p>`))
			return
		}
		if r.URL.Path == "/observed" && r.Method == http.MethodPost {
			select {
			case filled <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/cleared" && r.Method == http.MethodPost {
			select {
			case cleared <- struct{}{}:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html>
<form method="post" action="/submitted"><input id="password" name="password" type="password">
<button id="submit" type="submit">Submit fixture</button></form>
<script>
document.querySelector('#password').addEventListener('input', event => {
  if (event.target.value === 'browser-password') fetch('/observed', {method: 'POST'});
  if (event.target.value === '') fetch('/cleared', {method: 'POST'});
});
</script>`))
	}))
	defer page.Close()

	cliDir := t.TempDir()
	cli := filepath.Join(cliDir, "secrets-manager")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, ".")
	build.Dir = "../cli"
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build protected browser CLI: %v\n%s", err, output)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manager, item, fixtureGrant := credentialUseFixture(t)
	agent := "agent-run:" + runID
	grant, err := manager.createGrant(ctx, "workspace-a", "owner-a", createGrantInput{
		VaultID: fixtureGrant.VaultID, ItemID: item.ID, PrincipalType: "agent", PrincipalID: agent,
		SelectorMode: "current_snapshot", Members: []string{agent}, Operations: []string{"inject", "count_records:/api/tasks/pending"},
		Target: page.URL, ExpiresAt: time.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	driver := newBrowserDriverExecutor()
	fixture, err := url.Parse(driverURL)
	if err != nil || fixture.Scheme != "http" || fixture.Hostname() != "127.0.0.1" || fixture.Port() == "" {
		t.Fatalf("BAS Chromium fixture must use a loopback HTTP URL: %q", driverURL)
	}
	resolver := discovery.NewResolver(discovery.ResolverConfig{
		Host: "127.0.0.1",
		CommandRunner: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "vrooli" || len(args) != 4 || args[0] != "scenario" || args[1] != "port" || args[2] != "browser-automation-studio" || args[3] != "PLAYWRIGHT_DRIVER_PORT" {
				t.Errorf("unexpected browser driver discovery command: %s %v", name, args)
			}
			return []byte(fixture.Port()), nil
		},
	})
	driver.resolveURL = resolver.ResolveScenarioURL
	manager.SetTrustedBrowserExecutor(driver)
	router := mux.NewRouter()
	(&passwordManagerHandlers{manager: manager}).credentialUseRegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	boundary := ownerAuthBoundary(router, nil, &agentIdentityVerifier{baseURL: verifier.URL, client: verifier.Client()})
	api := httptest.NewServer(boundary)
	defer api.Close()
	performForWorkspace := func(path string, input any, proof, workspace string, wantStatus int) []byte {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/v1/credential-use/"+path, bytes.NewReader(body)).WithContext(ctx)
		request.Header.Set("X-Workspace-ID", workspace)
		request.Header.Set("X-Agent-Identity-Token", proof)
		response := httptest.NewRecorder()
		boundary.ServeHTTP(response, request)
		if response.Code != wantStatus {
			t.Fatalf("%s status = %d, want %d; response %s", path, response.Code, wantStatus, response.Body)
		}
		public := response.Body.String()
		for _, private := range []string{"browser-password", "lease_id", "fixture-private-cookie", "fixture-private-account-data"} {
			if strings.Contains(public, private) {
				t.Fatal("public response exposed credential, driver lease, or authenticated page data")
			}
		}
		return response.Body.Bytes()
	}
	perform := func(path string, input any, token string, wantStatus int) []byte {
		t.Helper()
		return performForWorkspace(path, input, token, "workspace-a", wantStatus)
	}
	startInput := browserUseInput{
		GrantID: grant.ID, ItemID: item.ID, Origin: page.URL, Account: item.Username,
		TargetURL: page.URL + "/login", Selectors: map[string]string{"password": "#password"},
		Allowed: []string{"login", "submit"}, SubmitSelector: "#submit", SuccessSelector: "#signed-in",
	}
	perform("browser/sessions", startInput, "bad-proof", http.StatusUnauthorized)
	perform("browser/sessions", startInput, "foreign-workspace-proof", http.StatusUnauthorized)
	perform("browser/sessions", startInput, "unbound-workspace-proof", http.StatusUnauthorized)
	performForWorkspace("browser/sessions", startInput, proof, "workspace-b", http.StatusUnauthorized)
	automatic := startInput
	automatic.GrantID, automatic.ItemID, automatic.Account = "", "", ""
	perform("browser/sessions", automatic, "other-proof", http.StatusForbidden)
	started := perform("browser/sessions", automatic, proof, http.StatusCreated)
	var session struct {
		ID         string `json:"session_id"`
		DocumentID string `json:"document_id"`
	}
	if err := json.Unmarshal(started, &session); err != nil || session.ID == "" || session.DocumentID == "" {
		t.Fatalf("missing observed session metadata: %v", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = driver.Close(cleanup, browserSession{ID: session.ID})
	}()

	actions := "browser/sessions/" + session.ID + "/actions"
	perform(actions, browserActionInput{Action: "count-records"}, proof, http.StatusForbidden)
	perform(actions, browserActionInput{Action: "confirm"}, proof, http.StatusForbidden)
	perform(actions, browserActionInput{Action: "submit"}, proof, http.StatusForbidden)
	perform(actions, browserActionInput{Action: "fill"}, "other-proof", http.StatusForbidden)
	waitForFill := func() {
		select {
		case <-filled:
		case <-ctx.Done():
			t.Fatal("target page did not observe the fixture credential")
		}
	}
	fillFromCLI := func(workspace string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, cli, "browser", "act", "--workspace", workspace, "--session-id", session.ID, "--action", "fill")
		cmd.Env = []string{
			"HOME=" + cliDir,
			"SECRETS_MANAGER_CONFIG_DIR=" + cliDir,
			"SECRETS_MANAGER_API_BASE=" + api.URL,
			cliutil.EnvIdentityToken + "=" + proof,
		}
		return cmd.CombinedOutput()
	}
	if _, err := fillFromCLI("workspace-b"); err == nil {
		t.Fatal("CLI accepted a workspace that does not match the run proof")
	}
	output, err := fillFromCLI("workspace-a")
	if err != nil {
		t.Fatalf("protected fill through CLI failed: %v", err)
	}
	for _, private := range []string{"browser-password", "lease_id", "fixture-private-cookie", "fixture-private-account-data", proof} {
		if bytes.Contains(output, []byte(private)) {
			t.Fatal("CLI output exposed protected browser data or proof")
		}
	}
	waitForFill()
	clearedBody := perform(actions, browserActionInput{Action: "clear"}, proof, http.StatusOK)
	var receipt browserActionResult
	if err := json.Unmarshal(clearedBody, &receipt); err != nil || len(receipt.ClearedFields) != 1 || receipt.ClearedFields[0] != "password" {
		t.Fatalf("missing protected clear receipt: %v, %+v", err, receipt.ClearedFields)
	}
	select {
	case <-cleared:
	case <-ctx.Done():
		t.Fatal("target page did not observe its password field being cleared")
	}
	perform(actions, browserActionInput{Action: "submit"}, proof, http.StatusForbidden)
	perform(actions, browserActionInput{Action: "fill"}, proof, http.StatusOK)
	waitForFill()
	submission := perform(actions, browserActionInput{Action: "submit"}, proof, http.StatusOK)
	if err := json.Unmarshal(submission, &receipt); err != nil || receipt.OperationClass != "protected_submit_dispatched" {
		t.Fatalf("missing protected dispatch receipt: %v, %s", err, receipt.OperationClass)
	}
	select {
	case got := <-submitted:
		if !got {
			t.Fatal("same-origin form did not carry the synthetic field")
		}
	case <-ctx.Done():
		t.Fatal("target page did not receive the protected form")
	}
	for {
		confirmation := perform(actions, browserActionInput{Action: "confirm"}, proof, http.StatusOK)
		if err := json.Unmarshal(confirmation, &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.OperationClass == "protected_confirm_matched" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("authenticated page marker was never observed")
		case <-time.After(25 * time.Millisecond):
		}
	}
	perform(actions, browserActionInput{Action: "submit"}, proof, http.StatusForbidden)
	summary := perform(actions, browserActionInput{Action: "count-records"}, proof, http.StatusOK)
	var taskReceipt browserActionResult
	if err := json.Unmarshal(summary, &taskReceipt); err != nil || taskReceipt.RecordCount == nil || *taskReceipt.RecordCount != 2 || taskReceipt.OperationClass != "protected_record_count" {
		t.Fatal("missing record count")
	}
	startInput.DurationSeconds = 2
	var idle struct {
		ID string `json:"session_id"`
	}
	expiring := perform("browser/sessions", startInput, proof, http.StatusCreated)
	if err := json.Unmarshal(expiring, &idle); err != nil || idle.ID == "" {
		t.Fatalf("missing idle session handle: %v", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = driver.Close(cleanup, browserSession{ID: idle.ID})
	}()
	if _, ok := driver.binding(idle.ID); !ok {
		t.Fatal("missing initial driver binding for idle lease")
	}
	for {
		if _, ok := driver.binding(idle.ID); !ok {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("idle lease did not close in the driver")
		case <-time.After(25 * time.Millisecond):
		}
	}
	perform("browser/sessions/"+idle.ID+"/actions", browserActionInput{Action: "fill"}, proof, http.StatusForbidden)
	delegation := createGrantInput{
		VaultID: grant.VaultID, ItemID: item.ID, ParentGrantID: grant.ID,
		PrincipalType: grant.PrincipalType, PrincipalID: grant.PrincipalID,
		SelectorMode: grant.SelectorMode, Members: grant.Members, Operations: grant.Operations,
		Target: grant.Target, ExpiresAt: grant.ExpiresAt,
	}
	parent, err := manager.createGrant(ctx, "workspace-a", "owner-a", delegation)
	if err != nil {
		t.Fatal(err)
	}
	delegation.ParentGrantID = parent.ID
	child, err := manager.createGrant(ctx, "workspace-a", "owner-a", delegation)
	if err != nil {
		t.Fatal(err)
	}
	childInput := startInput
	childInput.GrantID, childInput.DurationSeconds = child.ID, 0
	var delegated browserActionResult
	opened := perform("browser/sessions", childInput, proof, http.StatusCreated)
	if err := json.Unmarshal(opened, &delegated); err != nil || delegated.SessionID == "" {
		t.Fatalf("missing delegated session handle: %v", err)
	}
	delegatedBinding, ok := driver.binding(delegated.SessionID)
	if !ok {
		t.Fatal("delegated lease did not reach the driver")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = driver.Close(cleanup, browserSession{ID: delegated.SessionID})
	}()
	if err := manager.revokeGrant(ctx, "workspace-a", parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := driver.binding(delegated.SessionID); ok {
		t.Fatal("parent revocation did not close the delegated driver session")
	}
	if err := delegatedBinding.client.Close(ctx, delegatedBinding.driver); err != nil {
		t.Fatalf("closed delegated lease did not return typed absence: %v", err)
	}
	perform("browser/sessions/"+delegated.SessionID+"/actions", browserActionInput{Action: "fill"}, proof, http.StatusForbidden)
	closingBinding, ok := driver.binding(session.ID)
	if !ok {
		t.Fatal("confirmed session closed before run revocation")
	}
	perform("runs/"+runID+"/revoke", nil, proof, http.StatusOK)
	if _, ok := driver.binding(session.ID); ok {
		t.Fatal("run revocation did not close the protected driver session")
	}
	if err := closingBinding.client.Close(ctx, closingBinding.driver); err != nil {
		t.Fatalf("closed lease did not return typed absence: %v", err)
	}
	perform(actions, browserActionInput{Action: "fill"}, proof, http.StatusForbidden)
}
