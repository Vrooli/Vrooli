package main

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/consumeridentity"

	desktophttp "landing-page-business-suite-api/handlers/desktoplink"
	"landing-page-business-suite-api/internal/desktoplink"
)

// An ephemeral loopback issuer proves the ordinary desktop-link verifier
// contract without using a real installation's Authenticator or keys.
func registerWorkspaceDesktopFixture(t *testing.T, s *Server, db *sql.DB, origin string) {
	t.Helper()
	if _, err := db.Exec(desktoplink.Schema()); err != nil {
		t.Fatal(err)
	}
	const issuer = "at7-desktop-fixture"
	const audience = "scenario-authenticator:default"
	const principal = "desktop-workspace-fixture"
	signer, err := consumeridentity.GenerateSigner("at7-local-test", issuer, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	jwks, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey}).JWKS()
	if err != nil {
		t.Fatal(err)
	}
	localProof := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": issuer, "aud": []string{audience}, "sub": principal, "user_id": principal,
		"exp": time.Now().Add(2 * time.Minute).Unix(),
	})
	localProof.Header["kid"] = signer.KeyID
	raw, err := localProof.SignedString(signer.Private)
	if err != nil {
		t.Fatal(err)
	}
	s.router.HandleFunc("/__j15/desktop-jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwks)
	}).Methods(http.MethodGet)
	s.router.HandleFunc("/__j15/desktop-proof", s.requireUserAuth(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(raw))
	})).Methods(http.MethodGet)
	s.router.HandleFunc("/__j15/desktop-callback", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("Desktop link complete"))
	}).Methods(http.MethodGet)

	verifier := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{Issuer: issuer, Audience: audience, JWKSURL: origin + "/__j15/desktop-jwks"})
	desktophttp.RegisterRoutes(s.router, desktophttp.Dependencies{
		Service: desktoplink.NewService(desktoplink.NewSQLRepository(db)), LPBSUserID: getUserID,
		ResolveBusinessAccountID: func(ctx context.Context, userID, requestedID string) (string, error) {
			account, err := s.businessAccounts.ResolveForUser(ctx, userID, getUserEmail(ctx), requestedID)
			return account.ID, err
		},
		VerifyLocalIdentity: verifier.Verify,
		IssueLease:          s.issueDesktopEntitlementLease,
		RequireRecentAuth:   s.requireRecentUserAuth,
	}, s.requireUserAuth)
}
