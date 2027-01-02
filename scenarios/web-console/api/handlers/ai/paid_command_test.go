package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/lpbsidentity"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	internalai "web-console/internal/ai"
)

type paidCommandGateway struct {
	inferenceconnect.UnimplementedInferenceServiceHandler
	calls       atomic.Int32
	otherSource atomic.Int32
	handle      func(*connect.Request[inferencev1.RunRequest], int32) *inferencev1.RunResponse
}

func (g *paidCommandGateway) Run(_ context.Context, request *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	if request.Header().Get("X-Vrooli-AI-Source") != "vrooli-credits" {
		g.otherSource.Add(1)
		return connect.NewResponse(&inferencev1.RunResponse{ValueJson: `"echo fallback"`, Validated: true}), nil
	}
	return connect.NewResponse(g.handle(request, g.calls.Add(1))), nil
}

func TestRESTPaidCommandUsesSelectedSourceAndOriginalOperation(t *testing.T) {
	const originalRoot = "c214d259-b3d9-48aa-84eb-e38de075d093"
	const freshRoot = "68d4fc98-c6b4-4b98-8467-9c2426397023"
	gateway := &paidCommandGateway{handle: func(request *connect.Request[inferencev1.RunRequest], call int32) *inferencev1.RunResponse {
		msg := request.Msg
		expectedRoot := originalRoot
		if call == 3 {
			expectedRoot = freshRoot
		}
		if msg.GetRootOperationId() != expectedRoot || msg.GetRole() != "author.generator" || !strings.Contains(msg.GetSource(), "list docs\n\nTerminal context: cwd=docs") {
			t.Errorf("Gateway command: role=%q root=%q source=%q", msg.GetRole(), msg.GetRootOperationId(), msg.GetSource())
		}
		for key, want := range map[string]string{
			"Authorization": "Bearer consumer-session", lpbsidentity.CreditCallerAuthorizationHeader: "Bearer web-console-service",
			"X-Vrooli-AI-Consent-Grant": "owner-consent",
		} {
			if got := request.Header().Get(key); got != want {
				t.Errorf("Gateway %s = %q, want %q", key, got, want)
			}
		}
		switch call {
		case 1:
			return &inferencev1.RunResponse{ValueJson: `"ls docs"`, Validated: true, ProviderCallsMade: 1}
		case 2:
			return &inferencev1.RunResponse{Error: &inferencev1.InferenceError{
				Code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, Construct: "root_operation_id",
			}}
		default:
			return &inferencev1.RunResponse{Error: &inferencev1.InferenceError{
				Code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, Construct: "account_credits",
			}}
		}
	}}
	router := paidCommandTestRouter(t, gateway, false)
	for _, tc := range []struct {
		root     string
		status   int
		code     string
		canRetry bool
	}{
		{root: originalRoot, status: http.StatusOK},
		{root: originalRoot, status: http.StatusConflict, code: "outcome_uncertain", canRetry: true},
		{root: freshRoot, status: http.StatusPaymentRequired, code: monetization.ErrorCreditsRequired},
	} {
		response := paidCommandTestRequest(router, tc.root, true, true)
		if response.Code != tc.status {
			t.Fatalf("status = %d, want %d; body = %s", response.Code, tc.status, response.Body.String())
		}
		// The shared error envelope omits false retry flags.
		var body struct {
			Command *string           `json:"command"`
			Code    string            `json:"code"`
			Retry   bool              `json:"retry"`
			Details map[string]string `json:"details"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if tc.status == http.StatusOK {
			if body.Command == nil || *body.Command != "ls docs" {
				t.Fatalf("unexpected command in %s", response.Body.String())
			}
		} else if body.Command != nil || body.Code != tc.code || body.Retry != tc.canRetry {
			t.Fatalf("unexpected structured error: %+v", body)
		}
		if tc.status == http.StatusConflict {
			details := body.Details
			if details["operation_id"] != tc.root {
				t.Fatalf("operation ID = %v, want %q", details["operation_id"], tc.root)
			}
		}
	}
	if gateway.calls.Load() != 3 || gateway.otherSource.Load() != 0 {
		t.Fatalf("calls = %d paid, %d other", gateway.calls.Load(), gateway.otherSource.Load())
	}
}

func TestRESTPaidCommandRefusesMissingOrInvalidCallerRoot(t *testing.T) {
	gateway := &paidCommandGateway{handle: func(*connect.Request[inferencev1.RunRequest], int32) *inferencev1.RunResponse {
		t.Error("paid request dispatched without a valid caller root")
		return &inferencev1.RunResponse{}
	}}
	router := paidCommandTestRouter(t, gateway, true)
	for _, root := range []string{"", "too-short", strings.Repeat("x", 129), strings.Repeat("x", 31) + " space"} {
		if response := paidCommandTestRequest(router, root, true, true); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "X-Idempotency-Key") {
			t.Fatalf("root %q status = %d, body = %s", root, response.Code, response.Body.String())
		}
	}
	if response := paidCommandTestRequest(router, "", false, true); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "echo fallback") {
		t.Fatalf("unselected paid source without root should fall back safely: %d %s", response.Code, response.Body.String())
	}
	if gateway.calls.Load() != 0 || gateway.otherSource.Load() != 1 {
		t.Fatalf("calls = %d paid, %d other", gateway.calls.Load(), gateway.otherSource.Load())
	}
}

func TestRESTProviderChainKeepsPaidRefusalTerminal(t *testing.T) {
	for _, tc := range []struct {
		code      inferencev1.InferenceErrorCode
		construct string
		calls     int32
		status    int
	}{
		{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, "account_credits", 0, http.StatusPaymentRequired},
		{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, "root_operation_id", 0, http.StatusConflict},
		{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED, "", 1, http.StatusConflict},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			gateway := &paidCommandGateway{handle: func(*connect.Request[inferencev1.RunRequest], int32) *inferencev1.RunResponse {
				return &inferencev1.RunResponse{
					Error:             &inferencev1.InferenceError{Code: tc.code, Construct: tc.construct},
					ProviderCallsMade: tc.calls,
				}
			}}
			router := paidCommandTestRouter(t, gateway, true)
			root := "c214d259-b3d9-48aa-84eb-e38de075d093"
			if response := paidCommandTestRequest(router, root, false, true); response.Code != tc.status {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, tc.status, response.Body.String())
			}
			if gateway.calls.Load() != 1 || gateway.otherSource.Load() != 0 {
				t.Fatalf("calls = %d paid, %d other", gateway.calls.Load(), gateway.otherSource.Load())
			}
			if response := paidCommandTestRequest(router, root, false, false); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "echo fallback") {
				t.Fatalf("signed-out fallback = %d, %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestRESTPaidCommandReturnsUncertaintyForEmptyExtractedCommand(t *testing.T) {
	gateway := &paidCommandGateway{handle: func(*connect.Request[inferencev1.RunRequest], int32) *inferencev1.RunResponse {
		return &inferencev1.RunResponse{ValueJson: "\"```bash\\n```\"", Validated: true, ProviderCallsMade: 1}
	}}
	router := paidCommandTestRouter(t, gateway, false)
	response := paidCommandTestRequest(router, "c214d259-b3d9-48aa-84eb-e38de075d093", true, true)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "outcome_uncertain") {
		t.Fatalf("status = %d, want 409 uncertainty; body = %s", response.Code, response.Body.String())
	}
	if gateway.calls.Load() != 1 || gateway.otherSource.Load() != 0 {
		t.Fatalf("calls = %d paid, %d other", gateway.calls.Load(), gateway.otherSource.Load())
	}
}

func paidCommandTestRouter(t *testing.T, gateway *paidCommandGateway, paidFirst bool) *mux.Router {
	t.Helper()
	_, handler := inferenceconnect.NewInferenceServiceHandler(gateway)
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	newProvider := func(source, name string) *internalai.GatewayProvider {
		return &internalai.GatewayProvider{
			Source: source, ProviderName: name,
			PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacySource: "fixture",
			ResolveCreditCallerAuthorization: func(context.Context) (string, error) { return "web-console-service", nil },
			ResolveURL:                       func(context.Context) (string, error) { return upstream.URL, nil },
			Client:                           upstream.Client(),
		}
	}
	config := internalai.NewMemConfigStore()
	if paidFirst {
		config.UpdateConfig(context.Background(), "vrooli", true, 0, 30, 0)
	}
	chain := internalai.NewChain(newProvider("local", "ollama"), newProvider("own-key", "openrouter"), newProvider("vrooli-credits", "vrooli"))
	service := internalai.NewService(chain, config, &internalai.SystemContext{}, nil, nil, nil)
	router := mux.NewRouter()
	Module(&Adapter{Backend: service}, nil).Mount(router)
	return router
}

func paidCommandTestRequest(router http.Handler, root string, pinPaid, signedIn bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/generate", strings.NewReader(`{"prompt":"list docs","context":"cwd=docs"}`))
	request.Header.Set("X-Idempotency-Key", root)
	request.Header.Set("X-Vrooli-AI-Consent-Grant", "owner-consent")
	request.Header.Set("X-Vrooli-AI-Consent-Source", "vrooli-credits")
	if signedIn {
		request.Header.Set("Authorization", "Bearer consumer-session")
	}
	if pinPaid {
		request.Header.Set("X-Vrooli-AI-Source", "vrooli-credits")
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
