package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/principalrole"
)

type staticServicePrincipalVerifier struct{ principal apiidentity.Principal }

func (v staticServicePrincipalVerifier) Verify(context.Context, string) (apiidentity.Principal, error) {
	return v.principal, nil
}

var _ authn.TokenVerifier = staticServicePrincipalVerifier{}

func TestAcceptedReceiptGateAcceptsOnlyItsScopedServicePrincipal(t *testing.T) {
	call := func(principal apiidentity.Principal) *httptest.ResponseRecorder {
		server := &Server{servicePrincipalVerifier: staticServicePrincipalVerifier{principal: principal}}
		handler := server.requireTreasuryReceiptService(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		request := httptest.NewRequest(http.MethodPost, "/api/v1/internal/crypto-funding/accepted-receipts", nil)
		request.Header.Set("Authorization", "Bearer synthetic-token")
		response := httptest.NewRecorder()
		handler(response, request)
		return response
	}
	base := apiidentity.Principal{Kind: apiidentity.ActorService, Subject: lpbsidentity.TreasuryAcceptedReceiptCredit.Principal("treasury"), Verified: true, Audience: lpbsidentity.TreasuryAcceptedReceiptCredit.Audience, Scopes: []string{lpbsidentity.TreasuryAcceptedReceiptCredit.Scope}}
	require.Equal(t, http.StatusNoContent, call(base).Code)

	wrongScope := base
	wrongScope.Scopes = []string{"lpbs:admin.write"}
	require.Equal(t, http.StatusUnauthorized, call(wrongScope).Code)

	wrongPrincipal := base
	wrongPrincipal.Subject = "deployment-manager-lpbs-credit-grant"
	require.Equal(t, http.StatusUnauthorized, call(wrongPrincipal).Code)

	invalid := base
	invalid.Verified = false
	require.Equal(t, http.StatusUnauthorized, call(invalid).Code)
}

func TestAcceptedReceiptGateUsesConfiguredLocalIssuerJWKS(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	require.NoError(t, err)
	requestedPaths := 0
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/jwks.json" {
			http.NotFound(w, r)
			return
		}
		requestedPaths++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "cf2-local", "kty": "RSA", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}),
		}}})
	}))
	defer issuer.Close()
	t.Setenv("VROOLI_AUTH_SCENARIO_JWKS_URL", issuer.URL+"/.well-known/jwks.json")

	role := lpbsidentity.TreasuryAcceptedReceiptCredit
	claims := map[string]any{
		"user_id": role.Principal("treasury"), "actor_kind": "service", "scope": []string{role.Scope},
		"iss": "scenario-authenticator", "aud": []string{role.Audience}, "exp": time.Now().UTC().Add(time.Minute).Unix(),
	}
	server := &Server{servicePrincipalVerifier: lpbsServicePrincipalVerifier()}
	handler := server.requireTreasuryReceiptService(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodPost, "/api/v1/internal/crypto-funding/accepted-receipts", nil)
	request.Header.Set("Authorization", "Bearer "+signCF9ServiceToken(t, key, "cf2-local", claims))
	response := httptest.NewRecorder()
	handler(response, request)
	require.Equal(t, http.StatusNoContent, response.Code)
	require.Equal(t, 1, requestedPaths, "the LPBS role verifier must fetch the configured issuer's exact JWKS route")

	request.Header.Set("Authorization", "Bearer "+signCF9ServiceToken(t, key, "unknown-local-key", claims))
	response = httptest.NewRecorder()
	handler(response, request)
	require.Equal(t, http.StatusUnauthorized, response.Code, "a token whose key ID is absent from the configured issuer JWKS must fail closed")
}

