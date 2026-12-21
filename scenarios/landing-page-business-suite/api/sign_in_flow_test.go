package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	adminhttp "landing-page-business-suite-api/handlers/administration"
	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
)

const testBinding = "browser-binding-for-tests-0001"

type capturedSignIn struct{ token, code string }

func TestSignInRequestQueuesTokenAndEmailThroughRoutedDatabase(t *testing.T) {
	db := setupTestDB(t)
	service := administration.NewUserAuthService(administration.UserAuthServiceOptions{
		Store: database.NewFromPrimary(db), JWTIssuer: "test", OutboxEnabled: true,
		BaseURL: "https://hosted.example.invalid/auth/verify", SenderIdentity: "fixture@example.invalid",
	})
	const email = "routed-outbox@example.invalid"
	started, err := service.RequestSignIn(context.Background(), administration.SignInRequest{Email: email})
	if err != nil {
		t.Fatal(err)
	}
	var tokenCount, emailCount int
	if err := db.QueryRow(`SELECT count(*) FROM auth_tokens WHERE id=$1 AND delivery_status='queued'`, started.RequestID).Scan(&tokenCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM email_outbox WHERE recipient=$1`, email).Scan(&emailCount); err != nil {
		t.Fatal(err)
	}
	if tokenCount != 1 || emailCount != 1 {
		t.Fatalf("routed sign-in must queue one token and email: tokens=%d emails=%d", tokenCount, emailCount)
	}
}

func signInServiceWithCapture(t *testing.T, db *sql.DB, sender administration.MagicLinkSender) (*administration.UserAuthService, *capturedSignIn) {
	t.Helper()
	service := administration.NewUserAuthService(administration.UserAuthServiceOptions{
		Store: db, EmailService: sender, JWTIssuer: "test", BaseURL: "http://localhost:3000/auth/verify", AppName: "Test App",
	})
	captured := &capturedSignIn{}
	service.UseTokenCallback(func(_, token, _ string) { captured.token = token })
	service.UseCodeCallback(func(_, code string) { captured.code = code })
	return service, captured
}

func userExists(t *testing.T, db *sql.DB, email string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE email = $1`, email).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count > 0
}

func TestSignInRequestDoesNotCreateAccountUntilVerified(t *testing.T) {
	email := "signin-no-account@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, NewEmailService())
	ctx := context.Background()

	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	if userExists(t, db, email) {
		t.Fatal("requesting a sign-in created an account before the address was proven")
	}
	result, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: captured.code, BrowserBinding: testBinding})
	if err != nil {
		t.Fatal(err)
	}
	if !result.User.EmailVerified || !userExists(t, db, email) {
		t.Fatalf("verified user = %+v", result.User)
	}
}

func TestSignInCodeRequiresTheRequestingBrowser(t *testing.T) {
	email := "signin-code-binding@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, NewEmailService())
	ctx := context.Background()
	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	_, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: captured.code, BrowserBinding: "another-browser-binding-0002"})
	if !errors.Is(err, administration.ErrCodeInvalid) {
		t.Fatalf("code accepted from another browser: %v", err)
	}
	wrong := "000000"
	if captured.code == wrong {
		wrong = "111111"
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: wrong, BrowserBinding: testBinding}); !errors.Is(err, administration.ErrCodeInvalid) {
		t.Fatalf("wrong code: %v", err)
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: captured.code, BrowserBinding: testBinding}); err != nil {
		t.Fatalf("right code from right browser: %v", err)
	}
}

func TestResendKeepsEarlierCodeValidAndSignInRetiresEveryOutstandingLink(t *testing.T) {
	email := "signin-resend@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, NewEmailService())
	ctx := context.Background()

	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	first := *captured
	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	second := *captured
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: first.code, BrowserBinding: testBinding}); err != nil {
		t.Fatalf("code from the first email rejected after resend: %v", err)
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Token: second.token}); !errors.Is(err, administration.ErrTokenUsed) {
		t.Fatalf("second link still usable after sign-in completed: %v", err)
	}
}

