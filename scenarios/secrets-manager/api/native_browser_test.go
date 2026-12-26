package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

// Optional Chrome integration requires Python Playwright and a real Chromium
// executable. Everything from the profile to the authority is disposable.
func TestNativeBrowserExchange(t *testing.T) {
	browser := os.Getenv("PHERKAD_TEST_CHROMIUM")
	if browser == "" {
		t.Skip("set PHERKAD_TEST_CHROMIUM to run the isolated browser exchange")
	}
	for _, variant := range []string{"open", "strict", "private"} {
		t.Run(variant, func(t *testing.T) { browserProfile(t, browser, variant, false) })
	}
}

func browserProfile(t *testing.T, browser, variant string, live bool) {
	mode := PolicyModeStrict
	if variant == "open" {
		mode = PolicyModeOpen
	}
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: mode}, source: "settings"})
	const token = "native-host-test-token"
	t.Setenv("SECRETS_MANAGER_NATIVE_HOST_TOKEN", token)
	api := newAPIServer(nil, NewLogger("browser-fixture"))
	if variant == "strict" {
		mux := http.NewServeMux()
		path, stub := accountsconnect.NewAccountsServiceHandler(authProxyAccountsStub{})
		mux.Handle(path, stub)
		auth := httptest.NewServer(mux)
		defer auth.Close()
		api.handlers.authProxy = &authProxyHandlers{resolver: authProxyResolverStub{url: auth.URL}, doer: auth.Client()}
		t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "access-token")
	}
	handler := api.routes()
	var boundary http.Handler = ownerAuthBoundary(handler, nil, nil)
	if variant == "private" {
		db := openDesktopTestDatabase(t)
		var err error
		boundary, err = isolatedVaultHandler(db, vaultCustody{Key: []byte("01234567890123456789012345678901"), Verifier: os.Getenv(proofHashEnv)})
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("SECRETS_MANAGER_NATIVE_HOST_TOKEN", "")

	}

	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	build := exec.Command("go", "build", "-o", host, ".")
	build.Dir = "../platforms/native-host"
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build host: %s", out)
	}
	events := make(chan string, 8)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if live && serveDriveSite(w, r, events) {
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><form method="post" onsubmit="this.dataset.sent='yes';document.getElementById('greeting').textContent='Hello, Flower';return false"><input autocomplete="username"><input type="password" autocomplete="current-password"><input autocomplete="one-time-code"><button>Sign in</button></form><p id="greeting"></p>`))
	}))
	defer site.Close()
	p := api.handlers.passwordManager.manager
	if variant == "private" {
		p = boundary.(*privateVault).manager
	}
	ctx := t.Context()
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	var atlas VaultItem
	for i := 0; i < 299; i++ {
		record, err := p.createItem(ctx, "local", "personal", "local-owner", "", createItemInput{Type: "login", Name: fmt.Sprintf("Atlas %03d", i), Who: "some_agents", Username: "reader@example.test", URI: "https://atlas.example", Fields: map[string]string{"password": "invented"}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			atlas = record
		}
	}
	item, err := p.createItem(ctx, "local", "personal", "local-owner", "", createItemInput{Type: "login", Name: "Cedar Post", Who: "some_agents", Username: "flower@example.test", URI: site.URL, Fields: map[string]string{"password": "fixture-secret", "totp": "JBSWY3DPEHPK3PXP"}})
	if err != nil {
		t.Fatal(err)
	}
	var sessionID string
	if variant == "strict" && !live {
		// Drive buttons use the same grant and session contracts as the isolated
		// Device Control journey. The executor here records calls without another browser.
		p.SetTrustedBrowserExecutor(&recordingBrowserExecutor{})
		grant, err := p.createGrant(ctx, "local", "local-owner", createGrantInput{
			VaultID: "personal", ItemID: atlas.ID, PrincipalType: "agent", PrincipalID: "juniper", SelectorMode: "current_snapshot", Members: []string{"juniper"}, Operations: []string{"inject"}, Target: atlas.URI, ExpiresAt: time.Now().Add(3 * time.Minute), OneUse: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		ss, err := p.createBrowserSession(ctx, "local", "juniper", browserUseInput{GrantID: grant.ID, ItemID: atlas.ID, Origin: atlas.URI, Account: atlas.Username, DocumentID: "fixture-document", Allowed: []string{"login"}})
		if err != nil {
			t.Fatal(err)
		}
		sessionID = ss.ID
	}
	if variant != "open" {
		for _, fixture := range []struct {
			agent string
			input createAccessRequestInput
		}{
			{"juniper", createAccessRequestInput{Kind: "hands", Origin: atlas.URI, SessionID: sessionID, Reason: "Complete the human check"}},
			{"Nora", createAccessRequestInput{Kind: "money", Reason: "Refund a customer", Proposal: &moneyProposal{Amount: "38.00", Currency: "USD", Purpose: "Refund", Counterparty: "Fixture customer", Reference: "txn-fixture-38"}}},
			{"Pine", createAccessRequestInput{ItemID: atlas.ID, Operation: "use", Reason: "Inspect labels", DurationSec: 900}},
		} {
			if _, err := p.createAccessRequest(ctx, "local", fixture.agent, fixture.input); err != nil {
				t.Fatal(err)
			}
		}
	}
	actor, operation := "Echo", "use"
	if live {
		actor, operation = newPlanetPrincipal("local", "fixture-agent", "north"), "inject"
		if err := p.ensurePlanet(ctx, "local", actor, "fixture-agent", "north"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.namePlanet(ctx, "local", actor, "Echo"); err != nil {
			t.Fatal(err)
		}
	}
	req, err := p.createAccessRequest(ctx, "local", actor, createAccessRequestInput{ItemID: item.ID, Operation: operation, Reason: "Check the inbox", DurationSec: 3600})
	if err != nil {
		t.Fatal(err)
	}
	if variant == "private" {
		if err := p.lock(ctx, "local", "personal", true); err != nil {
			t.Fatal(err)
		}
	}
	if live {
		boundary = observePopupDrive(t, boundary, p, item, req, events)
		t.Setenv("PHERKAD_LIVE_DRIVE", "1")
	}
	server := httptest.NewServer(boundary)
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "xvfb-run", "-a", "python3", "../test/browser_exchange.py", dir, browser, site.URL, variant)
	cmd.Env = append(os.Environ(), "SECRETS_MANAGER_NATIVE_HOST_URL="+server.URL, "FIXTURE_PROOF="+fixturePassphrase)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("exchange: %v %s", err, out)
	} else {
		t.Log(variant, "profile passed 300-item search, approval, revocation, explicit submission, code copy, password generation, save, update, lock, clearing, unlock and side-panel transfer")
	}
}
