package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/servicetoken"

	"web-console/internal/sessionstore"
	"web-console/internal/workspaceactor"
)

func TestWorkspaceTargetActorsAfterFinalizedRun(t *testing.T) {
	for _, provider := range []string{"browser", "device"} {
		t.Run(provider, func(t *testing.T) {
			const owner = "operator"
			const other = "other-operator"
			ownerKey := fmt.Sprintf("%x", sha256.Sum256([]byte(owner)))
			target, otherTarget := uuid.NewString(), uuid.NewString()
			runA, runB, legacyRun := uuid.New(), uuid.New(), uuid.New()
			labelA, labelB := "Aquila agent A", agentDisplayName("codex")
			if labelB == "" {
				t.Fatal("Codex is missing from the harness catalog")
			}
			metaA := sessionstore.Metadata{ID: uuid.NewString(), Owner: owner, AgentType: sessionstore.AgentCodex,
				DisplayLabel: labelA, NativeThreadID: "thread-a", Created: time.Now(), Origin: sessionstore.OriginUI,
				LaunchMode: sessionstore.LaunchModeCodexAppServer, ControlMode: sessionstore.ControlModeNativeCapable, NativeOwner: "generation-a"}
			metaB := metaA
			metaB.ID, metaB.DisplayLabel, metaB.NativeThreadID, metaB.NativeOwner = uuid.NewString(), "", "thread-b", "generation-b"
			path := filepath.Join(t.TempDir(), "console.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := initSchema(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			sessions := sessionstore.NewSQL(db)
			for _, meta := range []sessionstore.Metadata{metaA, metaB} {
				if err := sessions.Save(t.Context(), meta); err != nil {
					t.Fatal(err)
				}
			}
			resolver := newWebConsoleBrowserPaneReceiptResolver(sessions)
			actors := &workspaceTargetActors{bindings: workspaceactor.New(db), sessions: sessions}
			resolver.tokens = webConsoleBrowserPaneRole.NewTokens("web-console", func(context.Context) (string, error) {
				return "fixture-credential", nil
			}, servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
				return servicetoken.Exchanged{AccessToken: "fixture", ExpiresAt: time.Now().Add(time.Minute),
					Subject: webConsoleBrowserPaneRole.Principal("web-console"), Audience: webConsoleBrowserPaneRole.Audience,
					Scopes: []string{webConsoleBrowserPaneRole.Scope}}, nil
			}))
			authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Owner   string `json:"owner_subject"`
					Target  string `json:"target_id"`
					Session string `json:"web_console_session_id"`
					Thread  string `json:"thread_id"`
					Native  bool   `json:"native"`
					Origin  string `json:"browser_origin"`
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil || request.Owner != owner || request.Target != target || !request.Native ||
					r.URL.Path != "/api/v1/"+provider+"/targets/authorize" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Error("invalid native authority request")
					http.Error(w, "invalid grant", http.StatusForbidden)
					return
				}
				run := runA
				if request.Session == metaB.ID && request.Thread == metaB.NativeThreadID {
					run = runB
				} else if request.Session != metaA.ID || request.Thread != metaA.NativeThreadID {
					t.Error("authority did not get a verified conversation and thread")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"target_id": target, "run_id": run, "owner_key": ownerKey,
					"grant_receipt": "grant-private", "expires_at": time.Now().Add(time.Minute), "native": true,
					"invocation_started_at": time.Now().Add(-time.Second), "allowed_origins": []string{request.Origin}})
			}))
			defer authority.Close()
			resolver.resolve = func(context.Context) (string, error) { return authority.URL, nil }

			var active atomic.Value
			active.Store(uuid.Nil)
			var interrupted atomic.Value
			interrupted.Store("")
			var conflict atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				parts := strings.Split(r.URL.Path, "/")
				id, action := parts[len(parts)-2], parts[len(parts)-1]
				w.Header().Set("Content-Type", "application/json")
				if action == "history" {
					checkpoints := []map[string]any{
						{"id": "first", "agent_run_id": runA, "actor_label": "untrusted", "actor_session_id": "untrusted"},
						{"id": "legacy", "agent_run_id": legacyRun, "actor_label": "untrusted", "actor_session_id": "untrusted"},
						{"id": "last", "agent_run_id": runB},
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"checkpoints": checkpoints})
					return
				}
				if action == "share" || action == "return" {
					if conflict.Load() {
						w.WriteHeader(http.StatusConflict)
						return
					}
					var handoff struct {
						Decision struct {
							RunID uuid.UUID `json:"run_id"`
						} `json:"decision"`
					}
					if json.NewDecoder(r.Body).Decode(&handoff) != nil || handoff.Decision.RunID == uuid.Nil {
						t.Error("provider did not get an authorized run")
					}
					active.Store(handoff.Decision.RunID)
					interrupted.Store("")
				}
				if action == "take-control" {
					interrupted.Store(active.Load().(uuid.UUID).String())
					active.Store(uuid.Nil)
				}
				driver := "agent"
				if active.Load().(uuid.UUID) == uuid.Nil {
					driver = "human"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "url": "https://fixture.example/", "driver": driver,
					"agent_run_id": active.Load(), "actor_label": "untrusted", "actor_session_id": "untrusted",
					"return_to_run_id": interrupted.Load(), "return_actor_label": "untrusted", "return_actor_session_id": "untrusted"})
			}))
			defer upstream.Close()
			newRouter := func(actors *workspaceTargetActors) *mux.Router {
				router := mux.NewRouter()
				resolve := func(context.Context) (string, error) { return upstream.URL, nil }
				if provider == "browser" {
					(&browserTargetsProxy{resolve: resolve, client: upstream.Client(),
						authorizeHandoff: resolver.authorizeTargetHandoff, actors: actors}).mount(router)
				} else {
					(&deviceTargetsProxy{resolve: resolve, client: upstream.Client(),
						authorizeTurn: resolver.authorizeDeviceTargetHandoff, actors: actors}).mount(router)
				}
				return router
			}
			router := newRouter(actors)
			call := func(method, id, action, subject, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "http://console.test/api/v1/"+provider+"/targets/"+id+"/"+action, strings.NewReader(body))
				req.Header.Set("Origin", "http://console.test")
				// The proxy must use the authenticated owner even if the caller tries to spoof this header.
				req.Header.Set("X-"+provider+"-Target-Owner", ownerKey)
				req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman,
					Source: identity.SourcePersonalLocal, Subject: subject, Verified: true, Scopes: []string{"web-console:read", "web-console:write"}}))
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				return res
			}
			share := func(meta sessionstore.Metadata, subject string) *httptest.ResponseRecorder {
				return call(http.MethodPost, target, "share", subject, fmt.Sprintf(`{"control_id":"human-epoch","web_console_session_id":%q}`, meta.ID))
			}
			type targetActors struct {
				Label         string `json:"actor_label"`
				Session       string `json:"actor_session_id"`
				ReturnLabel   string `json:"return_actor_label"`
				ReturnSession string `json:"return_actor_session_id"`
			}
			assertTargetActors := func(res *httptest.ResponseRecorder, want targetActors) {
				t.Helper()
				var got targetActors
				if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &got) != nil || got != want {
					t.Fatalf("actors = %+v, status = %d, want %+v: %s", got, res.Code, want, res.Body)
				}
			}
			if denied := share(metaA, other); denied.Code != http.StatusForbidden {
				t.Fatalf("cross-owner handoff status = %d", denied.Code)
			}
			driverA := targetActors{Label: labelA, Session: metaA.ID}
			assertTargetActors(share(metaA, owner), driverA)
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), driverA)
			assertTargetActors(call(http.MethodGet, target, "state", other, ""), targetActors{})
			assertTargetActors(call(http.MethodGet, otherTarget, "state", owner, ""), targetActors{})

			returnA := targetActors{ReturnLabel: labelA, ReturnSession: metaA.ID}
			assertTargetActors(call(http.MethodPost, target, "take-control", owner, `{"control_id":"agent-epoch"}`), returnA)
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), returnA)
			assertTargetActors(call(http.MethodGet, target, "state", other, ""), targetActors{})
			assertTargetActors(call(http.MethodGet, otherTarget, "state", owner, ""), targetActors{})
			for _, unknownRun := range []string{"not-a-run", legacyRun.String(), ""} {
				interrupted.Store(unknownRun)
				assertTargetActors(call(http.MethodGet, target, "state", owner, ""), targetActors{})
			}
			interrupted.Store(runA.String())
			returnBody := fmt.Sprintf(`{"control_id":"human-epoch","web_console_session_id":%q,"run_id":%q}`, metaA.ID, runA)
			assertTargetActors(call(http.MethodPost, target, "return", owner, returnBody), driverA)
			interrupted.Store(runA.String())
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), driverA)
			interrupted.Store("")
			conflict.Store(true)
			if denied := share(metaB, owner); denied.Code != http.StatusConflict {
				t.Fatalf("provider rejected handoff status = %d", denied.Code)
			}
			if bindings, err := actors.bindings.Sessions(t.Context(), workspaceactor.Target{OwnerKey: ownerKey, Provider: provider, ID: target}, []uuid.UUID{runB}); err != nil || len(bindings) != 0 {
				t.Fatalf("provider rejection recorded attribution: %v, %v", bindings, err)
			}
			conflict.Store(false)
			assertTargetActors(share(metaB, owner), targetActors{Label: labelB, Session: metaB.ID})

			// The provider keeps the historical run IDs after both turns finish.
			// Reopen the database with a fresh gateway and no live AM authority.
			active.Store(uuid.Nil)
			authority.Close()
			if err := sessions.MarkArchived(t.Context(), metaA.ID, time.Now(), "fixture complete"); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			router = newRouter(&workspaceTargetActors{bindings: workspaceactor.New(reopened), sessions: sessionstore.NewSQL(reopened)})
			interrupted.Store(runB.String())
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), targetActors{ReturnLabel: labelB, ReturnSession: metaB.ID})
			interrupted.Store("")
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), targetActors{})
			assertHistory := func(subject, label1, session1, label3, session3 string) {
				t.Helper()
				res := call(http.MethodGet, target, "history", subject, "")
				type entry struct {
					ID      string `json:"id"`
					Label   string `json:"actor_label"`
					Session string `json:"actor_session_id"`
				}
				var history struct{ Checkpoints []entry }
				if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &history) != nil || len(history.Checkpoints) != 3 ||
					history.Checkpoints[0] != (entry{"first", label1, session1}) || history.Checkpoints[1] != (entry{"legacy", "", ""}) ||
					history.Checkpoints[2] != (entry{"last", label3, session3}) {
					t.Fatalf("unexpected retained history for %q: status = %d, body = %s", subject, res.Code, res.Body)
				}
			}
			assertHistory(owner, labelA, metaA.ID, labelB, metaB.ID)
			assertHistory(other, "", "", "", "")
			if err := sessionstore.NewSQL(reopened).SetProvenance(t.Context(), metaB.ID, sessionstore.OriginUI, other, "private conversation"); err != nil {
				t.Fatal(err)
			}
			assertHistory(owner, labelA, metaA.ID, "", "")
			interrupted.Store(runB.String())
			assertTargetActors(call(http.MethodGet, target, "state", owner, ""), targetActors{})
		})
	}
}
