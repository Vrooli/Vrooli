package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// TestWebPaths serves only a compiled test bundle and the actual password
// manager handlers. Each path gets a fresh memory or temporary SQLite vault. This cannot be
// pointed at a running scenario or an operator's storage.
func TestWebPaths(t *testing.T) {
	out := os.Getenv("PHERKAD_FLOW_OUT")
	if out == "" {
		t.Skip("set PHERKAD_FLOW_OUT for the Chrome acceptance run")
	}
	corpus := filepath.Join(t.TempDir(), "invented-corpus")
	if err := os.WriteFile(corpus, []byte(fmt.Sprintf("%x\n", sha256.Sum256([]byte("invented-exposure")))), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(breachCorpusEnv, corpus)
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "fixture-owner")
	t.Setenv("SECRETS_MANAGER_NOTIFICATION_RECIPIENT", "")
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"})
	if protectedWebFixture() {
		t.Run("shared login without identity", testPublicBrowserDriver)
	}
	dist := os.Getenv("PHERKAD_FLOW_DIST")
	if dist == "" {
		dist = "../ui/dist"
	}
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		t.Fatal(err)
	}
	script := "../test/flow.py"
	paths, err := exec.Command("python3", script, "--list").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SECRETS_MANAGER_VAULT_HTTPS_ORIGIN", "")
	t.Setenv("SECRETS_MANAGER_KEY_ADAPTER", "")
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	var privateJobs []*privateJobFixture
	private := map[string]http.Handler{}
	routes := map[string]http.Handler{}
	for _, path := range strings.Fields(string(paths)) {
		for _, size := range []string{"phone", "wide"} {
			if path == "first" || path == "pair" || path == "lost" {
				handler, err := isolatedVaultHandler(openDesktopTestDatabase(t), vaultCustody{Key: []byte("01234567890123456789012345678901"), Verifier: string(configuredProofHash())})
				if err != nil {
					t.Fatal(err)
				}
				if path == "first" && protectedWebFixture() {
					privateJobs = append(privateJobs, seedPrivateJob(t, handler.(*privateVault).manager))
				}
				private[size+"/"+path], err = privateSite(handler, os.DirFS(dist), server.Listener.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				continue
			}
			router := mux.NewRouter()
			p := seedWebFlow(t, path, router)
			(&passwordManagerHandlers{manager: p}).RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
			routes[size+"/"+path] = ownerAuthBoundary(router, nil, nil)
		}
	}
	files := http.FileServer(http.Dir(dist))
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := private[r.Header.Get("X-Test-Flow")]; h != nil {
			h.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			target := routes[r.Header.Get("X-Test-Flow")]
			if target == nil {
				http.NotFound(w, r)
				return
			}
			target.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		if filepath.Ext(r.URL.Path) != "" {
			files.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dist, "index.html"))
	})
	server.Start()
	cmd := exec.CommandContext(t.Context(), "python3", script, server.URL, out)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	verifyPrivateJobs(t, privateJobs)
}

