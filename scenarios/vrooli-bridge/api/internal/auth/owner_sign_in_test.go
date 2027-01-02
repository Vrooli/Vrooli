package auth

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

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach/jobcase"
)

type authenticatorAt string

func (a authenticatorAt) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(a), nil
}

func TestValidate_AcceptsTheOwnerSignInMadeInAnotherApp(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"k","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))
	}))
	defer server.Close()
	sign := func(audience any, claims map[string]any) string {
		claims["sub"], claims["iss"], claims["aud"], claims["exp"] = "owner-1", AuthScenarioSlug, audience, time.Now().Add(time.Hour).Unix()
		encode := func(v any) string {
			raw, err := json.Marshal(v)
			require.NoError(t, err)
			return base64.RawURLEncoding.EncodeToString(raw)
		}
		input := encode(map[string]string{"alg": "RS256", "kid": "k"}) + "." + encode(claims)
		sum := sha256.Sum256([]byte(input))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		require.NoError(t, err)
		return input + "." + base64.RawURLEncoding.EncodeToString(signature)
	}
	c := NewClient(ClientConfig{Resolver: authenticatorAt(server.URL), Audience: "scenario-authenticator:vrooli-bridge"})

	id, err := c.Validate(context.Background(), sign(AuthExpectedAudience, map[string]any{"roles": []string{"owner"}, "amr": []string{"pwd"}}))
	require.NoError(t, err)
	require.Equal(t, "owner-1", id.OwnerID)

	for name, claims := range map[string]map[string]any{
		"had without a password": {"roles": []string{"owner"}},
		"another account":        {"roles": []string{"user"}, "amr": []string{"pwd"}},
	} {
		_, err := c.Validate(context.Background(), sign(AuthExpectedAudience, claims))
		require.ErrorIs(t, err, ErrUnauthenticated, name)
	}

	// The verifier reports the signed actor kind, even if it differs from
	// its fallback. Neither audience may silently recast the caller.
	service := map[string]any{"actor_kind": "service", "scope": []string{DispatchServiceScope}}
	id, err = c.Validate(context.Background(), sign(DispatchServiceAudience, service))
	require.NoError(t, err)
	require.Equal(t, identity.ActorService, id.Kind)
	require.Equal(t, []string{DispatchServiceScope}, id.Scopes)
	for _, audience := range []any{"scenario-authenticator:vrooli-bridge", []string{"scenario-authenticator:vrooli-bridge", DispatchServiceAudience}} {
		_, err = c.Validate(context.Background(), sign(audience, service))
		require.ErrorIs(t, err, ErrUnauthenticated)
	}
	for _, kind := range []string{"", "agent", "human"} {
		_, err = c.Validate(context.Background(), sign(DispatchServiceAudience, map[string]any{"actor_kind": kind, "scope": []string{DispatchServiceScope}}))
		require.ErrorIs(t, err, ErrUnauthenticated)
	}

	t.Run("a case identity has no general access", func(t *testing.T) {
		job := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "node", OS: "windows", Arch: "amd64", RequestID: "case-1", Scenario: "vrooli", Verb: jobcase.Inventory, Args: []string{"--json"}, TimeoutSeconds: 30}
		until := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
		scope, err := job.Scope("owner-1", until)
		require.NoError(t, err)
		for _, scopes := range [][]string{{scope}, {DispatchServiceScope, scope}} {
			id, err := c.Validate(t.Context(), sign(DispatchServiceAudience, map[string]any{"actor_kind": "service", "scope": scopes}))
			require.NoError(t, err)
			ctx := WithIdentity(t.Context(), id)
			_, ok := OwnerFromContext(ctx)
			require.False(t, ok)
			_, err = RequireOwner(ctx)
			require.ErrorIs(t, err, ErrUnauthenticated)
			_, err = RequireDispatchCaller(ctx)
			require.ErrorIs(t, err, ErrDispatchServiceScope)
			caller, end, err := CaseCaller(ctx)
			if len(scopes) == 1 {
				require.NoError(t, err)
				require.Equal(t, scope, caller.Scopes[0])
				require.Equal(t, until, end)
			} else {
				require.ErrorIs(t, err, ErrCaseDenied)
			}
		}
	})
}
