package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type failingLoginRepository struct {
	Repository
	err error
}

func (r failingLoginRepository) RecordLoginFailure(context.Context, string, time.Time, int, time.Duration) (int, time.Time, error) {
	return 0, time.Time{}, r.err
}

func TestLoginFailurePersistenceErrorFailsClosed(t *testing.T) {
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	acc, _, err := f.service.repo.FindByEmail(ctx, "default", "member@example.test")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.repo.UpdatePasswordHash(ctx, acc.ID, hash); err != nil {
		t.Fatal(err)
	}
	want := errors.New("storage unavailable")
	f.service.repo = failingLoginRepository{Repository: f.service.repo, err: want}
	f.service.mfa = &decisionMFA{}
	for _, p := range []LoginParams{{Email: acc.Email, Password: "wrong"}, {Email: acc.Email, Password: "Passw0rd", MFAChallenge: "challenge", TOTPCode: "000000"}} {
		if result, err := f.service.Login(ctx, p, RequestMeta{}); !errors.Is(err, want) || result.AccessToken != "" {
			t.Fatalf("failure accepted or hidden: %+v, %v", result, err)
		}
	}
}

type decisionMFA struct{ used bool }

func (*decisionMFA) Required(context.Context, string) (bool, error) { return false, nil }
func (*decisionMFA) Enrolled(context.Context, string) (bool, error) { return true, nil }
func (*decisionMFA) StartChallenge(context.Context, string) (string, time.Time, error) {
	return "challenge", time.Now().Add(time.Minute), nil
}
func (m *decisionMFA) VerifyLogin(_ context.Context, _, challenge, totp, recovery string) (bool, error) {
	if m.used || challenge != "challenge" || (totp != "123456" && recovery != "recovery") {
		return false, nil
	}
	m.used = true
	return true, nil
}
func TestVerifyDecisionRequiresMFAAndRejectsReplay(t *testing.T) {
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	acc, _, err := f.service.repo.FindByEmail(ctx, "default", "member@example.test")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.service.repo.UpdatePasswordHash(ctx, acc.ID, hash); err != nil {
		t.Fatal(err)
	}
	f.service.mfa = &decisionMFA{}
	p := LoginParams{Email: "member@example.test", Password: "Passw0rd"}
	digest := strings.Repeat("a", 64)
	first, err := f.service.VerifyDecision(ctx, p, digest, RequestMeta{})
	if err != nil || !first.MFARequired || first.AccessToken != "" {
		t.Fatalf("challenge missing: %v", err)
	}
	p.MFAChallenge = first.MFAChallenge
	p.TOTPCode = "123456"
	verified, err := f.service.VerifyDecision(ctx, p, digest, RequestMeta{})
	if err != nil || verified.AccessToken == "" {
		t.Fatalf("verification failed: %v", err)
	}
	if _, err = f.service.VerifyDecision(ctx, p, digest, RequestMeta{}); err != ErrMFACode {
		t.Fatalf("MFA replay accepted: %v", err)
	}
}

func TestMFAFailuresShareAccountLockoutAcrossAuthenticationPaths(t *testing.T) {
	f := newServicePrincipalFixture(t)
	ctx := context.Background()
	acc, _, err := f.service.repo.FindByEmail(ctx, "default", "member@example.test")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := HashPassword("Passw0rd")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.repo.UpdatePasswordHash(ctx, acc.ID, hash); err != nil {
		t.Fatal(err)
	}
	f.service.mfa = &decisionMFA{}
	f.service.lockThreshold = 3
	p := LoginParams{Email: "member@example.test", Password: "Passw0rd"}
	digest := strings.Repeat("a", 64)
	challenge, err := f.service.VerifyDecision(ctx, p, digest, RequestMeta{})
	if err != nil || !challenge.MFARequired {
		t.Fatalf("challenge: %+v, %v", challenge, err)
	}
	stored, _, err := f.service.repo.FindByEmail(ctx, "default", p.Email)
	if err != nil || stored.FailedLoginAttempts != 0 {
		t.Fatalf("challenge counted as failure: %+v, %v", stored, err)
	}
	p.MFAChallenge = challenge.MFAChallenge
	p.TOTPCode = "000000"
	if _, err := f.service.Login(ctx, p, RequestMeta{}); err != ErrMFACode {
		t.Fatalf("login invalid MFA: %v", err)
	}
	if _, err := f.service.VerifyDecision(ctx, p, digest, RequestMeta{}); err != ErrMFACode {
		t.Fatalf("decision invalid MFA: %v", err)
	}
	p.TOTPCode = ""
	p.RecoveryCode = "invalid"
	if _, err := f.service.VerifyDecision(ctx, p, digest, RequestMeta{}); err != ErrMFACode {
		t.Fatalf("invalid recovery: %v", err)
	}
	p.RecoveryCode = "recovery"
	if _, err := f.service.Login(ctx, p, RequestMeta{}); err != ErrAccountLocked {
		t.Fatalf("valid code bypassed lockout: %v", err)
	}
	stored, _, err = f.service.repo.FindByEmail(ctx, "default", p.Email)
	if err != nil || stored.FailedLoginAttempts != 3 || !stored.Locked(f.service.clock.Now()) {
		t.Fatalf("lockout not persisted: %+v, %v", stored, err)
	}
}