func TestPreviewDoesNotConsumeLinkAndReturnsContextOnlyToSameBrowser(t *testing.T) {
	email := "signin-preview@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, NewEmailService())
	ctx := context.Background()
	requestContext := json.RawMessage(`{"redirect_uri":"http://127.0.0.1:41234/callback","code_challenge":"abc","code_challenge_method":"S256","state":"s"}`)
	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding, Context: requestContext}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		preview, err := service.PreviewSignIn(ctx, captured.token, "")
		if err != nil {
			t.Fatalf("preview %d: %v", i, err)
		}
		if preview.Flow != administration.SignInFlowNativeApp || preview.SameBrowser || !strings.Contains(preview.EmailHint, "@example.com") || strings.Contains(preview.EmailHint, "signin-preview") {
			t.Fatalf("preview = %+v", preview)
		}
	}
	result, err := service.VerifySignIn(ctx, administration.SignInVerification{Token: captured.token})
	if err != nil {
		t.Fatalf("link unusable after previews: %v", err)
	}
	if result.SameBrowser || len(result.Context) != 0 {
		t.Fatalf("another browser received the native callback context: %+v", result)
	}
}

func TestSameBrowserLinkReturnsStoredContext(t *testing.T) {
	email := "signin-context@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, NewEmailService())
	ctx := context.Background()
	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding, Context: json.RawMessage(`{"app":"Desk","redirect_uri":"http://127.0.0.1:41234/callback"}`)}); err != nil {
		t.Fatal(err)
	}
	result, err := service.VerifySignIn(ctx, administration.SignInVerification{Token: captured.token, BrowserBinding: testBinding})
	if err != nil {
		t.Fatal(err)
	}
	if !result.SameBrowser || !strings.Contains(string(result.Context), "41234") {
		t.Fatalf("result = %+v", result)
	}
}

type failingSignInSender struct{}

func (failingSignInSender) SendMagicLink(string, string, string) error {
	return errors.New("provider down")
}

func (failingSignInSender) SendSignIn(administration.SignInMessage) (*administration.SignInDelivery, error) {
	return nil, errors.New("provider down")
}

type recordingSignInSender struct{}

func (recordingSignInSender) SendMagicLink(string, string, string) error { return nil }
func (recordingSignInSender) SendSignIn(administration.SignInMessage) (*administration.SignInDelivery, error) {
	return &administration.SignInDelivery{Provider: "sendgrid", ProviderMessageID: "provider-message-id"}, nil
}

func TestSignInRequestStoresDeliveryProviderMetadata(t *testing.T) {
	email := "signin-delivery-metadata@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, _ := signInServiceWithCapture(t, db, recordingSignInSender{})
	if _, err := service.RequestSignIn(context.Background(), administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	var provider, messageID, status string
	if err := db.QueryRow(`SELECT provider, provider_message_id, delivery_status FROM auth_tokens WHERE email = $1 ORDER BY created_at DESC LIMIT 1`, email).Scan(&provider, &messageID, &status); err != nil {
		t.Fatal(err)
	}
	if provider != "sendgrid" || messageID != "provider-message-id" || status != "sent" {
		t.Fatalf("provider=%q messageID=%q status=%q", provider, messageID, status)
	}
}

func TestUndeliveredSignInIsReportedUsableAndVisibleInHealth(t *testing.T) {
	email := "signin-delivery-failure@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, failingSignInSender{})
	ctx := context.Background()
	_, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding})
	if !errors.Is(err, administration.ErrDeliveryUnavailable) || strings.Contains(err.Error(), "provider down") {
		t.Fatalf("delivery failure reported as %v", err)
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Token: captured.token}); err != nil {
		t.Fatalf("an undelivered link should remain usable for retry: %v", err)
	}
	health, err := service.DeliveryHealth(ctx, time.Hour)
	if err != nil || health.Failed == 0 || health.LastFailure == nil || health.LastError != "provider_unavailable" {
		t.Fatalf("health = %+v err=%v", health, err)
	}
}

