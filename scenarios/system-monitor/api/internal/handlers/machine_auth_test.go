package handlers

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
)

func TestMachineMutationOperatorGuard(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "local-session")
	if err := os.WriteFile(tokenPath, []byte("fixture-session-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", tokenPath)
	h := &MetricsHandler{log: slog.Default()}

	anonymous := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/rename", strings.NewReader(`{}`))
	anonymous.RemoteAddr = "127.0.0.1:43121"
	rec := httptest.NewRecorder()
	if h.requireMachineMutationOperator(rec, anonymous) {
		t.Fatal("anonymous mutation was admitted when a local session was configured")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", rec.Code)
	}

	authenticated := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/rename", strings.NewReader(`{}`))
	authenticated.RemoteAddr = "127.0.0.1:43121"
	authenticated.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	rec = httptest.NewRecorder()
	if !h.requireMachineMutationOperator(rec, authenticated) {
		t.Fatalf("valid local session was refused: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// Where a sign-in is demanded, the owner's is one, and somebody else's is not.
func TestMachinesObeyTheSignedInOwner(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "test", "n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes())}}})
	}))
	t.Cleanup(keys.Close)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_AUTH_PROVIDERS", "scenario_authenticator")
	t.Setenv("VROOLI_AUTH_SCENARIO_AUDIENCE", "scenario-authenticator:system-monitor")
	t.Setenv("VROOLI_AUTH_SCENARIO_JWKS_URL", keys.URL)
	for role, want := range map[string]bool{"owner": true, "user": false} {
		claims, _ := json.Marshal(map[string]any{"sub": "o", "iss": "scenario-authenticator", "aud": "scenario-authenticator:default", "exp": time.Now().Add(time.Hour).Unix(), "roles": []string{role}, "amr": []string{"pwd"}})
		signed := encode([]byte(`{"alg":"RS256","typ":"JWT","kid":"test"}`)) + "." + encode(claims)
		sum := sha256.Sum256([]byte(signed))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/rename", nil)
		req.AddCookie(&http.Cookie{Name: "vrooli_access_token", Value: signed + "." + encode(signature)})
		rec := httptest.NewRecorder()
		if got := (&MetricsHandler{log: slog.Default()}).requireMachineMutationOperator(rec, req); got != want {
			t.Errorf("signed in as %s: %t, %d %s", role, got, rec.Code, rec.Body)
		} else if !got && rec.Code != http.StatusForbidden {
			t.Errorf("signed in as %s: %d, want 403", role, rec.Code)
		}
	}
}

func TestMachineMutationOperatorGuardFailsClosedOnBadConfig(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "not-a-provider")
	h := &MetricsHandler{log: slog.Default()}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/forget", nil)
	rec := httptest.NewRecorder()
	if h.requireMachineMutationOperator(rec, req) {
		t.Fatal("invalid auth configuration left machine mutations open")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid configuration status = %d, want 503", rec.Code)
	}
}

func TestMachineMutationGuardFailsClosedInProductionWithoutAuth(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "")
	handler := &MetricsHandler{log: slog.Default(), config: &config.Config{Server: config.ServerConfig{Environment: "production"}}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/forget", nil)
	rec := httptest.NewRecorder()
	if handler.requireMachineMutationOperator(rec, req) {
		t.Fatal("production machine mutation admitted without configured authorization")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("production no-auth status = %d, want 503", rec.Code)
	}
}
