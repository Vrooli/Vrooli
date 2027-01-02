package accounts

import (
	"context"
	"testing"
	"time"
)

type reviewLoginMFA struct{}

func (reviewLoginMFA) Required(context.Context, string) (bool, error) { return true, nil }
func (reviewLoginMFA) Enrolled(context.Context, string) (bool, error) { return true, nil }
func (reviewLoginMFA) StartChallenge(context.Context, string) (string, time.Time, error) {
	return "review-challenge", time.Now().Add(time.Minute), nil
}
func (reviewLoginMFA) VerifyLogin(_ context.Context, _, challenge, totp, _ string) (bool, error) {
	return challenge == "review-challenge" && totp == "123456", nil
}

func TestSourceLedgerLoginAttestsPasswordAfterMFA(t *testing.T) {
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
	f.service.mfa = reviewLoginMFA{}
	f.service.resourceAudiences["source-ledger"] = sourceLedgerReviewAudience
	p := LoginParams{Email: acc.Email, Password: "Passw0rd", Resource: "source-ledger"}
	first, err := f.service.Login(ctx, p, RequestMeta{})
	if err != nil || !first.MFARequired || first.AccessToken != "" {
		t.Fatalf("expected MFA challenge before issuing an access token, err=%v", err)
	}
	p.MFAChallenge, p.TOTPCode = first.MFAChallenge, "123456"
	complete, err := f.service.Login(ctx, p, RequestMeta{})
	if err != nil || complete.MFARequired {
		t.Fatalf("MFA login was not completed, err=%v", err)
	}
	claims, err := f.service.signer.Validate(complete.AccessToken, sourceLedgerReviewAudience)
	if err != nil || len(claims.AuthenticationMethods) != 1 || claims.AuthenticationMethods[0] != "pwd" {
		t.Fatalf("MFA-completed account login did not attest the password method, err=%v", err)
	}
}
