package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/lpbsidentity"

	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/emaildelivery"
	"landing-page-business-suite-api/internal/nativegrants"
	"landing-page-business-suite-api/internal/passkeys"
)

type fixtureMailbox struct{ code, link string }

func (m *fixtureMailbox) Send(_ context.Context, _ emaildelivery.Provider, msg emaildelivery.Message) emaildelivery.Outcome {
	m.link = regexp.MustCompile(`/auth/verify#token=[a-f0-9]{64}`).FindString(msg.TextBody)
	m.code = regexp.MustCompile(`\b[0-9]{6}\b`).FindString(msg.TextBody)
	return emaildelivery.Outcome{Kind: emaildelivery.OutcomeAccepted}
}

// Run each application in its own module. The only shared protocol is HTTPS.
// The local fixture supplies a signed-in website user and a synthetic ledger.
func TestHostedWebConsoleInterop(t *testing.T) {
	if os.Getenv("HOSTED_INTEROP") != "1" {
		t.Skip("run with HOSTED_INTEROP=1 and Docker")
	}
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("LPBS_SECURE_COOKIES", "true")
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
	if sent, err := worker.ProcessOnce(ctx); err != nil || !sent || inbox.code == "" {
		t.Fatalf("fixture delivery failed: %v", err)
	}
	verification := administration.SignInVerification{Email: email, Code: inbox.code, BrowserBinding: testBinding}
	login, err := auth.VerifySignIn(ctx, verification)
	if err != nil || !login.SameBrowser || !login.User.EmailVerified {
		t.Fatalf("sign-in failed: %v", err)
	}
	if _, err := auth.VerifySignIn(ctx, verification); err == nil {
		t.Fatal("code replay accepted")
	}
	user := login.User.ID
	claims, err := auth.ValidateAccessToken(login.Tokens.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	session := claims.SessionID
	app := setupMinimalAuthServer(t, auth)
	app.emailService = &EmailService{mailer: &emaildelivery.Mailer{DB: db}}
	if os.Getenv("HOSTED_BROWSER_FIXTURE") != "" {
		if _, err := db.Exec(`INSERT INTO customer_provider_subjects(user_id,issuer,subject) VALUES($1,'https://accounts.google.com','fixture-private-subject')`, user); err != nil {
			t.Fatal(err)
		}
	}
	app.accountSecurityService = accountsecurity.NewService(accountsecurity.Options{LinkNotice: providerLinkNotice(app.emailService, "https://fixture.invalid"), Store: db, Auth: auth, ReauthMaxAge: 15 * time.Minute})
	app.businessAccounts = businessaccount.NewSQLRepository(db)
	product := upsertTestBundleProduct(t, db, "business_suite", "Business Suite", "prod_fixture", "test", 1000000, 0.001, "credits")
	insertBundlePrice(t, db, product, "price_fixture", "Pro", "pro", "month", "usd", 1000, false, "", 0, 0, "", 0, 0, 1, 10, "none", sessionTypeSubscription, nil)
	app.planService = commerce.NewPlanServiceWithOptions(commerce.PlanServiceOptions{PlanStore: globalTestPlanStore, DefaultBundle: "business_suite", DisplayEnv: "test"})
	app.accountService = commerce.NewService(db, app.planService, commerce.Runtime{})
	membership, err := app.businessAccounts.ResolveForUser(ctx, user, email, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,plan_tier,price_id,bundle_key)
 VALUES('fixture-sub',$1,$1,$2,'active','pro','price_fixture','business_suite')`, email, membership.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO business_account_credit_wallets(business_account_id,customer_email) VALUES($1,$2)`, membership.ID, email); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO credit_funding_lots(business_account_id,source_kind,provider,provider_ref,livemode,settlement_state,granted,remaining,status)
 VALUES ($1,'test','stripe','fixture-settled',FALSE,'settled',9007199254741003,9007199254741003,'open'),
 ($1,'paid','stripe','fixture-other-mode',TRUE,'settled',999,999,'open'),
 ($1,'test','stripe','fixture-pending',FALSE,'pending',123,123,'open')`, membership.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO business_account_credit_reservations(business_account_id,actor_identity,billing_period,limit_key,reserved_amount,livemode,expires_at)
 VALUES ($1,$2,'2026-12','ai_credits',10,FALSE,NOW()+interval '5 minutes')`, membership.ID, email); err != nil {
		t.Fatal(err)
	}
	summary, err := app.hostedSummary(ctx, user)
	if err != nil || summary == nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.BalanceCredits != 9007199254740993 {
		t.Fatalf("available after holds: %d", summary.BalanceCredits)
	}
	liveService := commerce.NewService(db, globalTestPlanStore, commerce.Runtime{LiveMode: true})
	credits, err := liveService.GetCreditsForBusinessAccountContext(ctx, email, membership.ID)
	if err != nil || credits.Balance.BalanceCredits != 999 {
		t.Fatalf("other funding mode leaked: %v", err)
	}
	if _, err = db.Exec("UPDATE business_account_credit_reservations SET livemode=NULL WHERE business_account_id=$1", membership.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = app.hostedSummary(ctx, user); err == nil {
		t.Fatal("ambiguous hold treated as spendable")
	}
	if _, err = db.Exec("UPDATE business_account_credit_reservations SET livemode=FALSE WHERE business_account_id=$1", membership.ID); err != nil {
		t.Fatal(err)
	}
	store := nativegrants.NewRepository(db)
	app.router = mux.NewRouter()
	app.magicLinkLimiter = NewRateLimiter(5, 15*time.Minute)
	app.authThrottle = administration.NewAuthThrottle(db)
	app.nativeGrants = store
	registerAuthRoutes(app)
	registerAccountRoutes(app)
	registerEntitlementRoute(app)
	// Exercise the actual role verifier with a fresh issuer scoped to this test.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "trial", "kty": "RSA", "alg": "RS256", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB",
		}}})
	}))
	defer issuer.Close()
	role := lpbsidentity.HostedAccount
	verifier := role.NewVerifierWithJWKSURL(issuer.URL + "/.well-known/jwks.json")
	app.router.HandleFunc(lpbsidentity.HostedAccountPath, hostedDevice(verifier, map[string]hostedInstallation{"web-console-one": {Tenant: "tenant", Installation: "machine", Scopes: []string{lpbsidentity.HostedScopeRead, lpbsidentity.HostedScopeConnect}}, "system-monitor-one": {Tenant: "tenant", Installation: "vega-machine"}, "prompt-manager-one": {Tenant: "tenant", Installation: "prompt-machine"}}, store, app.hostedSummary)).Methods("POST")
	// Only the Go protocol probe uses the original synthetic session. Browser
	// traffic uses the registered website routes and its own secure cookies.
	app.router.HandleFunc("/fixture/consent", func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+login.Tokens.AccessToken)
		r.URL.Path = "/api/v1/auth/hosted/consent"
		app.router.ServeHTTP(w, r)
	}).Methods("POST")
	mailbox := t.TempDir()
	guarded := sameOriginGuard(app.router)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guarded.ServeHTTP(w, r)
		if (r.URL.Path == "/api/v1/auth/magic-link" || strings.HasSuffix(r.URL.Path, ".AccountSecurityService/StartReauthentication")) && r.Method == "POST" {
			if sent, err := worker.ProcessOnce(ctx); err != nil || !sent || inbox.code == "" {
				t.Error("browser message not delivered")
				return
			}
			if r.URL.Path == "/api/v1/auth/magic-link" {
				if inbox.link == "" {
					t.Error("missing fragment sign-in link")
					return
				}
				if err := os.WriteFile(filepath.Join(mailbox, "link"), []byte(inbox.link), 0600); err != nil {
					t.Error(err)
				}
			}
			if err := os.WriteFile(filepath.Join(mailbox, "code"), []byte(inbox.code), 0600); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	origin := "https://" + strings.Replace(server.Listener.Addr().String(), "127.0.0.1", "localhost", 1)
	t.Setenv("LPBS_WEBAUTHN_RP_ID", "")
	t.Setenv("LPBS_WEBAUTHN_EXTRA_ORIGINS", "")
	config, err := passkeys.LoadConfig(origin, "Vrooli", false)
	if err != nil {
		t.Fatal(err)
	}
	app.passkeyService, err = passkeys.NewService(config)
	if err != nil {
		t.Fatal(err)
	}
	app.passkeyChallenges = &passkeys.Repository{DB: db}
	app.passkeyCredentials = newPasskeyCredentials(db, app.emailService, origin)
	registerPasskeyRoutes(app)
	server.StartTLS()
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", ".", "-run", "^TestHostedAuthorityInterop$")
	cmd.Dir = "../../web-console/api"
	clientEnv := func(source string) []string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"user_id": role.Principal(source), "actor_kind": "service", "scope": []string{role.Scope},
			"iss": "scenario-authenticator", "aud": []string{role.Audience}, "exp": time.Now().Add(2 * time.Minute).Unix(),
		})
		token.Header["kid"] = "trial"
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return append(os.Environ(), "TEST_HOSTED_TOKEN="+signed, "TEST_HOSTED_MAILBOX="+mailbox, "TEST_HOSTED_URL="+origin, "TEST_HOSTED_CERT="+base64.StdEncoding.EncodeToString(server.Certificate().Raw))
	}
	cmd.Env = clientEnv("web-console-one")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Web Console: %v\n%s", err, out)
	}
	vega := exec.CommandContext(ctx, "go", "test", "-count=1", "./internal/server", "-run", "^TestVegaAccountInterop$")
	vega.Dir = "../../system-monitor/api"
	vega.Env = clientEnv("system-monitor-one")
	if out, err := vega.CombinedOutput(); err != nil {
		t.Fatalf("Vega: %v\n%s", err, out)
	}
	pm := exec.CommandContext(ctx, "go", "test", "-count=1", ".", "-run", "^TestPromptManagerAccountInterop$")
	pm.Dir = "../../prompt-manager/api"
	pm.Env = clientEnv("prompt-manager-one")
	if out, err := pm.CombinedOutput(); err != nil {
		t.Fatalf("Prompt Manager: %v\n%s", err, out)
	}
	// Read-only grants: Web Console, Vega and Prompt Manager each disconnect
	// once. Machine connections: the protocol check, plus the browser journey.
	expectedRevocations, expectedMachines := 3, 1
	if os.Getenv("HOSTED_BROWSER_FIXTURE") != "" {
		expectedMachines++
		passkeys := os.Getenv("HOSTED_WORKSPACE_ENGINE") != "webkit"
		expectedNotices, expectedCredentials := 0, 0
		if passkeys {
			expectedNotices, expectedCredentials = 3, 1
		}
		for range expectedNotices + 1 {
			if sent, err := worker.ProcessOnce(ctx); err != nil || !sent {
				t.Fatalf("security notice delivery: sent=%v err=%v", sent, err)
			}
		}
		if sent, err := worker.ProcessOnce(ctx); err != nil || sent {
			t.Fatalf("unexpected additional delivery: sent=%v err=%v", sent, err)
		}
		var disconnected bool
		if err := db.QueryRow(`SELECT NOT EXISTS(SELECT 1 FROM customer_provider_subjects WHERE user_id=$1)
 AND (SELECT count(*) FROM email_outbox WHERE template_ref='provider.removed' AND recipient=$2 AND status='accepted' AND attempts=1)=1`, user, email).Scan(&disconnected); err != nil || !disconnected {
			t.Fatalf("provider removal or notice missing: %v", err)
		}
		var enrolled, signedIn, notices, removed, verified int
		err := db.QueryRow(`SELECT
          (SELECT count(*) FROM user_passkeys WHERE user_id=$1 AND rp_id='localhost' AND nickname='Travel phone' AND backup_state='backed_up' AND last_used_at IS NOT NULL AND revoked_at IS NULL),
          (SELECT count(*) FROM user_sessions WHERE user_id=$1 AND auth_method='passkey' AND NOT revoked),
          (SELECT count(*) FROM email_outbox WHERE purpose='passkey_notice' AND recipient=$2 AND status='accepted' AND attempts=1),
          (SELECT count(*) FROM user_passkeys WHERE user_id=$1 AND revoked_at IS NOT NULL),
          (SELECT count(*) FROM auth_tokens WHERE email=$2 AND token_type=$3 AND used_at IS NOT NULL)`, user, email, administration.SessionVerificationTokenType).Scan(&enrolled, &signedIn, &notices, &removed, &verified)
		if err != nil || enrolled != expectedCredentials || signedIn != expectedCredentials || notices != expectedNotices || removed != expectedCredentials || verified != 2*expectedCredentials+2 {
			t.Fatalf("passkey enrollment=%d sessions=%d notices=%d removed=%d retired verification codes=%d err=%v", enrolled, signedIn, notices, removed, verified, err)
		}
	}
	var revoked, live, website, machines, liveMachines int
	if err := db.QueryRow(`SELECT count(*) FILTER(WHERE auth_method='hosted_read' AND revoked AND revoked_reason='hosted_disconnect'),
 count(*) FILTER(WHERE auth_method='hosted_read' AND NOT revoked),count(*) FILTER(WHERE id=$1 AND NOT revoked),
 (SELECT count(*) FROM user_sessions WHERE auth_method='hosted_connect' AND user_agent='Aquila · machine'),
 (SELECT count(*) FROM user_sessions WHERE auth_method='hosted_connect' AND NOT revoked)
 FROM user_sessions WHERE user_id=$2`, session, user).Scan(&revoked, &live, &website, &machines, &liveMachines); err != nil || revoked != expectedRevocations || live != 0 || website != 1 || machines != expectedMachines || liveMachines != 0 {
		t.Fatalf("sessions: revoked=%d live=%d website=%d machines=%d live machines=%d err=%v", revoked, live, website, machines, liveMachines, err)
	}
}
