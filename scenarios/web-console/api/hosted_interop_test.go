package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestHostedAuthorityInterop(t *testing.T) {
	authority := os.Getenv("TEST_HOSTED_URL")
	if authority == "" {
		t.Skip("launched by LPBS TestHostedWebConsoleInterop")
	}
	if !strings.HasPrefix(authority, "https://localhost:") {
		t.Fatal("expected loopback authority")
	}
	der, err := base64.StdEncoding.DecodeString(os.Getenv("TEST_HOSTED_CERT"))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}}
	defer transport.CloseIdleConnections()
	browser := http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess, Subject: "local-owner", CanonicalSubject: "local-owner", Verified: true, Scopes: []string{"web-console:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	sessions := sessionstore.NewInMemory()
	workspace := uuid.NewString()
	owner := sessionstore.Metadata{ID: workspace, Owner: p.Subject}
	if os.Getenv("HOSTED_BROWSER_FIXTURE") != "" {
		verify := startHostedTerminal(t, ctx, sessions, owner)
		defer verify()
		t.Setenv("HOSTED_WORKSPACE", workspace)
	} else if err := sessions.Save(ctx, owner); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "hosted.enc")
	open := func() credentialclient.Client {
		t.Helper()
		a, err := credentialauthority.OpenEncryptedFile(path, "isolated test fixture")
		if err != nil {
			t.Fatal(err)
		}
		client, err := credentialclient.NewInProcess(credentialclient.InProcessOptions{Authority: a})
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	offline := false
	client := hostedAccountClient{sessions: sessions, authority: authority, transport: transport, token: func(context.Context) (string, error) {
		if offline {
			return "", hostedaccount.ErrUnavailable
		}
		return os.Getenv("TEST_HOSTED_TOKEN"), nil
	}}
	call := func(action, want string) hostedaccount.View {
		t.Helper()
		// Recreate the flow on each call to exercise recovery from the vault.
		f := client.flow("web-console-one", open())
		v, err := f.Run(ctx, workspace, action)
		if want == "unavailable" {
			if err != hostedaccount.ErrUnavailable || v.Summary != nil || v.ApprovalURL != "" {
				t.Fatal("offline disconnect must not expose account data")
			}
			return v
		}
		if err != nil || v.Status != want {
			t.Fatalf("%s got %q want %s: %v", action, v.Status, want, err)
		}
		return v
	}
	interruptDisconnect := func() {
		t.Helper()
		offline = true
		call("disconnect", "unavailable")
		offline = false
		call("resume", "disconnected")
		call("resume", "disconnected")
	}
	for _, decision := range []string{"cancel", "deny", "approve"} {
		v := call("begin", "pending")
		id, ok := strings.CutPrefix(v.ApprovalURL, authority+"/auth/hosted#")
		if !ok || len(id) != 43 {
			t.Fatal("bad approval URL")
		}
		var review struct{ Revision, Scope, Account, Workspace, Installation string }
		consent := func(action string, want int) {
			t.Helper()
			data, _ := json.Marshal(map[string]string{"request_id": id, "action": action, "revision": review.Revision})
			resp, err := browser.Post(authority+"/fixture/consent", "application/json", bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != want {
				t.Fatalf("consent %s: %d want %d", action, resp.StatusCode, want)
			}
			if action == "review" && json.NewDecoder(resp.Body).Decode(&review) != nil {
				t.Fatal("invalid review")
			}
		}
		consent("review", 200)
		if review.Revision == "" || review.Workspace != workspace || review.Account != "buyer@example.invalid" || review.Scope != "account:read" || review.Installation != "machine" {
			t.Fatal("wrong consent")
		}
		if decision == "cancel" {
			interruptDisconnect()
			consent("approve", 409)
			continue
		}
		consent(decision, 204)
		consent("approve", 409)
		if decision == "deny" {
			call("resume", "denied")
			continue
		}
		for range 2 {
			connected := call("resume", "connected")
			if connected.Reference != id[:8] || connected.ApprovalURL != "" {
				t.Fatal("connection lost its approval reference or retained the approval URL")
			}
			if connected.Summary == nil || connected.Summary.BalanceCredits != 9007199254740993 || connected.Summary.PlanTier != "pro" {
				t.Fatal("incorrect account projection")
			}
		}
		interruptDisconnect()
		call("resume", "disconnected")
	}
	checkHostedConnectInterop(t, ctx, authority, workspace, transport, &browser, client, open())
	if os.Getenv("HOSTED_BROWSER_FIXTURE") != "" {
		// The browser drives the real account page against the real account
		// handlers: hosted connect, machine session status, summary and sign-out.
		srv := hostedConsoleServer(authority, transport, sessions, open())
		connect := client
		connect.machine = subscriptionMachine{s: srv}
		flow := connect.flow("web-console-one", srv.credentialClient)
		router := mux.NewRouter()
		router.HandleFunc(hostedAccountRoute, flow.ServeHTTP).Methods(http.MethodPost)
		session := srv.subscriptionSessionModule()
		router.HandleFunc("/api/v1/auth/subscription/session", machineStatus(session.Status)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/auth/subscription/session", srv.subscriptionSignOutHandler).Methods(http.MethodDelete)
		router.HandleFunc("/api/v1/auth/subscription/summary", srv.subscriptionSummaryHandler).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/auth/subscription/access-token", srv.subscriptionAccessTokenHandler).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/business-accounts", srv.businessAccountsHandler).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/business-account-usage", srv.businessAccountUsageHandler).Methods(http.MethodGet)
		console := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
		}))
		defer console.Close()
		browserCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(browserCtx, "python3", "../ui/tests/e2e/hosted-account.py", console.URL, authority)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("browser: %v\n%s", err, out)
		}
		t.Logf("%s", out)
		if on, err := (subscriptionMachine{s: srv}).SignedIn(ctx); err != nil || on {
			t.Fatalf("browser journey left this machine signed in: %v", err)
		}
	}
	if m, err := sessions.Get(ctx, workspace); err != nil || m.Status != sessionstore.StatusLive || m.Owner != p.Subject {
		t.Fatal("disconnect damaged workspace")
	}
}

