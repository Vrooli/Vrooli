package identity_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	inferenceHTTP "ai-gateway/handlers/inference"
	consentHTTP "ai-gateway/handlers/privacyconsent"
	"ai-gateway/internal/inference"
	"ai-gateway/internal/privacyconsent"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestDeviceControlVisionConsent sends a real Chromium observation through
// the signed Gateway boundary. Only the model command is simulated. No
// account endpoint, credential store, or driver is discovered on the host.
func TestDeviceControlVisionConsent(t *testing.T) {
	root := os.Getenv("DEVICE_CONTROL_TEST_DRIVER_ROOT")
	if root == "" {
		t.Skip("requires Device Control's isolated Chromium fixture")
	}
	require.True(t, filepath.IsAbs(root))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	home := t.TempDir()
	api := filepath.Join("..", "..", "..", "..", "device-control", "api")
	binary := filepath.Join(home, "browser.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", binary, "./browser")
	build.Dir = api
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)

	dbPath := filepath.Join(home, "gateway.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(inference.AttemptSchema)))
	store, err := privacyconsent.New(db, time.Now)
	require.NoError(t, err)
	roles, err := rolecatalog.LoadCatalog(filepath.Join("..", "..", "..", "config", "inference-role-catalog.json"))
	require.NoError(t, err)
	issuer, sign := consentIssuer(t)
	token := sign("fixture-"+randomConsentTestID(t), "fixture@example.invalid")
	model := &visionModel{}
	repo, err := inference.NewResourceRepository(roles, []providers.Adapter{{Provider: providers.ProviderOpenRouter, CommandName: "offline-openrouter", Locality: "remote", Runner: model}}, inference.NewSQLAttemptLedger(db))
	require.NoError(t, err)
	repo.SetRemoteConsentVerifier(store)
	router := mux.NewRouter()
	router.PathPrefix("/api/v1/ai/privacy-consent").Handler(consentHTTP.New(store))
	inferenceHTTP.Module(inferenceHTTP.Deps{Service: inference.NewService(repo), RunCallerVerifier: issuer}).Mount(router)
	var attempts atomic.Int32
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == inferenceconnect.InferenceServiceRunProcedure {
				data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				var msg inferencev1.RunRequest
				if err != nil || protojson.Unmarshal(data, &msg) != nil || msg.Role != "extract.structured" || msg.PrivacyProvenance != "device_control.vision_navigation" ||
					msg.PrivacyClass != sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL || msg.Profile != sharedv1.Profile_PROFILE_REMOTE_ONLY ||
					msg.RootOperationId == "" || r.Header.Get("X-Vrooli-AI-Source") != "own-key" || !bytes.Contains(data, []byte("consent-fixture-marker")) || !bytes.Contains(data, []byte("Review")) {
					t.Error("unexpected Device Control role, disclosure, browser evidence or operation")
				}
				r.Body = io.NopCloser(bytes.NewReader(data))
				attempts.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	server := httptest.NewServer(authn.Middleware(issuer.ConsentAuthentication())(router))
	defer server.Close()
	issued := issueConsentGrant(t, server.Client(), server.URL, token, "own-key", 1)
	config, err := json.Marshal(map[string]string{"Gateway": server.URL, "Token": token, "Receipt": issued.Receipt, "GrantID": issued.Grant.ID})
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestVisionConsentJourney$", "-test.timeout=120s")
	cmd.Dir = api
	cmd.Env = []string{"HOME=" + home, "APP_DATA_DIR=" + home, "PATH=" + os.Getenv("PATH"), "DEVICE_CONTROL_TEST_CONSENT=1", "DEVICE_CONTROL_TEST_DRIVER_ROOT=" + root}
	for _, key := range []string{"DEVICE_CONTROL_TEST_BROWSER_EXECUTABLE_PATH", "PLAYWRIGHT_BROWSERS_PATH", "CHROME_DEVEL_SANDBOX"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdin = bytes.NewReader(config)
	output, err = cmd.CombinedOutput()
	for _, secret := range []string{token, issued.Receipt, "offline-openrouter-key-marker"} {
		require.False(t, bytes.Contains(output, []byte(secret)), "sensitive value escaped in browser logs")
	}
	require.NoError(t, err, "%s", output)
	require.EqualValues(t, 2, attempts.Load(), "one explicit use, one rejected replay after revocation")
	require.EqualValues(t, 1, model.calls.Load())
	entries := listConsentGrants(t, server.Client(), server.URL, token)
	require.Len(t, entries, 1)
	require.NotNil(t, entries[0].RevokedAt)
	var hostedAttempts int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_gateway_inference_attempts").Scan(&hostedAttempts))
	require.Zero(t, hostedAttempts, "own-key inference must not charge a hosted account")
	require.NoError(t, db.Close())
	file, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	for _, marker := range []string{token, issued.Receipt, "offline-openrouter-key-marker", "consent-fixture-marker", "fixture task complete"} {
		require.False(t, bytes.Contains(file, []byte(marker)), "private content leaked into the consent or usage store")
	}
}

type visionModel struct{ calls atomic.Int32 }

func (m *visionModel) Run(_ context.Context, c providers.Command) (providers.Result, error) {
	if c.Name != "offline-openrouter" {
		return providers.Result{}, fmt.Errorf("unexpected provider")
	}
	switch {
	case strings.HasPrefix(c.String(), "offline-openrouter policy resolve --role extract.structured "):
		return providers.Result{Stdout: `{"role":"extract.structured","model":"fixture/openrouter"}`}, nil
	case strings.HasPrefix(c.String(), "offline-openrouter generate --role extract.structured "):
		m.calls.Add(1)
		return providers.Result{Stdout: `{"choices":[{"message":{"content":"{\"action\":{\"type\":\"done\"},\"reasoning\":\"fixture task complete\",\"goalAchieved\":true,\"confidence\":1}"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`}, nil
	}
	return providers.Result{}, fmt.Errorf("unexpected provider action")
}
