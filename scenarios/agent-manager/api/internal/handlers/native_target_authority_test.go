package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

type nativeTargetHandlerFixture struct {
	orchestration.RunService
	orchestration.DeviceTargetAuthorizationService
	decision      orchestration.NativeTargetAuthorization
	selection     orchestration.NativeTargetSelection
	active        bool
	verifications int
}

func (f *nativeTargetHandlerFixture) AuthorizeNativeTargetShare(_ context.Context, selection orchestration.NativeTargetSelection) (orchestration.NativeTargetAuthorization, error) {
	f.selection = selection
	return f.decision, nil
}

func (f *nativeTargetHandlerFixture) VerifyNativeTargetGrant(_ context.Context, kind, target, token, receipt string) (orchestration.NativeTargetAuthorization, error) {
	f.verifications++
	if kind != f.decision.Kind || target != f.decision.TargetID ||
		token != "aquila-native-target:v1:test" || receipt != f.decision.GrantReceipt {
		return orchestration.NativeTargetAuthorization{}, orchestration.ErrNativeTargetRefused
	}
	return f.decision, nil
}

func (f *nativeTargetHandlerFixture) NativeTargetGrantActive(_ context.Context, prior orchestration.NativeTargetAuthorization) (bool, error) {
	if prior.Kind != f.decision.Kind || prior.TargetID != f.decision.TargetID || prior.RunID != f.decision.RunID ||
		prior.OwnerKey != f.decision.OwnerKey || prior.GrantReceipt != f.decision.GrantReceipt || !prior.ExpiresAt.Equal(f.decision.ExpiresAt) {
		return false, orchestration.ErrNativeTargetRefused
	}
	return f.active, nil
}