// Keep one real shell alive across browser process restarts. A fresh subscriber
// must see a computed result from the original shell, not echoed input.
func startHostedTerminal(t *testing.T, ctx context.Context, store sessionstore.Store, owner sessionstore.Metadata) func() {
	t.Helper()
	useIsolatedSessionState(t)
	dir := t.TempDir()
	manager := session.NewManagerWithFactory(defaultPTYFactory)
	manager.SetStore(store)
	pane, err := manager.CreateWithIdentity(ctx, "/bin/sh", 80, 24, "", nil, dir, false, owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Delete(ctx, pane.ID); err != nil {
			t.Error(err)
		}
	})
	probe := func(input, want string) {
		t.Helper()
		sub := pane.Subscribe()
		defer pane.Unsubscribe(sub.OutputCh)
		if err := pane.SendInput(session.InputText(input + "\n")); err != nil {
			t.Fatal(err)
		}
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		var output strings.Builder
		for {
			select {
			case data, ok := <-sub.OutputCh:
				if !ok {
					t.Fatal("terminal closed during hosted account journey")
				}
				output.Write(data)
				if strings.Contains(output.String(), want) {
					return
				}
			case <-timeout.C:
				t.Fatal("terminal did not return expected state")
			}
		}
	}
	probe("wc_counter=41; echo ready-$wc_counter", "ready-41")
	return func() {
		if t.Failed() {
			return
		}
		if live := manager.List(); len(live) != 1 || live[0] != pane {
			t.Fatal("workspace terminal replaced or duplicated")
		}
		probe("echo resumed-$((wc_counter+1))", "resumed-42")
	}
}