func seedWebFlow(t *testing.T, path string, router *mux.Router) *PasswordManager {
	t.Helper()
	p := newPasswordManager(nil)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
	}
	if path == "dial" || path == "key" {
		p = newPasswordManager(openWorkspaceSecurityDB(t))
		check(p.lock(ctx, "local", "personal", false))
		p.providerTransport = flowKeyProvider{}
		input := createItemInput{Name: "Search", Type: "api_credential", URI: "https://provider.invalid", Username: "invented", Who: "some_agents", Fields: map[string]string{"token": "EXAMPLE-9Qm2"}}
		record, err := p.prepareItem("local", "personal", input)
		check(err)
		// Share adapter configuration across disposable databases, never records.
		record.Meta.ID = "7c487a09-a4d4-4452-b608-9c338de28af0"
		record.Ciphertext, err = p.encrypt("personal", record.Meta.ID, input.Fields)
		check(err)
		check(insertItem(ctx, p.db, record))
		config, err := json.Marshal(keyAdapter{Workspace: "local", Vault: "personal", Item: record.Meta.ID, Account: input.Username, Origin: input.URI, Issue: "/issue", Inspect: "/inspect"})
		check(err)
		t.Setenv("SECRETS_MANAGER_KEY_ADAPTER", string(config))
		return p
	}
	if path == "leak" {
		t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", "https://invented.test")
		t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "required")
		p = newPasswordManager(openWorkspaceSecurityDB(t))
		p.SetTrustedBrowserExecutor(&inventedAccountSite{accepted: "invented-exposure", code: "483117"})
		check(p.lock(ctx, "local", "personal", false))
	}
	actor := newPlanetPrincipal("local", "echo", "release")
	check(p.ensurePlanet(ctx, "local", actor, "echo", "release"))
	_, err := p.namePlanet(ctx, "local", actor, "Echo")
	check(err)
	if path == "crew" {
		for i := 1; i < 40; i++ {
			project := fmt.Sprintf("crew-%d", i%5)
			tool := fmt.Sprintf("tool-%d", i)
			check(p.ensurePlanet(ctx, "local", newPlanetPrincipal("local", tool, project), tool, project))
		}
	}
	ids := map[string]string{}
	for i, name := range []string{"GitHub", "npm", "Notion", "Cloudflare", "Spotify", "North Bank", "Stripe", "Resend", "Netflix", "Netflix", "Search"} {
		input := createItemInput{Name: name, Type: "login", Who: "some_agents", URI: "https://" + strings.ToLower(strings.ReplaceAll(name, " ", "")) + ".example.invalid", Username: "robin@example.invalid", Fields: map[string]string{"password": fmt.Sprintf("invented-%d", i)}}
		if path == "leak" && name == "Notion" {
			input.URI = "https://invented.test"
			input.Username = "invented"
			input.Fields["password"] = "invented-exposure"
		}
		if name == "North Bank" {
			input.Type = "card"
			input.Who = "only_me"
			input.Fields = map[string]string{"number": "4242424242424242"}
		}
		if name == "Stripe" || name == "Search" {
			input.Type = "api_credential"
			input.Fields = map[string]string{"token": "EXAMPLE-9Qm2"}
			input.ActsForYou = name == "Stripe"
		}
		item, err := p.createItem(ctx, "local", "personal", "local-owner", "", input)
		check(err)
		ids[name] = item.ID
	}
	ask := func(input createAccessRequestInput) accessRequest {
		if input.Reason == "" {
			input.Reason = "Publish version 7"
		}
		req, err := p.createAccessRequest(ctx, "local", actor, input)
		check(err)
		return req
	}
	answer := func(req accessRequest, status string) {
		_, err := p.decideJob(ctx, "local", "local-owner", req.ID, req.RequestDigest, status, "", "job")
		check(err)
	}
	places := []accessRequestPlace{{ItemID: ids["GitHub"], Operation: "use"}, {ItemID: ids["npm"], Operation: "use"}, {ItemID: ids["Notion"], Operation: "use"}}
	job := func() accessRequest { return ask(createAccessRequestInput{Places: places[:2]}) }
	money := func() {
		proposal := &moneyProposal{Amount: "12.50", Currency: "USD", Purpose: "Refund", Counterparty: "Test customer", Reference: "txn-fixture"}
		request := ask(createAccessRequestInput{Kind: "money", Reason: "Refund a customer", Proposal: proposal})
		router.HandleFunc("/api/v1/test-simulate", func(w http.ResponseWriter, r *http.Request) {
			_, err := p.consumeReceipt(r.Context(), "local", actor, request.ID, request.RequestDigest, proposal, "simulated")
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}).Methods(http.MethodPost)
	}
	switch path {
	case "answer", "refuse", "always", "login_ask", "lock", "phrase", "away", "plain":
		job()
	case "push":
		ask(createAccessRequestInput{Places: places[2:], Reason: "Earlier deadline", DurationSec: 120})
		target := ask(createAccessRequestInput{Places: places[:2], Reason: "Review this invitation", DurationSec: 3600})
		sink := &jobNoticeRecorder{recipient: "operator"}
		check(sendJobNotice(ctx, sink, "Bearer fixture", "operator", "https://example.invalid/access", target))
		link := sink.sent.Msg.Notice.ContextUrl
		router.HandleFunc("/api/v1/test-reminder", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, map[string]string{"link": link})
		}).Methods(http.MethodGet)
	case "knock":
		// Deliver a real request after Home has loaded, without waiting on a
		// real agent or contacting the operator's notification service.
		router.HandleFunc("/api/v1/test-arrival", func(w http.ResponseWriter, r *http.Request) {
			_, err := p.createAccessRequest(r.Context(), "local", actor, createAccessRequestInput{Places: places[:2], Reason: "Publish version 7"})
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}).Methods(http.MethodPost)
	case "out", "lockout", "replay", "replay_end":
		answer(job(), "approved")
	case "replay_no":
		expired := ask(createAccessRequestInput{Places: places[2:]})
		expired.ExpiresAt = time.Now().Add(-time.Second)
		p.requests[expired.ID] = expired
		_, err := p.getAccessRequest(ctx, "local", expired.ID)
		check(err)
	case "money", "asks":
		money()
	case "account", "lack":
		registerAccountJourney(t, p, router, path, ask)
	case "hands":
		registerWebHandoff(t, p, router, actor, ask)
	case "odd", "odd_ok":
		old := job()
		answer(old, "denied")
		ask(createAccessRequestInput{Kind: "odd", RefusedID: old.ID, Reason: "Review refused visit"})
	case "changed":
		old := job()
		answer(old, "approved")
		ask(createAccessRequestInput{Places: places, ReplacesID: old.ID})
	case "queue", "allclear":
		job()
		money()
		ask(createAccessRequestInput{Kind: "hands", Origin: "https://example.invalid"})
		ask(createAccessRequestInput{Kind: "new_account", Origin: "https://hetzner.example.invalid", Username: "robin@example.invalid"})
	case "tonight":
		ask(createAccessRequestInput{Kind: "tonight", DurationSec: 14400, Places: places[:1], Reason: "Run the nightly release"})
	}
	if path == "push" || path == "lock" || path == "lockout" || path == "phrase" {
		check(p.lock(ctx, "local", "personal", true))
	}
	return p
}

