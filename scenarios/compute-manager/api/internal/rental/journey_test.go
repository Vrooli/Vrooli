//go:build journey

// The journey runs Compute Manager's rental engine against a real Treasury in a
// scratch home. Agent Manager's and the authenticator's answers are stood in.
//
//	go test -tags journey -count=1 ./internal/rental -run Journey
package rental_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"compute-manager/internal/integration"
	"compute-manager/internal/rental"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// stand answers as Agent Manager (who an agent is) and as the authenticator
// (the key the owner's sign-in is signed with).
func stand(t *testing.T) (url string, ownerSignIn string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/identity/verify" {
			var in struct{ Token string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": in.Token == "proof", "claims": map[string]any{
				"run_id": "run-1", "subject": "owner", "profile_key": "test-fixer", "exp": time.Now().Add(time.Hour).Unix(),
			}})
			return
		}
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"k","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))
	}))
	t.Cleanup(server.Close)
	encode := func(v any) string {
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	input := encode(map[string]string{"alg": "RS256", "kid": "k"}) + "." + encode(map[string]any{
		"sub": "owner", "iss": "scenario-authenticator", "aud": "scenario-authenticator:default",
		"exp": time.Now().Add(time.Hour).Unix(), "roles": []string{"owner"}, "amr": []string{"pwd"},
	})
	sum := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	require.NoError(t, err)
	return server.URL, "Bearer " + input + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func treasury(t *testing.T, standURL string) string {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "treasury-api")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = "../../../../treasury/api"
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())

	run := exec.Command(binary)
	run.Dir = dir
	// Nothing of the live installation: its own home, and no address to it.
	run.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + dir, "VROOLI_HOME=" + dir + "/vrooli", "VROOLI_STORAGE_ROOT=" + dir + "/storage",
		"VROOLI_ROOT=" + dir, "VROOLI_LIFECYCLE_MANAGED=true", fmt.Sprintf("API_PORT=%d", port),
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", "VROOLI_CREDENTIAL_BACKEND=encrypted-file", "VROOLI_API_PORT=1",
		"AGENT_MANAGER_API_URL=" + standURL, "TREASURY_OPERATOR_JWKS_URL=" + standURL + "/jwks",
		"NOTIFICATION_HUB_API_URL=http://127.0.0.1:1", "TREASURY_DECISION_HUB_API_URL=http://127.0.0.1:1",
		"VROOLI_EVENTS_API_BASE=http://127.0.0.1:1", "OFFER_DESK_BASE_URL=http://127.0.0.1:1", "X402_FACILITATOR_URL=http://127.0.0.1:1",
	}
	said, err := os.Create(filepath.Join(dir, "treasury.log"))
	require.NoError(t, err)
	run.Stdout, run.Stderr = said, said
	require.NoError(t, run.Start())
	t.Cleanup(func() {
		_ = run.Process.Kill()
		_ = run.Wait()
		if t.Failed() {
			text, _ := os.ReadFile(said.Name())
			t.Logf("Treasury said:\n%s", text[max(0, len(text)-4000):])
		}
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	require.Eventually(t, func() bool {
		res, err := http.Get(url + "/health")
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	}, time.Minute, 200*time.Millisecond)
	return url
}

// asAgent runs f inside a request whose agent proof Compute Manager verified.
func asAgent(f func(context.Context)) {
	verified := provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-1", Subject: "owner"}}, nil
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-Agent-Identity-Token", "proof")
	provenance.Middleware(verified)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { f(r.Context()) })).ServeHTTP(httptest.NewRecorder(), r)
}

func TestJourneyOfAnAgentThatAsks(t *testing.T) {
	standURL, signIn := stand(t)
	url := treasury(t, standURL)
	real := &integration.Treasury{
		Resolve: func(context.Context, string) (string, error) { return url, nil },
		Convert: func(_ context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
			return &sharedv1.Money{Currency: currency, Micros: m.GetMicros()}, nil
		},
	}
	j := rental.NewJourney(t, real)
	agent := rental.Actor{Owner: "test-fixer", Everything: true, Agent: &rental.Agent{ID: "test-fixer", Name: "test-fixer"}}
	person := rental.Actor{Owner: "owner", Everything: true, SignIn: signIn}
	const waiting = rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER

	asAgent(func(ctx context.Context) {
		review, err := j.Engine().Review(ctx, agent, j.Hour())
		require.NoError(t, err)
		press := func(key string) (*rental.Operation, error) { return j.Engine().Apply(ctx, agent, review.Digest, key) }

		// No allowance: it waits for the person, and nothing is rented.
		first, err := press("journey-press-1")
		require.NoError(t, err)
		require.Equal(t, waiting, first.State, first.Reason)
		require.NotEmpty(t, first.Approval)
		assert.Equal(t, 0, j.Rented())

		// The person says yes; the same request has gone through, once.
		_, err = j.Engine().Answer(context.Background(), person, first.ID, true, "")
		require.NoError(t, err)
		again, err := press("journey-press-1")
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
		assert.Equal(t, 1, j.Rented())

		// The person switches this agent on. It now rents without asking.
		list, err := real.List(context.Background(), signIn)
		require.NoError(t, err)
		require.Len(t, list, 1)
		dollars := func(n int64) *sharedv1.Money {
			return &sharedv1.Money{Currency: review.AtMost.GetCurrency(), Micros: n * 1_000_000}
		}
		_, err = real.Set(context.Background(), signIn, &accountsv1.AgentAllowance{AgentId: list[0].AgentId, Enabled: true, Weekly: dollars(10), AskAbove: dollars(5)})
		require.NoError(t, err)
		next, err := j.Engine().Review(ctx, agent, j.Hour())
		require.NoError(t, err)
		op, err := j.Engine().Apply(ctx, agent, next.Digest, "journey-press-2")
		require.NoError(t, err)
		assert.NotEqual(t, waiting, op.State, op.Reason)
		assert.Equal(t, 2, j.Rented())
		list, err = real.List(context.Background(), signIn)
		require.NoError(t, err)
		assert.Positive(t, list[0].SpentThisWeek.GetMicros())
	})
}