// checkHostedConnectInterop connects this machine through the real LPBS
// approval, signs the machine in through LPBS refresh, and disconnects with
// revocation at LPBS.
func checkHostedConnectInterop(t *testing.T, ctx context.Context, authority, workspace string, transport http.RoundTripper, browser *http.Client, client hostedAccountClient, vault credentialclient.Client) {
	t.Helper()
	srv := hostedConsoleServer(authority, transport, client.sessions, vault)
	client.machine = subscriptionMachine{s: srv}
	run := func(action, want string) hostedaccount.View {
		t.Helper()
		v, err := client.flow("web-console-one", vault).RunScope(ctx, workspace, lpbsidentity.HostedScopeConnect, action)
		if err != nil || v.Status != want || v.Scope != lpbsidentity.HostedScopeConnect {
			t.Fatalf("connect %s got %q want %s: %v", action, v.Status, want, err)
		}
		return v
	}
	funding := func() string {
		t.Helper()
		bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		return srv.readCreditFacts(bounded, nil, "").State
	}
	if funding() != fundingSignedOut {
		t.Fatal("machine counted as signed in before approval")
	}
	run("resume", "disconnected")
	pending := run("begin", "pending")
	id, ok := strings.CutPrefix(pending.ApprovalURL, authority+"/auth/hosted#")
	if !ok || len(id) != 43 || pending.Reference != id[:8] || pending.PollAfter != hostedaccount.PollSeconds {
		t.Fatal("bad connect approval destination")
	}
	var review struct{ Revision, Scope, Account, Workspace, Installation, Client string }
	consent := func(action string, want int) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"request_id": id, "action": action, "revision": review.Revision})
		resp, err := browser.Post(authority+"/fixture/consent", "application/json", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("connect consent %s: %d want %d", action, resp.StatusCode, want)
		}
		if action == "review" && json.NewDecoder(resp.Body).Decode(&review) != nil {
			t.Fatal("invalid connect review")
		}
	}
	run("resume", "pending")
	consent("review", 200)
	if review.Scope != lpbsidentity.HostedScopeConnect || review.Client != "web-console" || review.Workspace != workspace || review.Installation != "machine" || review.Account != "buyer@example.invalid" {
		t.Fatalf("wrong connect consent %+v", review)
	}
	consent("approve", 204)
	var connected hostedaccount.View
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(time.Second) {
		v, err := client.flow("web-console-one", vault).RunScope(ctx, workspace, lpbsidentity.HostedScopeConnect, "resume")
		if err == nil && v.Status == "connected" {
			connected = v
			break
		}
		if (err != nil || v.Status != "pending") || time.Now().After(deadline) {
			t.Fatalf("connect resume %q: %v", v.Status, err)
		}
	}
	if connected.Reference != id[:8] || connected.ApprovalURL != "" || connected.Summary != nil {
		t.Fatal("connected view carried more than status and reference")
	}
	if state := funding(); state == fundingSignedOut || state == fundingNotOffered {
		t.Fatalf("credits still %s after connecting", state)
	}
	run("begin", "connected")
	run("disconnect", "disconnected")
	if funding() != fundingSignedOut {
		t.Fatal("machine still signed in after disconnect")
	}
	run("resume", "disconnected")
}

// hostedConsoleServer is a Web Console server whose machine session, summary
// and business-account reads all go to the LPBS fixture over its TLS transport.
func hostedConsoleServer(authority string, transport http.RoundTripper, sessions sessionstore.Store, vault credentialclient.Client) *Server {
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
	resolver := &credentialclient.ConsumerSessionResolver{Credentials: vault, LPBSBaseURL: authority, HTTPClient: client}
	srv := &Server{credentialClient: vault, sessionStore: sessions, subscriptionResolver: resolver, router: mux.NewRouter()}
	srv.entitlements = entitlementclient.NewClient(authority, func(ctx context.Context, base string) (string, error) {
		access, err := resolver.ResolveAt(ctx, base)
		return access.AccessToken, err
	}, client)
	return srv
}