// The transport is deliberately closed. No request can reach a real issuer.
type flowKeyProvider struct{}

func (flowKeyProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "provider.invalid" {
		return nil, errAccessDenied
	}
	switch r.URL.Path {
	case "/inspect":
		scopes := []string{"read", "write"}
		switch r.Header.Get("Authorization") {
		case "Bearer EXAMPLE-9Qm2", "Bearer invented-replacement":
		case "Bearer invented-reader":
			scopes = []string{"read"}
		default:
			return nil, errAccessDenied
		}
		return providerFixtureResponse(keyInspection{Account: "invented", Active: true, Scopes: scopes})
	case "/issue":
		var body struct {
			Account string
			Scopes  []string
		}
		if r.Method != "POST" || r.Header.Get("Idempotency-Key") == "" || r.Header.Get("Authorization") != "Bearer EXAMPLE-9Qm2" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Account != "invented" {
			return nil, errAccessDenied
		}
		token := "invented-replacement"
		if len(body.Scopes) == 1 && body.Scopes[0] == "read" {
			token = "invented-reader"
		}
		return providerFixtureResponse(map[string]string{"token": token})
	}
	return nil, errAccessDenied
}

func providerFixtureResponse(body any) (*http.Response, error) {
	reply := httptest.NewRecorder()
	if err := json.NewEncoder(reply).Encode(body); err != nil {
		return nil, err
	}
	return reply.Result(), nil
}
