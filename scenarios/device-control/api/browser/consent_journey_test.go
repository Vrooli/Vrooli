package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai/aiconnect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai"
	navigation "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/vision_navigation"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/vision"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// TestVisionConsentJourney is the Device Control half of AI Gateway's
// TestDeviceControlVisionConsent. Only the parent can supply the synthetic
// account, consent and ephemeral endpoint, all on a private pipe.
func TestVisionConsentJourney(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_TEST_CONSENT") != "1" {
		t.Skip("invoked by AI Gateway")
	}
	var cfg struct{ Gateway, Token, GrantID, Receipt string }
	require.NoError(t, json.NewDecoder(io.LimitReader(os.Stdin, 16384)).Decode(&cfg))
	gateway, err := url.Parse(cfg.Gateway)
	require.NoError(t, err)
	require.True(t, gateway.Scheme == "http" && gateway.Hostname() == "127.0.0.1" && gateway.Port() != "" && gateway.User == nil && gateway.Path == "" && gateway.RawQuery == "" && gateway.Fragment == "")
	require.True(t, cfg.Token != "" && cfg.Receipt != "" && cfg.GrantID != "")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	log := logrus.New()
	const sentinel = "offline-openrouter-key-marker"
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer func() {
		for _, private := range []string{cfg.Token, cfg.Receipt, sentinel, "consent-fixture-marker"} {
			if strings.Contains(logs.String(), private) {
				t.Error("private value escaped into Device Control logs")
			}
		}
	}()
	root := chi.NewRouter()
	owner := httptest.NewUnstartedServer(operator.Open(root))
	client := drivertest.IsolatedForOwner(t, owner)
	manager := session.NewManagerWithClient(client, session.WithLogger(log))
	navigator := vision.NewPlaywrightVisionNavigator(log, vision.WithPlaywrightSessionBroker(manager))
	registry := vision.NewNavigatorRegistry()
	registry.Register(navigator)
	authority, err := (&testutil.CredentialStore{}).Authority()
	require.NoError(t, err)
	id, err := credentialauthority.ParseIdentity("vrooli/openrouter")
	require.NoError(t, err)
	require.NoError(t, authority.Put(id, "api-key", sentinel))
	service := navigation.Module(navigation.Deps{CallbackBase: "http://" + owner.Listener.Addr().String(), Logger: log, Registry: registry, Tracker: navigator, CredentialAuthority: authority})
	// The account resolver supplies its cached user token only on explicit
	// online calls. The grant and its owner are independently verified by Gateway.
	account := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(monetization.WithAccessToken(r.Context(), cfg.Token)))
		})
	}
	service.Handler = admitBrowserRPC(service.Handler, chi.Chain(ai.PrivacyConsentContextMiddleware, ai.OnlineOnly(account)), nil)
	connectx.RegisterChi(root, service)
	callback := ai.NewVisionNavigationHandler(log, ai.WithPlaywrightNavigator(navigator))
	root.With(driver.CallbackOnly).Post("/api/v1/browser/internal/ai-navigate/callback", callback.HandleAINavigateCallback)
	// The isolated driver can only call its owner. Relay just the signed
	// inference method to the parent fixture, never to a discovered service.
	relay := httputil.NewSingleHostReverseProxy(gateway)
	relay.Transport = &http.Transport{DialContext: (&net.Dialer{Timeout: time.Second}).DialContext}
	root.Post(inferenceconnect.InferenceServiceRunProcedure, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+cfg.Token || r.Header.Get("X-Vrooli-AI-Consent-Grant") != cfg.Receipt {
			t.Error("driver omitted or changed the private account or grant")
			w.WriteHeader(403)
			return
		}
		relay.ServeHTTP(w, r)
	})
	root.Get("/fixture", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!doctype html><title>Fixture</title><h1>Ready</h1><button>Review</button>")
	})
	owner.Start()
	defer owner.Close()
	defer manager.CloseAll(context.Background())
	tab, err := manager.Create(ctx, session.Spec{ExecutionID: uuid.New(), WorkflowID: uuid.New(), Mode: session.ModeExecution, ReuseMode: "fresh"})
	require.NoError(t, err)
	_, err = tab.Navigate(ctx, owner.URL+"/fixture", session.WithWaitUntil("domcontentloaded"))
	require.NoError(t, err)
	api := aiconnect.NewVisionNavigationServiceClient(owner.Client(), owner.URL)
	start := func(receipt string) (*connect.Response[aiv1.StartNavigationResponse], error) {
		msg := connect.NewRequest(&aiv1.StartNavigationRequest{SessionId: tab.ID(), Prompt: "Is the Ready heading visible? consent-fixture-marker", Model: "remote_only", MaxSteps: 1, ObservationMode: "accessibility-only", EffectPolicy: "read_only", AiSource: "own-key"})
		msg.Header().Set("X-Vrooli-AI-Consent-Source", "own-key")
		if receipt != "" {
			msg.Header().Set("X-Vrooli-AI-Consent-Grant", receipt)
		}
		return api.StartNavigation(ctx, msg)
	}
	run := func(want vision.NavigationStatus) *aiv1.GetNavigationStatusResponse {
		t.Helper()
		started, err := start(cfg.Receipt)
		require.NoError(t, err)
		result, err := api.GetNavigationStatus(ctx, connect.NewRequest(&aiv1.GetNavigationStatusRequest{NavigationId: started.Msg.GetNavigationId(), WaitMillis: 30000}))
		require.NoError(t, err)
		require.True(t, result.Msg.Terminal)
		require.Equal(t, string(want), result.Msg.Status)
		require.Equal(t, tab.ID(), result.Msg.SessionId)
		for _, private := range []string{cfg.Token, cfg.Receipt, sentinel} {
			require.False(t, strings.Contains(result.Msg.String(), private), "sensitive value escaped in navigation status")
		}
		return result.Msg
	}
	_, err = start("")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	accepted := run(vision.StatusCompleted)
	require.Len(t, accepted.Steps, 1)
	require.Equal(t, "done", accepted.Steps[0].ActionType)
	receipt := accepted.Steps[0].InferenceReceipt
	require.NotNil(t, receipt)
	require.Equal(t, "own-key", receipt.Source)
	require.Equal(t, "openrouter", receipt.Provider)
	require.NotEmpty(t, receipt.RootOperationId)
	require.EqualValues(t, 1, receipt.ProviderCallsMade)
	require.Equal(t, "2", receipt.InputTokens)
	require.Equal(t, "1", receipt.OutputTokens)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, cfg.Gateway+"/api/v1/ai/privacy-consent/"+url.PathEscape(cfg.GrantID), nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	resp, err := owner.Client().Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	run(vision.StatusFailed)
}
