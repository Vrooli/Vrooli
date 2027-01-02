package main

import (
	"context"
	"errors"
	adminhttp "landing-page-business-suite-api/handlers/administration"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/administration"
)

func TestCookieRefreshRaceUsesGraceWithoutRevokingFamily(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	service := newUserAuthServiceForTest(db, NewEmailService())
	user, err := service.GetOrCreateUser(context.Background(), "refresh-race@example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupUserTestData(t, db, user.Email)
	pair, err := service.CreateSession(context.Background(), user, "127.0.0.1", "race-test")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, refreshErr := service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceCookie)
			results <- refreshErr
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for refreshErr := range results {
		if refreshErr == nil {
			successes++
		}
	}
	if successes != 2 {
		t.Fatalf("cookie refresh successes = %d, want 2", successes)
	}
	var revoked bool
	if err := db.QueryRow(`SELECT revoked FROM user_sessions WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if revoked {
		t.Fatal("cookie refresh race revoked the session family")
	}
}

func TestRetiredCookieAfterGraceRevokesFamily(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	service := newUserAuthServiceForTest(db, NewEmailService())
	user, err := service.GetOrCreateUser(context.Background(), "refresh-cookie-replay@example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupUserTestData(t, db, user.Email)
	pair, err := service.CreateSession(context.Background(), user, "127.0.0.1", "replay-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceCookie); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE refresh_token_history SET retired_at = NOW() - INTERVAL '1 minute' WHERE refresh_token_hash = $1`, administration.HashToken(pair.RefreshToken)); err != nil {
		t.Fatal(err)
	}
	if _, err = service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceCookie); !errors.Is(err, administration.ErrSessionRevoked) {
		t.Fatalf("retired cookie after grace = %v, want ErrSessionRevoked", err)
	}
	var revoked bool
	var reason string
	if err := db.QueryRow(`SELECT revoked, revoked_reason FROM user_sessions WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&revoked, &reason); err != nil {
		t.Fatal(err)
	}
	if !revoked || reason != "reuse" {
		t.Fatalf("replayed cookie session state = revoked:%v reason:%q, want revoked/reuse", revoked, reason)
	}
}

func TestRetiredBodyInsideGraceRevokesFamily(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	service := newUserAuthServiceForTest(db, NewEmailService())
	user, err := service.GetOrCreateUser(context.Background(), "refresh-body-replay@example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupUserTestData(t, db, user.Email)
	pair, err := service.CreateSession(context.Background(), user, "127.0.0.1", "replay-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceBody); err != nil {
		t.Fatal(err)
	}
	if _, err = service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceBody); !errors.Is(err, administration.ErrSessionRevoked) {
		t.Fatalf("retired body inside grace = %v, want ErrSessionRevoked", err)
	}
	var revoked bool
	if err := db.QueryRow(`SELECT revoked FROM user_sessions WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if !revoked {
		t.Fatal("body-token replay did not revoke the session family")
	}
}

func TestRefreshAfterAbsoluteExpiryRevokesSession(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	service := administration.NewUserAuthService(administration.UserAuthServiceOptions{
		Store: db, IdleTTL: 24 * time.Hour, AbsoluteTTL: time.Hour,
	})
	user, err := service.GetOrCreateUser(context.Background(), "refresh-absolute-expired@example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupUserTestData(t, db, user.Email)
	pair, err := service.CreateSessionWithMetadata(context.Background(), user, "127.0.0.1", "absolute-test", "email_code", time.Now().UTC().Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RefreshTokensFromSource(context.Background(), pair.RefreshToken, administration.RefreshSourceBody); !errors.Is(err, administration.ErrSessionExpired) {
		t.Fatalf("refresh after absolute expiry = %v, want ErrSessionExpired", err)
	}
	var revoked bool
	if err := db.QueryRow(`SELECT revoked FROM user_sessions WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if !revoked {
		t.Fatal("absolute-expired refresh did not revoke the session")
	}
}

// A failed write must leave the original cookie usable, with no history row
// that could start a grace period before a real rotation.
func TestCookieRefreshFailureKeepsSessionRetryable(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	db := setupTestDB(t)
	ctx := context.Background()
	svc := newUserAuthServiceForTest(db, NewEmailService())
	user, err := svc.GetOrCreateUser(ctx, "refresh-rollback@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := svc.CreateSession(ctx, user, "127.0.0.1", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	hash := administration.HashToken(pair.RefreshToken)
	if _, err = db.Exec(`ALTER TABLE user_sessions ADD CONSTRAINT fixture_rotation_failure CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	refresh := func(proof string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/auth/refresh", nil)
		_, name, _ := adminhttp.AuthCookieNames(isSecureCookiesEnabled())
		req.AddCookie(&http.Cookie{Name: name, Value: proof})
		w := httptest.NewRecorder()
		handleTokenRefresh(svc)(w, req)
		return w
	}
	_, _, hint := adminhttp.AuthCookieNames(isSecureCookiesEnabled())
	req := httptest.NewRequest("POST", "/api/v1/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: hint, Value: "1"})
	w := httptest.NewRecorder()
	handleTokenRefresh(svc)(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("hint without proof should require sign-in, got %d", w.Code)
	}
	failed := refresh(pair.RefreshToken)
	if failed.Code != http.StatusServiceUnavailable || len(failed.Result().Cookies()) != 0 {
		t.Errorf("failed rotation changed cookies: status=%d cookies=%d", failed.Code, len(failed.Result().Cookies()))
	}
	var retired bool
	if err = db.QueryRow("SELECT EXISTS(SELECT FROM refresh_token_history WHERE refresh_token_hash=$1)", hash).Scan(&retired); err != nil || retired {
		t.Errorf("retired before commit: %v %v", retired, err)
	}
	if _, err = db.Exec("ALTER TABLE user_sessions DROP CONSTRAINT fixture_rotation_failure"); err != nil {
		t.Fatal(err)
	}
	winner := refresh(pair.RefreshToken)
	if winner.Code != 200 || len(winner.Result().Cookies()) != 3 {
		t.Fatal("original session could not recover")
	}
	late := refresh(pair.RefreshToken)
	if late.Code != 200 || len(late.Result().Cookies()) != 2 {
		t.Fatalf("unexpected grace response: %d cookies=%d", late.Code, len(late.Result().Cookies()))
	}
	if _, err = db.Exec("UPDATE user_sessions SET revoked=TRUE WHERE user_id=$1", user.ID); err != nil {
		t.Fatal(err)
	}
	if refresh(pair.RefreshToken).Code != http.StatusUnauthorized {
		t.Fatal("grace survived revocation")
	}
}