func TestSignInDeliveryHealthTreatsProviderBounceAsFailure(t *testing.T) {
	db := setupTestDB(t)
	service, _ := signInServiceWithCapture(t, db, recordingSignInSender{})
	const email = "signin-bounced@example.invalid"
	if _, err := service.RequestSignIn(context.Background(), administration.SignInRequest{Email: email}); err != nil {
		t.Fatal(err)
	}
	// Provider acceptance is not delivery. A later terminal bounce is written
	// by the signed provider webhook and must make the readiness signal fail.
	if _, err := db.Exec(`UPDATE auth_tokens SET delivery_status='rejected', provider_status='bounce', provider_reason_class='invalid_recipient', provider_status_at=NOW() WHERE email=$1`, email); err != nil {
		t.Fatal(err)
	}
	health, err := service.DeliveryHealth(context.Background(), time.Hour)
	if err != nil || health.Failed != 1 || health.LastFailure == nil || health.LastError != "invalid_recipient" {
		t.Fatalf("bounced sign-in health = %+v err=%v", health, err)
	}
}

func TestAuthThrottlePersistsAcrossInstances(t *testing.T) {
	db := setupTestDB(t)
	bucket := administration.ThrottleBucket("test-persist", "throttle@example.com")
	_, _ = db.Exec(`DELETE FROM auth_rate_events WHERE bucket = $1`, bucket)
	defer func() { _, _ = db.Exec(`DELETE FROM auth_rate_events WHERE bucket = $1`, bucket) }()
	rule := administration.ThrottleRule{Limit: 2, Window: time.Minute}
	ctx := context.Background()
	first := administration.NewAuthThrottle(db)
	for i := 0; i < 2; i++ {
		if ok, err := first.Allow(ctx, bucket, rule); !ok || err != nil {
			t.Fatalf("attempt %d ok=%t err=%v", i, ok, err)
		}
	}
	restarted := administration.NewAuthThrottle(db)
	if ok, err := restarted.Allow(ctx, bucket, rule); ok || err != nil {
		t.Fatalf("a new instance (restart/replica) forgot the limit: ok=%t err=%v", ok, err)
	}
}

func TestSignInRequestHandlerEnforcesDurablePerEmailLimit(t *testing.T) {
	email := "signin-handler-limit@example.com"
	db := setupTestDB(t)
	defer cleanupUserTestData(t, db, email)
	service, _ := signInServiceWithCapture(t, db, NewEmailService())
	deps := userAuthHandlerDependencies(service, nil)
	deps.Throttle = administration.NewAuthThrottle(db)
	statuses := []int{}
	for i := 0; i <= administration.SignInPerEmail.Limit; i++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/magic-link", strings.NewReader(`{"email":"`+email+`"}`))
		request.RemoteAddr = "203.0.113.9:1234"
		adminhttp.RequestMagicLink(deps).ServeHTTP(recorder, request)
		statuses = append(statuses, recorder.Code)
	}
	if statuses[len(statuses)-1] != http.StatusTooManyRequests {
		t.Fatalf("statuses = %v", statuses)
	}
	for _, status := range statuses[:len(statuses)-1] {
		if status != http.StatusOK {
			t.Fatalf("statuses = %v", statuses)
		}
	}
}