func TestNativeTargetHandoffRoutesKeepDedicatedCredentialsSeparate(t *testing.T) {
	start := time.Now().UTC()
	browser := uuid.New()
	f := &nativeTargetHandlerFixture{active: true, decision: orchestration.NativeTargetAuthorization{
		Kind: "browser", TargetID: browser.String(), RunID: uuid.New(), OwnerKey: "test-owner-key",
		BrowserOrigin: "https://example.test", GrantReceipt: "aquila-native-target-grant:v1:test",
		InvocationStartedAt: start, ExpiresAt: start.Add(time.Minute),
	}}
	h := &Handler{svc: orchestration.HandlerServices{RunService: f}}
	statusMux := http.NewServeMux()
	h.RegisterDeviceTargetStatus(statusMux)
	gateway := identity.Principal{
		Kind: identity.ActorService, Verified: true, Subject: BrowserPaneDelegatorRole.Principal("web-console"),
		Audience: BrowserPaneDelegatorRole.Audience, Scopes: []string{browserPaneDelegatorScope},
	}
	invoke := func(handler http.HandlerFunc, body any, principal identity.Principal, tokenHeader, receiptHeader string, mixed bool) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		var path string
		switch body.(type) {
		case browserTargetAuthorizationRequest:
			path = browserTargetAuthorizePath
		case map[string]any:
			path = nativeBrowserTargetStatusPath
		case map[string]string:
			path = deviceTargetAuthorizePath
		default:
			path = deviceTargetStatusPath
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		if principal.IsVerified() {
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		}
		if tokenHeader != "" {
			req.Header.Set(tokenHeader, "aquila-native-target:v1:test")
		}
		if receiptHeader != "" {
			req.Header.Set(receiptHeader, f.decision.GrantReceipt)
		}
		if mixed {
			req.Header.Set(cliutil.HeaderAgentIdentityToken, "ordinary-token")
		}
		w := httptest.NewRecorder()
		if path == deviceTargetStatusPath {
			handler.ServeHTTP(w, req)
		} else {
			AgentOperationMiddleware(handler).ServeHTTP(w, req)
		}
		return w
	}
	selection := browserTargetAuthorizationRequest{
		TargetID: browser, Native: true, OwnerSubject: "operator",
		WebConsoleSessionID: "exact-session", ThreadID: "exact-thread", BrowserOrigin: f.decision.BrowserOrigin,
	}
	for _, rejected := range []browserTargetAuthorizationRequest{
		{TargetID: browser, Native: true, BrowserOrigin: "https://*.example.test"},
		{TargetID: browser, Native: true, BrowserOrigin: "https://example.test/path"},
	} {
		if response := invoke(h.AuthorizeBrowserTarget, rejected, gateway, "", "", false); response.Code != http.StatusForbidden {
			t.Fatalf("unbounded origin response = %d", response.Code)
		}
	}
	if response := invoke(h.AuthorizeBrowserTarget, selection, identity.Principal{}, "", "", false); response.Code != http.StatusForbidden && response.Code != http.StatusUnauthorized {
		t.Fatalf("untrusted share returned %d", response.Code)
	}
	var browserDecision browserTargetAuthorization
	response := invoke(h.AuthorizeBrowserTarget, selection, gateway, "", "", false)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &browserDecision) != nil ||
		!browserDecision.Native || len(browserDecision.AllowedOrigins) != 1 || browserDecision.AllowedOrigins[0] != selection.BrowserOrigin ||
		f.selection.WebConsoleSessionID != selection.WebConsoleSessionID || f.selection.ThreadID != selection.ThreadID {
		t.Fatalf("browser share = %d %s", response.Code, response.Body)
	}
	bare := browserTargetAuthorizationRequest{TargetID: browser}
	if response := invoke(h.AuthorizeBrowserTarget, bare, identity.Principal{}, cliutil.HeaderWorkspaceTargetCredential, browserGrantReceiptHeader, true); (response.Code != http.StatusForbidden && response.Code != http.StatusUnauthorized) || f.verifications != 0 {
		t.Fatalf("mixed credentials accepted: %d", response.Code)
	}
	if response := invoke(h.AuthorizeBrowserTarget, bare, identity.Principal{}, cliutil.HeaderWorkspaceTargetCredential, browserGrantReceiptHeader, false); response.Code != http.StatusOK || f.verifications != 1 {
		t.Fatalf("current browser credential refused: %d", response.Code)
	}

	statusBody := map[string]any{
		"target_id": browser, "run_id": f.decision.RunID, "owner_key": f.decision.OwnerKey,
		"grant_receipt": f.decision.GrantReceipt, "expires_at": f.decision.ExpiresAt,
	}
	f.active = false
	if response := invoke(h.NativeBrowserTargetStatus, statusBody, identity.Principal{}, "", "", false); response.Code != http.StatusOK ||
		response.Body.String() != "{\"active\":false}\n" {
		t.Fatalf("definitive browser inactivity not projected: %d %s", response.Code, response.Body)
	}
	statusBody["target_id"] = uuid.New()
	if response := invoke(h.NativeBrowserTargetStatus, statusBody, identity.Principal{}, "", "", false); response.Code != http.StatusForbidden {
		t.Fatalf("foreign status selector accepted: %d", response.Code)
	}

	f.decision.Kind, f.decision.TargetID = "device", "android-0123456789abcdef"
	device := map[string]string{"target_id": f.decision.TargetID}
	if response := invoke(h.AuthorizeDeviceTarget, device, identity.Principal{}, cliutil.HeaderWorkspaceTargetCredential, deviceTargetGrantHeader, false); response.Code != http.StatusOK || f.verifications != 2 {
		t.Fatalf("current device credential refused: %d", response.Code)
	}
	deviceStatus := orchestration.DeviceTargetAuthorization{
		TargetID: f.decision.TargetID, RunID: f.decision.RunID,
		OwnerKey: f.decision.OwnerKey, GrantReceipt: f.decision.GrantReceipt, ExpiresAt: f.decision.ExpiresAt,
	}
	if response := invoke(statusMux.ServeHTTP, deviceStatus, identity.Principal{}, "", "", false); response.Code != http.StatusOK ||
		response.Body.String() != "{\"active\":false}\n" {
		t.Fatalf("definitive device inactivity not projected: %d %s", response.Code, response.Body)
	}
}

func TestNativeTargetVerificationDoesNotAdmitOtherOperations(t *testing.T) {
	for _, request := range []struct {
		name, method, path, ambientHeader string
	}{
		{"wrong path", http.MethodPost, "/api/v1/authorizations/standing-grants", ""},
		{"wrong method", http.MethodPatch, browserTargetAuthorizePath, ""},
		{"ordinary run credential", http.MethodPost, deviceTargetAuthorizePath, cliutil.HeaderAgentIdentityToken},
		{"ambient authorization", http.MethodPost, browserTargetAuthorizePath, "Authorization"},
		{"ambient cookie", http.MethodPost, browserTargetAuthorizePath, "Cookie"},
	} {
		t.Run(request.name, func(t *testing.T) {
			r := httptest.NewRequest(request.method, request.path, nil)
			r.Header.Set(cliutil.HeaderWorkspaceTargetCredential, "aquila-native-target:v1:test")
			if request.ambientHeader != "" {
				r.Header.Set(request.ambientHeader, "ambient-credential")
			}
			w := httptest.NewRecorder()
			AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("dedicated target credential reached an unrelated operation")
			})).ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Fatalf("status = %d", w.Code)
			}
		})
	}
}
