package accounts

import (
	"context"
	"slices"
	"testing"
)

// Apps let money move on this attestation, so it must follow a typed password
// through renewals and appear on no token that was had without one.
func TestOwnerSignInAttestsTheTypedPasswordAndKeepsItThroughRenewal(t *testing.T) {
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
	methods := func(token string) []string {
		claims, err := f.service.signer.Validate(token, ownerSignInAudience)
		if err != nil {
			t.Fatal(err)
		}
		return claims.AuthenticationMethods
	}

	in, err := f.service.Login(ctx, LoginParams{Email: acc.Email, Password: "Passw0rd"}, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if got := methods(in.AccessToken); !slices.Equal(got, []string{"pwd"}) {
		t.Fatalf("sign-in attested %v", got)
	}
	renewed, err := f.service.Refresh(ctx, in.RefreshToken, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if got := methods(renewed.AccessToken); !slices.Equal(got, []string{"pwd"}) {
		t.Fatalf("renewal attested %v", got)
	}

	without, err := f.service.issueTokens(ctx, acc, ownerSignInAudience, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if got := methods(without.AccessToken); len(got) != 0 {
		t.Fatalf("a token had without a password attested %v", got)
	}
	again, err := f.service.Refresh(ctx, without.RefreshToken, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if got := methods(again.AccessToken); len(got) != 0 {
		t.Fatalf("its renewal attested %v", got)
	}
}
