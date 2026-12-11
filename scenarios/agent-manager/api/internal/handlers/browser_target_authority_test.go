package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	runidentity "agent-manager/internal/identity"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

func TestAuthorizeBrowserTargetChecksDelegatedThreadAndSignedRun(t *testing.T) {
	targetID, runID := uuid.New(), uuid.New()
	handler := browserHandlerForTest(runID)
	run := handler.svc.RunService.(browserRunFake).run
	start := time.Now().Add(-time.Minute)
	run.StartedAt = &start
	run.InteractiveInvocationStartedAt = &start
	run.IdentityTokenHash = runidentity.HashToken("active-signed-token")
	run.ExecutionMode = domain.ExecutionModeInteractive
	run.OwnerSubject, run.WebConsoleSessionID, run.SessionID = "target-owner", "wc-session", "thread"
	verified := handler.svc.IdentityService.(browserIdentityFake).result
	verified.Claims.Subject = run.OwnerSubject
	verified.Claims.Meta = map[string]string{"verified_web_console_session_id": run.WebConsoleSessionID}
	capability := run.ResolvedConfig.Features.BrowserCapability
	capability.Mode = browsercapability.ModeManaged
	capability.Permissions.ProfileMode = browsercapability.SessionProfileFresh
	capability.Permissions.View, capability.Permissions.Control = true, true
	handler.svc.RunService = paneListRunService{RunService: browserRunFake{run: run}, runs: []*domain.Run{run}}
	gateway := identity.Principal{
		Kind: identity.ActorService, Subject: BrowserPaneDelegatorRole.Principal("web-console"),
		Audience: BrowserPaneDelegatorRole.Audience, Scopes: []string{browserPaneDelegatorScope}, Verified: true,
	}

	call := func(request browserTargetAuthorizationRequest, principal identity.Principal, token, grant string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, browserTargetAuthorizePath, strings.NewReader(string(body)))
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		if token != "" {
			req.Header.Set(cliutil.HeaderAgentIdentityToken, token)
		}
		if grant != "" {
			req.Header.Set(browserGrantReceiptHeader, grant)
		}
		response := httptest.NewRecorder()
		handler.AuthorizeBrowserTarget(response, req)
		return response
	}

	delegated := browserTargetAuthorizationRequest{
		TargetID: targetID, OwnerSubject: "target-owner",
		WebConsoleSessionID: "wc-session", ThreadID: "thread",
	}
	agent := browserTargetAuthorizationRequest{TargetID: targetID}
	targetOwner := sha256.Sum256([]byte("target-owner"))
	for _, response := range []*httptest.ResponseRecorder{
		call(delegated, gateway, "", ""),
		call(agent, identity.Principal{}, "active-signed-token", capability.GrantReceipt),
	} {
		if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("authorization: %d %s", response.Code, response.Body)
		}
		var proof browserTargetAuthorization
		if err := json.Unmarshal(response.Body.Bytes(), &proof); err != nil {
			t.Fatal(err)
		}
		if proof.TargetID != targetID || proof.RunID != runID || proof.OwnerKey != hex.EncodeToString(targetOwner[:]) ||
			proof.GrantReceipt != capability.GrantReceipt || !proof.View || proof.MaxActions != capability.Budget.Actions ||
			proof.MaxBytes != capability.Budget.Bytes || !proof.ExpiresAt.Equal(start.Add(10*time.Minute)) ||
			!proof.InvocationStartedAt.Equal(start) {
			t.Fatalf("incorrect browser target authorization: %+v", proof)
		}
	}

	wrongThread := delegated
	wrongThread.ThreadID = "other-thread"
	wrongRun := delegated
	wrongRun.RunID = uuid.New()
	for _, response := range []*httptest.ResponseRecorder{
		call(wrongThread, gateway, "", ""),
		call(wrongRun, gateway, "", ""),
		call(delegated, identity.Principal{}, "", ""),
		call(agent, identity.Principal{}, "active-signed-token", "wrong-grant"),
		call(delegated, identity.Principal{}, "active-signed-token", capability.GrantReceipt),
		call(delegated, gateway, "active-signed-token", capability.GrantReceipt),
	} {
		if response.Code != http.StatusForbidden {
			t.Fatalf("incorrect binding accepted: %d %s", response.Code, response.Body)
		}
	}

	inactive := handler.svc.IdentityService.(browserIdentityFake).result
	revoked := *inactive
	revoked.Valid = false
	handler.svc.IdentityService = browserIdentityFake{result: &revoked}
	if response := call(agent, identity.Principal{}, "revoked-token", capability.GrantReceipt); response.Code != http.StatusForbidden {
		t.Fatalf("revoked run identity: %d", response.Code)
	}
	handler.svc.IdentityService = browserIdentityFake{result: inactive}
	capability.Permissions.RequireApprovalFor = []string{"input"}
	if response := call(delegated, gateway, "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("approval-sensitive profile was projected: %d", response.Code)
	}
	capability.Permissions.RequireApprovalFor = nil
	run.InteractiveInvocationStartedAt = nil
	if response := call(delegated, gateway, "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("run without a current invocation was projected: %d", response.Code)
	}
	future := time.Now().Add(time.Minute)
	run.InteractiveInvocationStartedAt = &future
	if response := call(delegated, gateway, "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("future invocation was projected: %d", response.Code)
	}
	continuation := start.Add(30 * time.Second)
	run.InteractiveInvocationStartedAt = &continuation
	ownerDeadline := start.Add(2 * time.Minute)
	run.OwnerExpiresAt = &ownerDeadline
	response := call(delegated, gateway, "", "")
	var current browserTargetAuthorization
	if err := json.Unmarshal(response.Body.Bytes(), &current); err != nil || response.Code != http.StatusOK ||
		!current.InvocationStartedAt.Equal(continuation) || !current.ExpiresAt.Equal(ownerDeadline) ||
		current.GrantReceipt != capability.GrantReceipt {
		t.Fatalf("continuation changed the grant or lost its invocation fence: %d %s", response.Code, response.Body)
	}
	run.CancelRequestedAt = &start
	if response := call(delegated, gateway, "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("cancelling run was projected: %d", response.Code)
	}
	run.CancelRequestedAt = nil
	run.IdentityTokenRevokedAt = &start
	if response := call(delegated, gateway, "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("revoked token was projected: %d", response.Code)
	}
	run.IdentityTokenRevokedAt = nil
	run.Status = domain.RunStatusFailed
	if response := call(agent, identity.Principal{}, "active-signed-token", capability.GrantReceipt); response.Code != http.StatusForbidden {
		t.Fatalf("terminal run was projected: %d", response.Code)
	}
}

var _ orchestration.RunService = paneListRunService{}
