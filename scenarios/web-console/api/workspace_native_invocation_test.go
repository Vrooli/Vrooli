package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	"web-console/backends/codex"
	"web-console/internal/sessionstore"
)

type workspaceInvocationTestStore struct {
	sessionstore.Store
	meta sessionstore.Metadata
}

func (s *workspaceInvocationTestStore) Get(context.Context, string) (sessionstore.Metadata, error) {
	return s.meta, nil
}

func TestWorkspaceNativeInvocationRequiresAgentManagerAndExactOwnerGeneration(t *testing.T) {
	id := uuid.NewString()
	meta := sessionstore.Metadata{ID: id, Status: sessionstore.StatusLive, Origin: sessionstore.OriginUI,
		LaunchMode: sessionstore.LaunchModeCodexAppServer, ControlMode: sessionstore.ControlModeNativeCapable,
		Owner: "workspace-owner", NativeOwner: "generation", NativeThreadID: "verified-thread"}
	store := &workspaceInvocationTestStore{meta: meta}
	active := codex.WorkspaceInvocation{TurnID: "turn", Process: cliutil.ProcessBinding{PID: 22, UID: 1000,
		Start: "start", Boot: "boot", Cgroup: "group"}}
	mutated := false
	readCount := 0
	reader := func(_ context.Context, selected sessionstore.Metadata) (codex.WorkspaceInvocation, error) {
		readCount++
		if selected.ID != id || selected.NativeThreadID != meta.NativeThreadID {
			t.Fatalf("untrusted session selector used: %+v", selected)
		}
		if mutated {
			store.meta.NativeOwner = "replacement-generation"
		}
		return active, nil
	}
	handler := workspaceNativeInvocationHandler(store, reader)
	exact := identity.Principal{Verified: true, Source: identity.SourceScenarioAuthenticator,
		Kind: identity.ActorService, Subject: "agent-manager", Scopes: []string{"web-console:read"}}
	call := func(principal identity.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/?thread_id=foreign&pid=900", nil)
		req = mux.SetURLVars(req, map[string]string{"id": id})
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	other := exact
	other.Subject = "other-service"
	loopback := exact
	loopback.Source = identity.SourcePersonalLocal
	for _, denied := range []identity.Principal{other, loopback, {Kind: identity.ActorHuman, Subject: "workspace-owner", Verified: true, Scopes: exact.Scopes}} {
		if response := call(denied); response.Code != http.StatusForbidden || readCount != 0 ||
			response.Header().Get(workspaceNativeInvocationProtocolHeader) != "" {
			t.Fatalf("refusal = %d, reads = %d", response.Code, readCount)
		}
	}
	response := call(exact)
	var proof workspaceNativeInvocation
	if err := json.Unmarshal(response.Body.Bytes(), &proof); err != nil || response.Code != http.StatusOK ||
		response.Header().Get(workspaceNativeInvocationProtocolHeader) != "1" ||
		response.Header().Get("Cache-Control") != "no-store" || proof.SessionID != id || proof.Owner != meta.Owner ||
		proof.ThreadID != meta.NativeThreadID || proof.Generation != meta.NativeOwner || proof.TurnID != active.TurnID ||
		proof.Process == nil || *proof.Process != active.Process {
		t.Fatalf("invocation proof = %d %s", response.Code, response.Body)
	}
	mutated = true
	if response := call(exact); response.Code != http.StatusConflict || response.Header().Get(workspaceNativeInvocationProtocolHeader) != "1" {
		t.Fatalf("superseded process advertised: %d", response.Code)
	}
	store.meta.ArchivedAt = time.Now()
	if response := call(exact); response.Code != http.StatusNotFound || response.Header().Get(workspaceNativeInvocationProtocolHeader) != "1" {
		t.Fatalf("missing owner verdict = %d", response.Code)
	}
}

func TestWorkspaceNativeInvocationDistinguishesRecoveryFromReplacement(t *testing.T) {
	id := uuid.NewString()
	meta := sessionstore.Metadata{ID: id, Status: sessionstore.StatusLive, Origin: sessionstore.OriginUI,
		LaunchMode: sessionstore.LaunchModeCodexAppServer, ControlMode: sessionstore.ControlModeNativeCapable,
		Owner: "workspace-owner", NativeOwner: "generation", NativeThreadID: "verified-thread"}
	registry := &managedCodexRegistry{entries: map[string]managedCodexEntry{}}
	if _, err := registry.readWorkspaceInvocation(context.Background(), meta); !errors.Is(err, codex.ErrClosed) {
		t.Fatalf("recovering owner verdict = %v", err)
	}
	entry := managedCodexEntry{owner: &codex.ManagedOwner{}, retiring: true}
	entry.session.NativeOwner = "replacement"
	registry.entries[id] = entry
	if _, err := registry.readWorkspaceInvocation(context.Background(), meta); !errors.Is(err, codex.ErrClosed) {
		t.Fatalf("retiring owner verdict = %v", err)
	}
	entry.retiring = false
	registry.entries[id] = entry
	if _, err := registry.readWorkspaceInvocation(context.Background(), meta); !errors.Is(err, codex.ErrGenerationChanged) {
		t.Fatalf("changed owner verdict = %v", err)
	}
}