// A resend leaves both messages usable, but they belong to one sign-in.
// Exercise the website and native grant paths against the same database.
func TestSignInRedemptionAcrossGenerations(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	const email = "resend-claim@example.invalid"
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, recordingSignInSender{})
	issue := func() capturedSignIn {
		t.Helper()
		if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
			t.Fatal(err)
		}
		return *captured
	}
	code := func(c capturedSignIn) administration.SignInVerification {
		return administration.SignInVerification{Email: email, Code: c.code, BrowserBinding: testBinding}
	}
	link := func(c capturedSignIn) administration.SignInVerification {
		return administration.SignInVerification{Token: c.token}
	}

	t.Run("failed sibling retirement leaves both available", func(t *testing.T) {
		first, second := issue(), issue()
		// A disposable constraint rejects only the sibling update. No token may
		// be spent or session issued when retirement fails.
		if _, err := db.Exec(`ALTER TABLE auth_tokens ADD CONSTRAINT fixture_retire_sibling CHECK (email <> 'resend-claim@example.invalid' OR used_at IS NULL OR request_context IS NULL)`); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("ALTER TABLE auth_tokens DROP CONSTRAINT fixture_retire_sibling")
		if _, err := db.Exec(`UPDATE auth_tokens SET request_context='{}' WHERE token_hash=$1`, administration.HashToken(second.token)); err != nil {
			t.Fatal(err)
		}
		if result, err := service.VerifySignIn(ctx, code(first)); err == nil || result != nil {
			t.Error("issued a session despite a failed retirement")
		}
		var unused int
		if err := db.QueryRow("SELECT count(*) FROM auth_tokens WHERE email=$1 AND used_at IS NULL", email).Scan(&unused); err != nil || unused != 2 {
			t.Fatalf("unused=%d err=%v", unused, err)
		}
	})
	t.Run("expiry and recovery", func(t *testing.T) {
		expired := issue()
		if _, err := db.Exec("UPDATE auth_tokens SET expires_at=NOW()-INTERVAL '1 minute' WHERE email=$1", email); err != nil {
			t.Fatal(err)
		}
		if _, err := service.VerifySignIn(ctx, link(expired)); !errors.Is(err, administration.ErrTokenExpired) {
			t.Fatalf("expired link: %v", err)
		}
		if _, err := service.VerifySignIn(ctx, code(expired)); !errors.Is(err, administration.ErrCodeInvalid) {
			t.Fatalf("expired code: %v", err)
		}
		if _, err := service.VerifySignIn(ctx, code(issue())); err != nil {
			t.Fatal(err)
		}
	})
	for _, same := range []bool{true, false} {
		name := "different emails"
		if same {
			name = "same email"
		}
		t.Run(name, func(t *testing.T) {
			first := issue()
			second := first
			if !same {
				second = issue()
			}
			start := make(chan struct{})
			done := make(chan error, 2)
			go func() { <-start; _, err := service.VerifySignIn(ctx, code(first)); done <- err }()
			go func() { <-start; _, err := service.VerifySignInWithoutSession(ctx, link(second)); done <- err }()
			close(start)
			successes := 0
			for range 2 {
				err := <-done
				if err == nil {
					successes++
				} else if !errors.Is(err, administration.ErrTokenUsed) && !errors.Is(err, administration.ErrCodeInvalid) {
					t.Errorf("unexpected loser: %v", err)
				}
			}
			if successes != 1 {
				t.Fatalf("got %d successful redemptions", successes)
			}
			for _, message := range []capturedSignIn{first, second} {
				if _, err := service.PreviewSignIn(ctx, message.token, testBinding); !errors.Is(err, administration.ErrTokenUsed) {
					t.Fatalf("unretired proof: %v", err)
				}
			}
		})
	}
}

func TestSignInAttemptBudgetAcrossReplicas(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	const email = "budget@example.invalid"
	bucket := administration.ThrottleBucket("sign-in-code", email)
	rule := administration.ThrottleRule{Limit: 5, Window: 15 * time.Minute}
	// Each caller owns its own process-local fallback; only PostgreSQL is shared.
	start := make(chan struct{})
	results := make(chan bool, 16)
	for range cap(results) {
		go func() {
			limiter := administration.NewAuthThrottle(db)
			<-start
			allowed, err := limiter.Allow(ctx, bucket, rule)
			if err != nil {
				t.Errorf("unexpected fallback: %v", err)
			}
			results <- allowed
		}()
	}
	close(start)
	accepted := 0
	for range cap(results) {
		if <-results {
			accepted++
		}
	}
	if accepted != rule.Limit {
		t.Errorf("accepted %d attempts for limit %d", accepted, rule.Limit)
	}
	service, _ := signInServiceWithCapture(t, db, recordingSignInSender{})
	deps := userAuthHandlerDependencies(service, nil)
	deps.Throttle = administration.NewAuthThrottle(db)
	verify := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/code", strings.NewReader(`{"email":"Budget@example.invalid","browser_binding":"`+testBinding+`","code":"111111"}`))
		adminhttp.VerifySignInCode(deps).ServeHTTP(recorder, request)
		return recorder
	}
	if rec := verify(); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("expected bounded retry, status %d", rec.Code)
	}
	if _, err := db.Exec("UPDATE auth_rate_events SET created_at=NOW()-INTERVAL '16 minutes' WHERE bucket=$1", bucket); err != nil {
		t.Fatal(err)
	}
	if rec := verify(); rec.Code != http.StatusUnauthorized {
		t.Errorf("expected verification after cooldown, status %d", rec.Code)
	}
}

