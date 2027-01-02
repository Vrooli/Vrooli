package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/servicetoken"

	"web-console/internal/sessionstore"
)

func TestBrowserTargetHandoffResolvesOwnedThreadAndRejectsMismatchedDecision(t *testing.T) {
	target, run := uuid.New(), uuid.New()
	invocation := time.Now().UTC().Add(-time.Minute)
	owner := sha256.Sum256([]byte("operator"))
	metadata := sessionstore.Metadata{ID: "owned-session", Owner: "operator",
		Status: sessionstore.StatusLive, NativeThreadID: "verified-thread"}
	resolver := newWebConsoleBrowserPaneReceiptResolver(browserPaneTestSessionStore{meta: metadata})
	resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) {
		return "test-service-credential", nil
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{
			AccessToken: "test-delegation-token", ExpiresAt: time.Now().Add(time.Hour),
			Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience,
			Scopes: []string{webConsoleBrowserPaneRole.Scope},
		}, nil
	}))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/api/v1/browser/targets/authorize" || r.Header.Get("Authorization") != "Bearer test-delegation-token" ||
			request["target_id"] != target.String() || request["owner_subject"] != metadata.Owner ||
			request["thread_id"] != metadata.NativeThreadID || request["web_console_session_id"] != metadata.ID {
			t.Error("authority call did not use the selected target and live metadata")
		}
		decision := browserTargetDecision{TargetID: target, RunID: run, OwnerKey: hex.EncodeToString(owner[:]),
			GrantReceipt: "private-test-grant", ExpiresAt: time.Now().Add(time.Minute), InvocationStartedAt: invocation}
		if request["run_id"] != uuid.Nil.String() {
			decision.TargetID = uuid.New()
		}
		_ = json.NewEncoder(w).Encode(decision)
	}))
	defer upstream.Close()
	resolver.resolve = func(context.Context) (string, error) { return upstream.URL, nil }
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: metadata.Owner, Verified: true, Source: identity.SourcePersonalLocal,
	})
	selection := browserTargetHandoffSelection{SessionID: metadata.ID}
	decision, err := resolver.authorizeTargetHandoff(ctx, target, selection)
	if err != nil || decision.RunID != run || decision.TargetID != target || !decision.InvocationStartedAt.Equal(invocation) {
		t.Fatalf("valid handoff: %v", err)
	}
	selection.SessionID = "unowned"
	if _, err := resolver.authorizeTargetHandoff(ctx, target, selection); err == nil {
		t.Fatal("unowned conversation accepted")
	}
	selection.SessionID, selection.RunID = metadata.ID, run
	if _, err := resolver.authorizeTargetHandoff(ctx, target, selection); err == nil {
		t.Fatal("mismatched trusted decision accepted")
	}
}

func TestNativeHandoffUsesOwnedProviderCurrentOrigin(t *testing.T) {
	target, run := uuid.New(), uuid.New()
	meta := sessionstore.Metadata{
		ID: uuid.NewString(), Owner: "operator", Status: sessionstore.StatusLive,
		Origin: sessionstore.OriginUI, LaunchMode: sessionstore.LaunchModeCodexAppServer,
		ControlMode: sessionstore.ControlModeNativeCapable, NativeThreadID: "thread", NativeOwner: "generation",
	}
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(meta.Owner)))
	active := time.Now().Add(-time.Second)
	var site atomic.Value
	site.Store("https://example.test/campaign?private=data")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/targets/"+target.String()+"/state" || r.Header.Get("X-Browser-Target-Owner") != owner ||
			r.Header.Get("Authorization") != "" {
			t.Error("target origin read was not scoped to the owned target")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": target.String(), "url": site.Load().(string)})
	}))
	defer provider.Close()
	proxy := &browserTargetsProxy{
		resolve: func(context.Context) (string, error) { return provider.URL, nil },
		client:  provider.Client(),
	}
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var selection struct {
			Native bool   `json:"native"`
			Origin string `json:"browser_origin"`
		}
		if json.NewDecoder(r.Body).Decode(&selection) != nil || !selection.Native ||
			selection.Origin != "https://example.test" {
			t.Error("native selection leaked page data or used an unconfirmed origin")
		}
		_ = json.NewEncoder(w).Encode(browserTargetDecision{TargetID: target, RunID: run, OwnerKey: owner,
			Native: true, AllowedOrigins: []string{selection.Origin}, GrantReceipt: "fixture-receipt", InvocationStartedAt: active,
			ExpiresAt: active.Add(time.Minute)})
	}))
	defer am.Close()
	resolver := newWebConsoleBrowserPaneReceiptResolver(browserPaneTestSessionStore{meta: meta})
	resolver.resolve = func(context.Context) (string, error) { return am.URL, nil }
	resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) {
		return "fixture-credential", nil
	}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Minute),
			Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience,
			Scopes: []string{webConsoleBrowserPaneRole.Scope}}, nil
	}))
	selection := browserTargetHandoffSelection{SessionID: meta.ID, providerOrigin: func(ctx context.Context) (string, error) {
		return proxy.currentBrowserTargetOrigin(ctx, target, owner)
	}}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: meta.Owner,
		Verified: true, Source: identity.SourcePersonalLocal})
	if got, err := resolver.authorizeTargetHandoff(ctx, target, selection); err != nil || !got.Native {
		t.Fatalf("origin verified handoff returned %+v, %v", got, err)
	}
	site.Store("about:blank")
	if _, err := resolver.authorizeTargetHandoff(ctx, target, selection); !errors.Is(err, errNativeBrowserNeedsOrigin) {
		t.Fatalf("blank tab handoff error = %v", err)
	}
}

func TestBrowserHandoffRefusalRecovery(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		want   error
	}{
		{403, "native_target_refused", errBrowserRunUnavailable},
		{403, "browser_target_run_binding_refused", errBrowserRunUnavailable},
		{403, "browser_target_run_policy_refused", nil},
		{503, "native_target_authority_unavailable", errBrowserAuthorityUnavailable},
	} {
		recorder := httptest.NewRecorder()
		recorder.WriteHeader(tc.status)
		_ = json.NewEncoder(recorder).Encode(map[string]string{"error": tc.code})
		got := browserHandoffRefusal(recorder.Result())
		if got == nil || (tc.want != nil && got != tc.want) || (tc.want == nil && (got == errBrowserRunUnavailable || got == errBrowserAuthorityUnavailable)) {
			t.Errorf("%s: %v", tc.code, got)
		}
	}
}
