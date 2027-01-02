package wiring

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func TestOwnerUsesHTTPNativeVerifier(t *testing.T) {
	for _, providers := range []string{"", "scenario_authenticator"} {
		cfg, owner, err := agentAuthentication(func(k string) string {
			switch k {
			case "VROOLI_AUTH_PROVIDERS":
				return providers
			case "VROOLI_AUTH_SCENARIO_AUDIENCE":
				return "scenario-authenticator:agent-manager"
			}
			return ""
		})
		if err != nil || len(cfg.Providers) != 1 || owner == nil {
			t.Fatal(err)
		}
		verifier, ok := cfg.Providers[0].(*authn.JWTVerifier)
		if !ok || owner != verifier || verifier.Source() != identity.SourceScenarioAuthenticator {
			t.Fatal("owner credential would be verified independently of the native HTTP provider")
		}
	}
}

// TestOwnerSignInIsAcceptedAtHTTPAdmission pins the shared owner check on the
// HTTP surface: the installation's one owner sign-in (audience
// "scenario-authenticator:default", role "owner", method "pwd") is admitted
// alongside the agent-manager resource audience, while an unrelated app's
// audience stays refused. This is the server half of the CLI password step-up;
// without it a locally-present operator is refused for want of a token minted
// for this one resource.
func TestOwnerSignInIsAcceptedAtHTTPAdmission(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(ownerJWKSHandler(key))
	defer jwks.Close()

	cfg, _, err := agentHTTPAuthentication(func(k string) string {
		switch k {
		case "VROOLI_AUTH_PROVIDERS":
			return "scenario_authenticator"
		case "VROOLI_AUTH_SCENARIO_AUDIENCE":
			return "scenario-authenticator:agent-manager"
		case "VROOLI_AUTH_SCENARIO_JWKS_URL":
			return jwks.URL
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}

	ownerToken := ownerJWT(t, key, "scenario-authenticator:default", []string{"owner"}, []string{"pwd"})
	baseline := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{
		Audience: "scenario-authenticator:agent-manager", AcceptedAudiences: []string{"scenario-authenticator:default"}, JWKSURL: jwks.URL,
	})
	if _, verifyErr := baseline.Verify(context.Background(), ownerToken); verifyErr != nil {
		t.Fatalf("baseline verifier refused the owner sign-in token: %v", verifyErr)
	}

	admitted := func(token string) bool {
		req := httptest.NewRequest(http.MethodPost, "/agent_manager.v1.AgentManagerService/ReconcilePermissionPolicy", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		principal, authErr := cfg.Authenticate(req.Context(), req)
		return authErr == nil && principal.Verified && principal.IsHuman()
	}

	if !admitted(ownerJWT(t, key, "scenario-authenticator:default", []string{"owner"}, []string{"pwd"})) {
		t.Fatal("the installation owner sign-in was refused at HTTP admission")
	}
	if !admitted(ownerJWT(t, key, "scenario-authenticator:agent-manager", []string{"user"}, nil)) {
		t.Fatal("the agent-manager resource audience was refused at HTTP admission")
	}
	if admitted(ownerJWT(t, key, "scenario-authenticator:some-other-app", []string{"owner"}, []string{"pwd"})) {
		t.Fatal("an unrelated app's audience was admitted")
	}
}

func ownerJWKSHandler(key *rsa.PrivateKey) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"test-key","kty":"RSA","alg":"RS256","n":%q,"e":%q}]}`,
			base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}))
	})
}

func ownerJWT(t *testing.T, key *rsa.PrivateKey, audience string, roles, methods []string) string {
	t.Helper()
	claims := map[string]any{
		"sub": "owner-fixture", "iss": "scenario-authenticator", "aud": audience,
		"exp": time.Now().Add(time.Hour).Unix(), "roles": roles,
	}
	if methods != nil {
		claims["amr"] = methods
	}
	header, err := json.Marshal(map[string]any{"alg": "RS256", "kid": "test-key", "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	encodedHeader := base64.RawURLEncoding.EncodeToString(header)
	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	input := encodedHeader + "." + encodedPayload
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(signature)
}