func TestSignInVerificationStaysWithOriginalSession(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	const email = "verify-session@example.invalid"
	defer cleanupUserTestData(t, db, email)
	service, captured := signInServiceWithCapture(t, db, recordingSignInSender{})
	security := accountsecurity.NewService(accountsecurity.Options{Store: db, Auth: service})
	user, err := service.GetOrCreateUser(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	session := func() string {
		pair, err := service.CreateSession(ctx, user, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return pair.SessionID
	}
	first, second := session(), session()
	if err := security.RecordReauthentication(ctx, user.ID, first, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := security.StartReauthentication(ctx, user.ID, first, testBinding, "", ""); err != nil {
		t.Fatal(err)
	}
	proof := *captured
	if proof.token != "" || len(proof.code) != 6 {
		t.Fatal("expected a code-only verification")
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Email: email, Code: proof.code, BrowserBinding: testBinding}); !errors.Is(err, administration.ErrCodeInvalid) {
		t.Fatalf("verification cannot start a session: %v", err)
	}
	verify := func(session, address, binding, code string) error {
		_, err := security.Reauthenticate(ctx, user.ID, session, address, code, binding, "", "")
		return err
	}
	if err := verify(second, email, testBinding, proof.code); err == nil {
		t.Fatal("verified another session")
	}
	if err := verify(first, "other@example.invalid", testBinding, proof.code); err == nil {
		t.Fatal("accepted another email")
	}
	if err := verify(first, email, testBinding+"-other", proof.code); err == nil {
		t.Fatal("verified another browser")
	}
	if err := verify(first, email, testBinding, proof.code); err != nil {
		t.Fatal(err)
	}
	if err := verify(first, email, testBinding, proof.code); err == nil {
		t.Fatal("accepted the same verification twice")
	}
	var method string
	if err := db.QueryRow("SELECT verification_method FROM user_sessions WHERE id=$1", first).Scan(&method); err != nil || method != "email_code" {
		t.Fatalf("latest verification method %q: %v", method, err)
	}
	if _, err := service.RequestSignIn(ctx, administration.SignInRequest{Email: email, BrowserBinding: testBinding}); err != nil {
		t.Fatal(err)
	}
	if err := verify(first, email, testBinding, captured.code); !errors.Is(err, administration.ErrCodeInvalid) {
		t.Fatalf("sign-in code crossed into verification: %v", err)
	}
	if err := verify(first, email, testBinding, captured.code); !errors.Is(err, administration.ErrThrottled) {
		t.Fatalf("unbounded verification attempts: %v", err)
	}
	if _, err := service.VerifySignIn(ctx, administration.SignInVerification{Token: captured.token}); err != nil {
		t.Fatalf("independent sign-in: %v", err)
	}
}

func TestSignInRequestSamePublicResultForNewAndExistingAddress(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	const known = "known-user@example.invalid"
	const fresh = "new-user@example.invalid"
	service, _ := signInServiceWithCapture(t, db, recordingSignInSender{})
	if _, err := service.GetOrCreateUser(ctx, known); err != nil {
		t.Fatal(err)
	}
	deps := userAuthHandlerDependencies(service, nil)
	deps.Throttle = administration.NewAuthThrottle(db)
	var previous string
	for _, email := range []string{known, fresh} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/auth/magic-link", strings.NewReader(`{"email":"`+email+`","browser_binding":"`+testBinding+`"}`))
		adminhttp.RequestMagicLink(deps).ServeHTTP(rec, req)
		var body map[string]string
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || len(body) != 3 || body["message"] == "" || body["request_id"] == "" || body["expires_at"] == "" || strings.Contains(rec.Body.String(), email) {
			t.Fatal("unexpected public sign-in result")
		}
		if previous != "" && previous != body["message"] {
			t.Fatal("response depends on registration")
		}
		previous = body["message"]
	}
	if userExists(t, db, fresh) {
		t.Fatal("request alone created an account")
	}
}
