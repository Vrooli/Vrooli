package journal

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

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
)

func TestDenominatorReceiptUsesAuthenticatedHumanAttribution(t *testing.T) {
	const scope = "local-model-performance-denominator-review"
	const kind = "lm2-independent-denominator-review-v1"
	const audience = "scenario-authenticator:source-ledger"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"review-key","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, encode(key.N.Bytes()))
	}))
	t.Cleanup(jwks.Close)
	tokenFor := func(subject, actorKind, sessionID, aud string, methods ...string) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"sub": subject, "actor_kind": actorKind, "wc_session_id": sessionID, "amr": methods,
			"iss": "scenario-authenticator", "aud": aud, "exp": time.Now().Add(time.Hour).Unix(),
		})
		require.NoError(t, err)
		payload := encode([]byte(`{"alg":"RS256","kid":"review-key"}`)) + "." + encode(body)
		digest := sha256.Sum256([]byte(payload))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		require.NoError(t, err)
		return payload + "." + encode(signature)
	}

	config, err := authn.FromEnvironment(func(key string) string {
		return map[string]string{
			"VROOLI_AUTH_PROVIDERS":         "scenario_authenticator",
			"VROOLI_AUTH_SCENARIO_JWKS_URL": jwks.URL,
			"VROOLI_AUTH_SCENARIO_AUDIENCE": audience,
		}[key]
	})
	require.NoError(t, err)
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token == "test-agent-token" {
			return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "agent-run", Subject: "reviewer"}}, nil
		}
		return &cliutil.VerifyResult{Valid: false}, nil
	})
	_, handler := journalconnect.NewJournalServiceHandler(newHandler(t))
	newClient := func(handler http.Handler) journalconnect.JournalServiceClient {
		t.Helper()
		server := httptest.NewServer(provenance.Middleware(verifier)(authn.Middleware(config)(handler)))
		t.Cleanup(server.Close)
		return journalconnect.NewJournalServiceClient(server.Client(), server.URL)
	}
	client := newClient(handler)
	appendEntry := func(client journalconnect.JournalServiceClient, bearer, agent, operation string) (*connect.Response[journalv1.AppendEntryResponse], error) {
		req := connect.NewRequest(&journalv1.AppendEntryRequest{
			Scope: scope, Kind: kind, Body: "query-free receipt", RequestKey: "review-test",
			Correlation: &journalv1.Correlation{ActorKind: "service", RunId: "spoofed"},
		})
		req.Header().Set(cliutil.HeaderInvocationScenario, "spoofed-auth-source")
		req.Header().Set("X-Vrooli-Actor-Id", "spoofed")
		if bearer != "" {
			req.Header().Set("Authorization", "Bearer "+bearer)
		}
		req.Header().Set(cliutil.HeaderAgentIdentityToken, agent)
		req.Header().Set(cliutil.HeaderAgentOperationToken, operation)
		return client.AppendEntry(context.Background(), req)
	}

	human := tokenFor("reviewer", "human", "", audience, "pwd")
	for _, test := range []struct {
		name, bearer, agent, operation string
	}{
		{name: "unsigned attribution"},
		{name: "service", bearer: tokenFor("reviewer", "service", "", audience, "pwd")},
		{name: "delegated human", bearer: tokenFor("reviewer", "human", "console-session", audience)},
		{name: "human without signed sign-in method", bearer: tokenFor("reviewer", "human", "", audience)},
		{name: "wrong audience", bearer: tokenFor("reviewer", "human", "", "scenario-authenticator:web-console", "pwd")},
		{name: "verified agent", agent: "test-agent-token"},
		{name: "human behind verified agent", bearer: human, agent: "test-agent-token"},
		{name: "human with invalid agent proof", bearer: human, agent: "spoofed"},
		{name: "human with agent operation proof", bearer: human, operation: "spoofed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := appendEntry(client, test.bearer, test.agent, test.operation)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)
		})
	}
	_, err = appendEntry(newClient(authn.UIAvailabilityFallback(handler)), "", "", "")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	created, err := appendEntry(client, human, "", "")
	require.NoError(t, err)
	entry, err := client.GetEntry(context.Background(), connect.NewRequest(&journalv1.GetEntryRequest{
		Scope: scope, Id: created.Msg.GetEntry().GetId(),
	}))
	require.NoError(t, err)
	require.Equal(t, &journalv1.Attribution{
		ActorId: "reviewer", ActorKind: "human", SourceRuntime: "scenario_authenticator", VerificationStatus: "verified",
	}, entry.Msg.GetEntry().GetAttribution())
	require.Equal(t, &journalv1.Correlation{}, entry.Msg.GetEntry().GetCorrelation())

	replay, err := appendEntry(client, human, "", "")
	require.NoError(t, err)
	require.True(t, replay.Msg.GetExisting())
	require.Equal(t, created.Msg.GetEntry().GetId(), replay.Msg.GetEntry().GetId())
	_, err = appendEntry(client, tokenFor("second-reviewer", "human", "", audience, "pwd"), "", "")
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
}