func signCF9ServiceToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	require.NoError(t, err)
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestBrowserSessionSettlementRouteRequiresItsExactAgentManagerRole(t *testing.T) {
	call := func(principal apiidentity.Principal) *httptest.ResponseRecorder {
		server := &Server{servicePrincipalVerifier: staticServicePrincipalVerifier{principal: principal}}
		handler := server.requireAgentManagerBrowserSessionSettlement(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		request := httptest.NewRequest(http.MethodPost, "/api/v1/internal/browser-sessions/settle-and-receipt", nil)
		request.Header.Set("Authorization", "Bearer synthetic-token")
		response := httptest.NewRecorder()
		handler(response, request)
		return response
	}
	role := lpbsidentity.AgentManagerBrowserSessionSettlement
	valid := apiidentity.Principal{Kind: apiidentity.ActorService, Subject: role.Principal("agent-manager"), Verified: true, Audience: role.Audience, Scopes: []string{role.Scope}}
	require.Equal(t, http.StatusNoContent, call(valid).Code)

	wrongScope := valid
	wrongScope.Scopes = []string{"lpbs:usage.read"}
	require.Equal(t, http.StatusUnauthorized, call(wrongScope).Code)
	wrongAudience := valid
	wrongAudience.Audience = "scenario-authenticator:other-resource"
	require.Equal(t, http.StatusUnauthorized, call(wrongAudience).Code)
	wrongPrincipal := valid
	wrongPrincipal.Subject = "agent-manager"
	require.Equal(t, http.StatusUnauthorized, call(wrongPrincipal).Code)
	notVerified := valid
	notVerified.Verified = false
	require.Equal(t, http.StatusUnauthorized, call(notVerified).Code)
}

func TestDeploymentAndAnalyticsRoutesRequireTheirOwnServiceRole(t *testing.T) {
	request := func(verifier authn.TokenVerifier, wrap func(*Server, http.HandlerFunc) http.HandlerFunc) int {
		server := &Server{servicePrincipalVerifier: verifier}
		handler := wrap(server, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer synthetic-token")
		resp := httptest.NewRecorder()
		handler(resp, req)
		return resp.Code
	}
	principalFor := func(role principalrole.Role, source string) apiidentity.Principal {
		return apiidentity.Principal{Kind: apiidentity.ActorService, Subject: role.Principal(source), Verified: true, Audience: role.Audience, Scopes: []string{role.Scope}}
	}
	owner := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireReleaseOwner(next) }
	require.Equal(t, http.StatusForbidden, request(staticServicePrincipalVerifier{principal: principalFor(lpbsidentity.ScenarioToDesktopDeployment, "scenario-to-desktop")}, owner))
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: principalFor(lpbsidentity.DeploymentManagerRelease, "deployment-manager")}, owner))
	deployment := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireDeploymentPrincipal(next) }
	metrics := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireMetricsReader(next) }
	recovery := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireAdminRecovery(next) }
	profileReconcile := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireRemoteProfileReconcile(next) }
	profileRead := func(s *Server, next http.HandlerFunc) http.HandlerFunc { return s.requireRemoteProfileReader(next) }

	for _, entry := range []struct {
		source string
		role   principalrole.Role
	}{
		{source: "scenario-to-desktop", role: lpbsidentity.ScenarioToDesktopDeployment},
		{source: "deployment-manager", role: lpbsidentity.DeploymentManagerRelease},
	} {
		principal := principalFor(entry.role, entry.source)
		require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: principal}, deployment))
	}
	wrongDeployment := principalFor(lpbsidentity.CommandCenterAnalytics, "command-center")
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: wrongDeployment}, deployment))

	analytics := principalFor(lpbsidentity.CommandCenterAnalytics, "command-center")
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: analytics}, metrics))
	wrongAnalytics := principalFor(lpbsidentity.ScenarioToDesktopDeployment, "scenario-to-desktop")
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: wrongAnalytics}, metrics))

	localRecovery := principalFor(lpbsidentity.LocalAdminRecovery, "landing-page-business-suite")
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: localRecovery}, recovery))
	wrongRecovery := principalFor(lpbsidentity.TreasuryAcceptedReceiptCredit, "treasury")
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: wrongRecovery}, recovery))

	profileManager := principalFor(lpbsidentity.ScenarioToCloudRemoteProfiles, "scenario-to-cloud")
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: profileManager}, profileReconcile))
	wrongProfileManager := principalFor(lpbsidentity.ScenarioToDesktopDeployment, "scenario-to-desktop")
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: wrongProfileManager}, profileReconcile))
	profileProxy := principalFor(lpbsidentity.CommandCenterRemoteProfiles, "command-center")
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: profileProxy}, profileRead))
	wrongProfileProxy := principalFor(lpbsidentity.CommandCenterAnalytics, "command-center")
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: wrongProfileProxy}, profileRead))
	desktopCatalog := func(s *Server, next http.HandlerFunc) http.HandlerFunc {
		return s.requireScenarioToDesktopDeployment(next)
	}
	require.Equal(t, http.StatusNoContent, request(staticServicePrincipalVerifier{principal: principalFor(lpbsidentity.ScenarioToDesktopDeployment, "scenario-to-desktop")}, desktopCatalog))
	require.Equal(t, http.StatusUnauthorized, request(staticServicePrincipalVerifier{principal: principalFor(lpbsidentity.DeploymentManagerRelease, "deployment-manager")}, desktopCatalog))
}

func TestAcceptedReceiptDatabaseContextRoutesTestModeAndRejectsOtherValues(t *testing.T) {
	plain := httptest.NewRequest("POST", "/api/v1/internal/crypto-funding/accepted-receipts", nil)
	ctx, err := acceptedReceiptDatabaseContext(plain)
	require.NoError(t, err)
	require.False(t, database.IsTestMode(ctx))

	testMode := httptest.NewRequest("POST", "/api/v1/internal/crypto-funding/accepted-receipts", nil)
	testMode.Header.Set("X-Vrooli-Test-Mode", "1")
	ctx, err = acceptedReceiptDatabaseContext(testMode)
	require.NoError(t, err)
	require.True(t, database.IsTestMode(ctx))

	invalid := httptest.NewRequest("POST", "/api/v1/internal/crypto-funding/accepted-receipts", nil)
	invalid.Header.Set("X-Vrooli-Test-Mode", "true")
	_, err = acceptedReceiptDatabaseContext(invalid)
	require.Error(t, err)
}
