package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	"web-console/internal/sessionstore"
	"web-console/internal/workspaceactor"
)

func TestConversationTargetRestoresConfirmedSharesInFreshGateway(t *testing.T) {
	const owner = "conversation-fixture-owner"
	browserID, deviceID, wrongID := uuid.New(), "android-fixture", uuid.New()
	runID := uuid.New()
	sessionA, sessionB, sessionC := uuid.NewString(), uuid.NewString(), uuid.NewString()
	path := filepath.Join(t.TempDir(), "console.db")
	newGateway := func() (*sql.DB, *workspaceTargetActors, *mux.Router) {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		require.NoError(t, initSchema(t.Context(), db))
		actors := &workspaceTargetActors{bindings: workspaceactor.New(db), sessions: sessionstore.NewSQL(db)}
		router := mux.NewRouter()
		router.HandleFunc(workspaceConversationTargetPath, actors.conversationTarget).Methods(http.MethodGet)
		return db, actors, router
	}
	db, actors, router := newGateway()
	t.Cleanup(func() { _ = db.Close() })
	for id, label := range map[string]string{sessionA: "Browser planning", sessionB: "Device investigation", sessionC: "Unjoined session"} {
		require.NoError(t, actors.sessions.Save(t.Context(), sessionstore.Metadata{ID: id, Owner: owner, DisplayLabel: label, Created: time.Now()}))
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		forged := []map[string]string{{"id": sessionC, "label": "Unverified provider label"}}
		if r.URL.Path == browserTargetsPath || r.URL.Path == deviceTargetsPath {
			_ = json.NewEncoder(w).Encode(map[string]any{"targets": []any{
				nil,
				map[string]any{"id": browserID, "attached_conversations": forged},
				map[string]any{"id": deviceID, "attached_conversations": forged},
			}})
			return
		}
		pieces := strings.Split(r.URL.Path, "/")
		target, action := pieces[len(pieces)-2], pieces[len(pieces)-1]
		if target == wrongID.String() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if action == "state" && target == deviceID {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		confirmedRun := runID
		if action == "share" && target == "android-mismatched" {
			confirmedRun = uuid.New()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": target, "driver": "agent", "agent_run_id": confirmedRun, "attached_conversations": forged})
	}))
	defer provider.Close()
	resolve := func(context.Context) (string, error) { return provider.URL, nil }
	mountProviderRoutes := func(router *mux.Router, actors *workspaceTargetActors) {
		(&browserTargetsProxy{resolve: resolve, client: provider.Client(), actors: actors,
			authorizeHandoff: func(_ context.Context, target uuid.UUID, _ browserTargetHandoffSelection) (browserTargetDecision, error) {
				return browserTargetDecision{TargetID: target, RunID: runID}, nil
			}}).mount(router)
		(&deviceTargetsProxy{resolve: resolve, client: provider.Client(), actors: actors,
			authorizeTurn: func(_ context.Context, target string, _ browserTargetHandoffSelection) (deviceTargetDecision, error) {
				return deviceTargetDecision{TargetID: target, RunID: runID}, nil
			}}).mount(router)
	}
	mountProviderRoutes(router, actors)
	human := identity.Principal{Kind: identity.ActorHuman, Subject: owner, Verified: true, Source: identity.SourcePersonalLocal,
		Scopes: []string{"web-console:read", "web-console:write"}}
	call := func(method, apiPath, body, origin string, principal identity.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://console.test"+apiPath, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		return res
	}
	lookup := func(id string, principal identity.Principal, origin string) *httptest.ResponseRecorder {
		return call(http.MethodGet, "/api/v1/workspace/sessions/"+id+"/target", "", origin, principal)
	}
	share := func(provider, target, session, action string) *httptest.ResponseRecorder {
		return call(http.MethodPost, "/api/v1/"+provider+"/targets/"+target+"/"+action,
			`{"control_id":"fixture-epoch","web_console_session_id":"`+session+`","run_id":"`+runID.String()+`"}`, "http://console.test", human)
	}
	expectTarget := func(session, provider, target string) {
		t.Helper()
		res := lookup(session, human, "")
		require.Equal(t, http.StatusOK, res.Code)
		require.JSONEq(t, `{"target":{"provider":"`+provider+`","id":"`+target+`"}}`, res.Body.String())
	}
	expectAttachments := func(path, target string, principal identity.Principal, expected ...workspaceTargetConversation) {
		t.Helper()
		type view struct {
			ID          string                        `json:"id"`
			Attachments []workspaceTargetConversation `json:"attached_conversations"`
		}
		res := call(http.MethodGet, path, "", "", principal)
		require.Equal(t, http.StatusOK, res.Code)
		if strings.HasSuffix(path, "/targets") {
			var inventory struct{ Targets []view }
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &inventory))
			for _, entry := range inventory.Targets {
				if entry.ID == target {
					require.ElementsMatch(t, expected, entry.Attachments)
					return
				}
			}
			t.Fatalf("target %q missing from inventory", target)
		}
		var entry view
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &entry))
		require.Equal(t, target, entry.ID)
		require.ElementsMatch(t, expected, entry.Attachments)
	}
	browserConversation := workspaceTargetConversation{ID: sessionA, Label: "Browser planning"}
	deviceConversation := workspaceTargetConversation{ID: sessionB, Label: "Device investigation"}
	require.Equal(t, http.StatusOK, share("browser", browserID.String(), sessionA, "share").Code)
	require.Equal(t, http.StatusOK, share("device", deviceID, sessionB, "share").Code)
	require.Equal(t, http.StatusForbidden, share("browser", wrongID.String(), sessionA, "share").Code)
	require.Equal(t, http.StatusOK, share("device", "android-mismatched", sessionA, "share").Code)
	require.Equal(t, http.StatusOK, share("device", deviceID, sessionA, "return").Code)
	expectTarget(sessionA, "browser", browserID.String())
	expectTarget(sessionB, "device", deviceID)
	expectAttachments(browserTargetsPath, browserID.String(), human, browserConversation)
	expectAttachments(browserTargetsPath, deviceID, human)
	expectAttachments(deviceTargetsPath, deviceID, human, deviceConversation)
	expectAttachments(browserTargetsPath+"/"+browserID.String()+"/state", browserID.String(), human, browserConversation)
	res := lookup(sessionC, human, "")
	require.Equal(t, http.StatusOK, res.Code)
	require.JSONEq(t, `{"target":null}`, res.Body.String())

	require.NoError(t, db.Close())
	db, actors, router = newGateway()
	mountProviderRoutes(router, actors)
	expectTarget(sessionA, "browser", browserID.String())
	expectTarget(sessionB, "device", deviceID)
	stale := call(http.MethodGet, "/api/v1/device/targets/"+deviceID+"/state", "", "", human)
	require.Equal(t, http.StatusNotFound, stale.Code)
	require.Equal(t, http.StatusOK, share("browser", browserID.String(), sessionB, "share").Code)
	expectTarget(sessionB, "browser", browserID.String())
	expectTarget(sessionA, "browser", browserID.String())
	expectAttachments(browserTargetsPath, browserID.String(), human, browserConversation, deviceConversation)
	expectAttachments(deviceTargetsPath, deviceID, human)

	other := human
	other.Subject = "other-fixture-owner"
	expectAttachments(browserTargetsPath, browserID.String(), other)
	expectAttachments(browserTargetsPath+"/"+browserID.String()+"/state", browserID.String(), other)
	require.Equal(t, http.StatusNotFound, lookup(sessionA, other, "").Code)
	require.Equal(t, http.StatusNotFound, lookup(uuid.NewString(), human, "").Code)
	require.Equal(t, http.StatusForbidden, lookup(sessionA, human, "https://another.example").Code)
	agent := human
	agent.Kind = identity.ActorAgent
	require.Equal(t, http.StatusForbidden, lookup(sessionA, agent, "").Code)
	unscoped := human
	unscoped.Scopes = nil
	require.Equal(t, http.StatusForbidden, lookup(sessionA, unscoped, "").Code)
	require.NoError(t, actors.sessions.MarkArchived(t.Context(), sessionA, time.Now(), "fixture archive"))
	require.Equal(t, http.StatusNotFound, lookup(sessionA, human, "").Code)
	expectAttachments(browserTargetsPath, browserID.String(), human, deviceConversation)
	require.NoError(t, actors.sessions.Delete(t.Context(), sessionB))
	require.Equal(t, http.StatusNotFound, lookup(sessionB, human, "").Code)
	expectAttachments(browserTargetsPath, browserID.String(), human)
}
