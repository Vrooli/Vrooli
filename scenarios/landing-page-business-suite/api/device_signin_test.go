package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/nativegrants"
)

type computerVault struct {
	credentialclient.Client
	mu     sync.Mutex
	values map[string]string
}

func (v *computerVault) Status(_ context.Context, identity, field string) (credentialclient.CredentialStatus, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return credentialclient.CredentialStatus{ProviderState: "available", Configured: v.values[identity+"/"+field] != ""}, nil
}

func (v *computerVault) Resolve(_ context.Context, identity, field string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.values[identity+"/"+field], nil
}

func (v *computerVault) Provision(_ context.Context, r credentialclient.ProvisionRequest) (credentialclient.ProvisionResponse, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.values[r.Identity+"/"+r.Field] = r.Value
	return credentialclient.ProvisionResponse{}, nil
}

func (v *computerVault) Delete(_ context.Context, identity, field string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.values, identity+"/"+field)
	return nil
}

// The computer's own sign-in code against the website's own routes: a code is
// shown, a signed-in person approves it, the computer collects its session.
func TestDeviceSignInFromAnotherDevice(t *testing.T) {
	t.Setenv("EMAIL_FROM_ADDRESS", "account@example.invalid")
	db := setupTestDB(t)
	const email = "buyer@example.invalid"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	auth := administration.NewUserAuthService(administration.UserAuthServiceOptions{Store: db, JWTIssuer: "test", OutboxEnabled: true, BaseURL: "https://fixture.invalid/auth/verify", SenderIdentity: "account@example.invalid"})
	if err := emaildelivery.SeedDefaults(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE email_providers SET enabled=(id='sendgrid')"); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	inbox := &fixtureMailbox{}
	worker := emaildelivery.Worker{DB: db, Adapters: map[string]emaildelivery.Adapter{"sendgrid": inbox}}
	if sent, err := worker.ProcessOnce(ctx); err != nil || !sent {
		t.Fatalf("fixture delivery failed: %v", err)
	}
	login, err := auth.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: inbox.code, BrowserBinding: testBinding})
	if err != nil {
		t.Fatal(err)
	}

	app := setupMinimalAuthServer(t, auth)
	app.emailService = &EmailService{mailer: &emaildelivery.Mailer{DB: db}}
	app.accountSecurityService = accountsecurity.NewService(accountsecurity.Options{LinkNotice: providerLinkNotice(app.emailService, "https://fixture.invalid"), Store: db, Auth: auth, ReauthMaxAge: 15 * time.Minute})
	app.businessAccounts = businessaccount.NewSQLRepository(db)
	app.router = mux.NewRouter()
	app.magicLinkLimiter = NewRateLimiter(5, 15*time.Minute)
	app.authThrottle = administration.NewAuthThrottle(db)
	app.nativeGrants = nativegrants.NewRepository(db)
	registerAuthRoutes(app)
	server := httptest.NewTLSServer(sameOriginGuard(app.router))
	defer server.Close()

	website := func(action, code, revision string) (int, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"action": action, "user_code": code, "revision": revision})
		request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/auth/device/consent", strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+login.Tokens.AccessToken)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		out := map[string]any{}
		data, _ := io.ReadAll(response.Body)
		_ = json.Unmarshal(data, &out)
		return response.StatusCode, out
	}
	computer := func(name string) (*monetization.Account, *computerVault) {
		vault := &computerVault{values: map[string]string{}}
		shared := monetization.NewSupporter(vault, server.URL, t.TempDir()+"/supporter.json")
		shared.Session.HTTPClient = server.Client()
		account := shared.Account("vrooli-onboarding")
		account.OnSignedIn = nil
		account.Computer = func(context.Context) string { return name }
		return account, vault
	}
	settled := func(account *monetization.Account, id string) monetization.SignInState {
		deadline := time.Now().Add(30 * time.Second)
		for account.State(id) == monetization.SignInWaiting && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		return account.State(id)
	}

	account, vault := computer("Studio PC")
	attempt, err := account.Start(ctx, false)
	if err != nil || attempt.Code == "" || attempt.URL != server.URL+"/auth/device" {
		t.Fatalf("start = %+v, %v", attempt, err)
	}
	// Typed however the person types it.
	typed := " " + strings.ToLower(strings.ReplaceAll(attempt.Code, "-", " ")) + " "
	status, shown := website("review", typed, "")
	if status != http.StatusOK || shown["computer"] != "Studio PC" || shown["account"] != email || shown["address"] == "" {
		t.Fatalf("review = %d %v", status, shown)
	}
	if status, _ := website("approve", typed, "not-what-was-shown"); status != http.StatusConflict {
		t.Fatalf("blind approval = %d", status)
	}
	if status, _ := website("approve", typed, shown["revision"].(string)); status != http.StatusNoContent {
		t.Fatalf("approve = %d", status)
	}
	if got := settled(account, attempt.ID); got != monetization.SignInDone {
		t.Fatalf("state = %d", got)
	}
	if standing := account.Standing(ctx); !standing.SignedIn || standing.Email != email {
		t.Fatalf("standing = %+v", standing)
	}
	if status, _ := website("review", attempt.Code, ""); status != http.StatusConflict {
		t.Fatalf("a used code can be reviewed: %d", status)
	}
	var label, method string
	if err := db.QueryRow(`SELECT user_agent, auth_method FROM user_sessions WHERE user_agent='Studio PC' AND NOT revoked ORDER BY created_at DESC LIMIT 1`).Scan(&label, &method); err != nil || method != "hosted_connect" {
		t.Fatalf("session listed as %q %q (%v)", label, method, err)
	}
	var stored int
	if err := db.QueryRow(`SELECT count(*) FROM device_sign_ins WHERE user_hash=$1`, strings.ReplaceAll(attempt.Code, "-", "")).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("code stored in the clear (%v)", err)
	}
	if standing, err := account.SignOut(ctx); err != nil || standing.SignedIn || standing.Trouble != "" || vault.values[credentialclient.SubscriptionIdentity+"/"+credentialclient.SubscriptionField] != "" {
		t.Fatalf("sign out = %+v, %v", standing, err)
	}

	declined, declinedVault := computer("Someone else's PC")
	attempt, err = declined.Start(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	_, shown = website("review", attempt.Code, "")
	if status, _ := website("deny", attempt.Code, shown["revision"].(string)); status != http.StatusNoContent {
		t.Fatalf("deny = %d", status)
	}
	if got := settled(declined, attempt.ID); got != monetization.SignInRefused || len(declinedVault.values) != 0 {
		t.Fatalf("declined state = %d", got)
	}

	// The wire answers, asked directly.
	start, err := credentialclient.BeginDevice(ctx, server.Client(), server.URL, "Poller")
	if err != nil || start.Interval != nativegrants.DeviceInterval || start.ExpiresIn != nativegrants.DeviceLifetime {
		t.Fatalf("begin = %+v, %v", start, err)
	}
	for _, want := range []error{credentialclient.ErrDevicePending, credentialclient.ErrDeviceSlowDown} {
		if _, err := credentialclient.PollDevice(ctx, server.Client(), server.URL, start.Secret); err != want {
			t.Fatalf("poll = %v, want %v", err, want)
		}
	}
	if _, err := db.Exec("UPDATE device_sign_ins SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	if _, err := credentialclient.PollDevice(ctx, server.Client(), server.URL, start.Secret); err != credentialclient.ErrDeviceExpired {
		t.Fatalf("expired poll = %v", err)
	}
	if status, _ := website("review", start.Code, ""); status != http.StatusConflict {
		t.Fatalf("expired code reviewed: %d", status)
	}

	// Guessing runs out long before the codes do.
	status = 0
	for range 20 {
		if status, _ = website("review", "BCDF-GHJK", ""); status == http.StatusTooManyRequests {
			break
		}
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("guesses never stopped: %d", status)
	}
}
