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
	sign := func(audience string, claims map[string]any) string {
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
}
