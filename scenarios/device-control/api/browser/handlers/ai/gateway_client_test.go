package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lpbsidentity"

	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type gatewayFixture struct {
	t                   *testing.T
	request             *inferencev1.RunRequest
	source              string
	token               string
	callerAuthorization string
	response            *inferencev1.RunResponse
	err                 error
}

func (f *gatewayFixture) Run(_ context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	f.request = req.Msg
	f.source = req.Header().Get("X-Vrooli-AI-Source")
	f.token = strings.TrimPrefix(req.Header().Get("Authorization"), "Bearer ")
	f.callerAuthorization = req.Header().Get(lpbsidentity.CreditCallerAuthorizationHeader)
	if f.err != nil {
		return nil, f.err
	}
	encoded, err := json.Marshal(`[ {"text":"Search"} ]`)
	require.NoError(f.t, err)
	if f.response != nil {
		return connect.NewResponse(f.response), nil
	}
	return connect.NewResponse(&inferencev1.RunResponse{ValueJson: string(encoded)}), nil
}

func TestGatewayRolePromptClientRetainsRecoveryIDOnTransportFailure(t *testing.T) {
	fixture := &gatewayFixture{t: t, err: connect.NewError(connect.CodeUnavailable, errors.New("connection interrupted"))}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	operationID := "aabbccddeeff00112233445566778899"
	client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
	_, err := client.ExecutePromptWithRole(WithGatewayRootOperationID(context.Background(), operationID), "write.default", "return JSON")
	require.Error(t, err)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.ErrorContains(t, err, "root_operation_id="+operationID)
	connectError, ok := err.(*connect.Error)
	require.True(t, ok)
	require.Equal(t, operationID, connectError.Meta().Get("X-Vrooli-Root-Operation-ID"))
}

func (*gatewayFixture) RunBatch(context.Context, *connect.Request[inferencev1.RunBatchRequest]) (*connect.Response[inferencev1.RunBatchResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}
func (*gatewayFixture) Embed(context.Context, *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}
func (*gatewayFixture) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}
func (*gatewayFixture) DecideBatch(context.Context, *connect.Request[inferencev1.DecideBatchRequest]) (*connect.Response[inferencev1.DecideBatchResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

func TestGatewayRolePromptClientUsesSharedGatewayAndSession(t *testing.T) {
	fixture := &gatewayFixture{t: t}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx := monetization.WithAccessToken(context.Background(), "session-token")
	ctx = withConsent(ctx, "own-key")
	ctx = WithGatewayBrowserSessionBinding(ctx, &inferencev1.BrowserSessionBinding{RunId: "87026a72-90ba-4e0b-9897-b2b09dc8a750", SessionId: "bas-session-1", GrantReceipt: "grant-receipt"})
	client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
	got, err := client.ExecutePromptWithRole(ctx, "write.default", "return JSON")
	require.NoError(t, err)
	require.Equal(t, `[ {"text":"Search"} ]`, got)
	require.Equal(t, "own-key", fixture.source)
	require.Equal(t, "session-token", fixture.token)
	require.Equal(t, "return JSON", fixture.request.GetSource())
	require.Equal(t, "write.default", fixture.request.GetRole())
	require.Equal(t, sharedv1.Profile_PROFILE_REMOTE_ONLY, fixture.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, fixture.request.GetPrivacyClass())
	require.Equal(t, browserPrivacySource, fixture.request.GetPrivacyProvenance())
	require.Len(t, fixture.request.GetRootOperationId(), 36)
	require.Equal(t, "bas-session-1", fixture.request.GetBrowserSession().GetSessionId())
	require.NotContains(t, fixture.request.GetSource(), "legacy-raw-key")
}

func TestGatewayRolePromptClientForwardsScenarioPrincipalSeparatelyFromUser(t *testing.T) {
	fixture := &gatewayFixture{t: t}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := &gatewayRolePromptClient{
		resolveURL:                       func(context.Context) (string, error) { return server.URL, nil },
		httpClient:                       server.Client(),
		resolveCreditCallerAuthorization: func(context.Context) (string, error) { return "signed-bas-principal", nil },
	}
	ctx := monetization.WithAccessToken(monetization.WithSnapshot(context.Background(), &monetization.Snapshot{ExpiresAt: time.Now().Add(time.Hour), Status: monetization.StatusActive,
		Features:        []string{monetization.FeatureAI},
		AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: "device-control", Status: "active", Features: []string{monetization.FeatureAI}}},
	}), "human-session-token")
	ctx = withConsent(ctx, "vrooli-credits")
	if _, err := client.ExecutePromptWithRole(ctx, "write.default", "synthetic prompt"); err != nil {
		t.Fatalf("ExecutePromptWithRole: %v", err)
	}
	require.EqualValues(t, 48000, fixture.request.GetSpendLimit().GetMaxCostMicros())
	require.Equal(t, "vrooli_credits", fixture.request.GetSpendLimit().GetFundingRoute())
	require.Equal(t, fixture.request.GetRootOperationId(), fixture.request.GetSpendLimit().GetOperationId())
	require.EqualValues(t, 1, fixture.request.GetMaxProviderCalls())
	if fixture.token != "human-session-token" {
		t.Fatalf("user Authorization = %q", fixture.token)
	}
	if fixture.callerAuthorization != "Bearer signed-bas-principal" {
		t.Fatalf("caller principal = %q", fixture.callerAuthorization)
	}
}

func TestGatewayRolePromptClientReceiptPreservesGatewayAccountingAndAppliedSettings(t *testing.T) {
	credits := int64(17)
	temperature := 0.25
	fixture := &gatewayFixture{t: t, response: &inferencev1.RunResponse{
		ValueJson: `"ok"`, BillingOperationId: "lpbs-op-123", Provider: "hosted-provider", Model: "model-x", ProviderCallsMade: 1,
		Usage: &inferencev1.Usage{InputTokens: 13, OutputTokens: 5, CostMicros: 29,
			InputTokensProvenance:  inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			OutputTokensProvenance: inferencev1.UsageProvenance_USAGE_PROVENANCE_GATEWAY_ESTIMATE,
			CostProvenance:         inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED,
			CreditsCharged:         &credits, AccountingStatus: "settled"},
		Applied: &sharedv1.AppliedSettings{MaxOutputTokensEffective: 321,
			MaxOutputTokensSource: sharedv1.OutputCapSource_OUTPUT_CAP_SOURCE_ROLE_POLICY,
			TemperatureSent:       &temperature, TemperatureSupport: sharedv1.SamplingSupport_SAMPLING_SUPPORT_HONORED},
	}}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
	ctx := withConsent(monetization.WithAccessToken(context.Background(), "session-token"), "own-key")
	got, err := client.ExecutePromptWithReceipt(WithGatewayRootOperationID(ctx, "receipt-operation"), "write.default", "return string")
	require.NoError(t, err)
	require.Equal(t, "ok", got.Value)
	require.Equal(t, "receipt-operation", got.Receipt.RootOperationID)
	require.Equal(t, "lpbs-op-123", got.Receipt.BillingOperationID)
	require.Equal(t, "own-key", got.Receipt.Source)
	require.Equal(t, "hosted-provider", got.Receipt.Provider)
	require.Equal(t, "model-x", got.Receipt.Model)
	require.EqualValues(t, 1, got.Receipt.ProviderCallsMade)
	require.EqualValues(t, 13, got.Receipt.InputTokens)
	require.EqualValues(t, 5, got.Receipt.OutputTokens)
	require.EqualValues(t, 29, got.Receipt.CostMicros)
	require.Equal(t, "USAGE_PROVENANCE_PROVIDER_REPORTED", got.Receipt.InputTokensProvenance)
	require.Equal(t, "USAGE_PROVENANCE_GATEWAY_ESTIMATE", got.Receipt.OutputTokensProvenance)
	require.Equal(t, "settled", got.Receipt.AccountingStatus)
	require.NotNil(t, got.Receipt.CreditsCharged)
	require.EqualValues(t, 17, *got.Receipt.CreditsCharged)
	require.NotNil(t, got.Receipt.Applied)
	require.EqualValues(t, 321, got.Receipt.Applied.MaxOutputTokensEffective)
	require.Equal(t, "OUTPUT_CAP_SOURCE_ROLE_POLICY", got.Receipt.Applied.MaxOutputTokensSource)
	require.NotNil(t, got.Receipt.Applied.TemperatureSent)
	require.Equal(t, 0.25, *got.Receipt.Applied.TemperatureSent)
	require.Equal(t, "SAMPLING_SUPPORT_HONORED", got.Receipt.Applied.TemperatureSupport)
	encoded, err := json.Marshal(got.Receipt)
	require.NoError(t, err)
	var shape map[string]any
	require.NoError(t, json.Unmarshal(encoded, &shape))
	require.Equal(t, "receipt-operation", shape["rootOperationId"])
	require.Equal(t, "lpbs-op-123", shape["billingOperationId"])
	require.Equal(t, "own-key", shape["source"])
	require.Equal(t, "13", shape["inputTokens"], "int64 accounting values remain exact across JavaScript adapter boundaries")
	require.Equal(t, "29", shape["costMicros"])
	require.Equal(t, "17", shape["creditsCharged"])
	_, snakeCase := shape["root_operation_id"]
	require.False(t, snakeCase, "BAS adapter receipt uses the Playwright camelCase contract")
	applied, ok := shape["applied"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(321), applied["maxOutputTokensEffective"])
}

func TestGatewayPromptReceiptKeepsZeroUsageFieldsPresent(t *testing.T) {
	fixture := &gatewayFixture{t: t, response: &inferencev1.RunResponse{ValueJson: `"ok"`}}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
	result, err := client.ExecutePromptWithReceipt(context.Background(), "write.default", "return string")
	require.NoError(t, err)
	encoded, err := json.Marshal(result.Receipt)
	require.NoError(t, err)
	var shape map[string]any
	require.NoError(t, json.Unmarshal(encoded, &shape))
	require.Equal(t, "0", shape["inputTokens"])
	require.Equal(t, "0", shape["outputTokens"])
}

func TestPrivacyConsentContextMiddlewareValidatesSourcePreferenceSeparatelyFromReceipt(t *testing.T) {
	for _, tc := range []struct {
		name       string
		source     string
		wantStatus int
		wantValue  string
	}{
		{name: "own-key preference without receipt", source: "own-key", wantStatus: http.StatusNoContent, wantValue: "own-key"},
		{name: "credits preference", source: "vrooli-credits", wantStatus: http.StatusNoContent, wantValue: "vrooli-credits"},
		{name: "local preference", source: "local", wantStatus: http.StatusNoContent, wantValue: "local"},
		{name: "invalid preference fails closed", source: "provider-that-does-not-exist", wantStatus: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				called = true
				require.Equal(t, tc.wantValue, req.Context().Value(consentKey{}).(consent).source)
				if req.Header.Get("X-Vrooli-AI-Consent-Grant") == "" {
					// An absent receipt does not erase the selected source preference.
					require.NotEmpty(t, req.Context().Value(consentKey{}).(consent).source)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodPost, "/ai", nil)
			req.Header.Set("X-Vrooli-AI-Consent-Source", tc.source)
			recorder := httptest.NewRecorder()
			PrivacyConsentContextMiddleware(next).ServeHTTP(recorder, req)
			require.Equal(t, tc.wantStatus, recorder.Code)
			require.Equal(t, tc.wantValue != "", called)
		})
	}
}

func TestGatewayRolePromptClientExecutePromptUsesWorkflowRole(t *testing.T) {
	fixture := &gatewayFixture{t: t}
	path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
	got, err := client.ExecutePrompt(context.Background(), "return a workflow JSON object")
	require.NoError(t, err)
	require.NotEmpty(t, got)
	require.Equal(t, "write.default", fixture.request.GetRole())
	require.Equal(t, "return a workflow JSON object", fixture.request.GetSource())
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, fixture.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, fixture.request.GetPrivacyClass())
	require.Equal(t, browserPrivacySource, fixture.request.GetPrivacyProvenance())
}

func TestGatewayRolePromptClientMapsInBandRefusalsAndSurfacesRecoveryID(t *testing.T) {
	for _, test := range []struct {
		name      string
		code      inferencev1.InferenceErrorCode
		want      connect.Code
		uncertain bool
		noRoute   bool
	}{
		{name: "hosted refusal", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, want: connect.CodeUnavailable},
		{name: "uncertain outcome", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, want: connect.CodeUnavailable, uncertain: true},
		{name: "no eligible route", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, want: connect.CodeFailedPrecondition, noRoute: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			message := "hosted operation refused"
			if test.noRoute {
				message = "no eligible route is configured for this browser source and profile; select an available source or ask the account owner to enable or upgrade an eligible route. No model inference was dispatched and funding was not changed"
			}
			fixture := &gatewayFixture{t: t, response: &inferencev1.RunResponse{Error: &inferencev1.InferenceError{Code: test.code, Message: message}}}
			path, handler := inferenceconnect.NewInferenceServiceHandler(fixture)
			mux := http.NewServeMux()
			mux.Handle(path, handler)
			server := httptest.NewServer(mux)
			defer server.Close()
			operationID := "aabbccddeeff00112233445566778899"
			client := &gatewayRolePromptClient{resolveURL: func(context.Context) (string, error) { return server.URL, nil }, httpClient: server.Client()}
			ctx := WithGatewayRootOperationID(context.Background(), operationID)
			_, err := client.ExecutePromptWithRole(ctx, "write.default", "return JSON")
			require.Error(t, err)
			require.Equal(t, test.want, connect.CodeOf(err))
			connectErr, ok := err.(*connect.Error)
			require.True(t, ok)
			require.Equal(t, test.code.String(), connectErr.Meta().Get("X-Vrooli-AI-Gateway-Error-Code"))
			if test.noRoute {
				require.Empty(t, connectErr.Meta().Get("X-Vrooli-Root-Operation-ID"), "no provider ran, so callers must not be nudged toward a recovery/retry flow")
				require.Equal(t, "local", connectErr.Meta().Get("X-Vrooli-AI-Source"), "the existing UI needs the selected source to explain a safe next step")
				require.ErrorContains(t, err, "select an available source or ask the account owner to enable or upgrade an eligible route")
				require.ErrorContains(t, err, "funding was not changed")
			} else {
				require.Equal(t, operationID, connectErr.Meta().Get("X-Vrooli-Root-Operation-ID"))
			}
			if test.uncertain {
				require.ErrorContains(t, err, "root_operation_id="+operationID)
			}
			require.Equal(t, operationID, fixture.request.GetRootOperationId())
		})
	}
}

func withConsent(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, consentKey{}, consent{source: source, grant: "sample-grant", ceiling: 48000})
}

func TestGatewayRouteRequiresDeliberateOnlineChoice(t *testing.T) {
	signed := monetization.WithAccessToken(context.Background(), "signed")
	paid := monetization.WithSnapshot(signed, &monetization.Snapshot{ExpiresAt: time.Now().Add(time.Hour), Status: monetization.StatusActive, AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: "device-control", Status: "active", Features: []string{monetization.FeatureAI}}}})
	foreign := monetization.WithSnapshot(signed, &monetization.Snapshot{ExpiresAt: time.Now().Add(time.Hour), Status: monetization.StatusActive, Features: []string{monetization.FeatureAI}, AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: "audio-tools", Status: "active", Features: []string{monetization.FeatureAI}}}})
	missing := context.WithValue(paid, consentKey{}, consent{source: "vrooli-credits"})
	for _, tc := range []struct {
		name              string
		ctx               context.Context
		requested, source string
	}{
		{"anonymous", context.Background(), "", "local"},
		{"signed in", paid, "", "local"},
		{"local request drops account", withConsent(paid, "vrooli-credits"), "local", "local"},
		{"source conflict", withConsent(paid, "own-key"), "vrooli-credits", ""},
		{"no selection", paid, "own-key", ""},
		{"no grant", missing, "", ""},
		{"no session", withConsent(context.Background(), "own-key"), "", ""},
		{"foreign entitlement", withConsent(foreign, "vrooli-credits"), "", ""},
		{"no entitlement", withConsent(signed, "vrooli-credits"), "", ""},
		{"own key", withConsent(signed, "own-key"), "own-key", "own-key"},
		{"selected credits", withConsent(paid, "vrooli-credits"), "", "vrooli-credits"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route, err := ResolveGatewayRoute(tc.ctx, tc.requested)
			if tc.source == "" {
				require.Error(t, err)
				require.Empty(t, route)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.source, route.Source)
			if tc.source == "local" {
				require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, route.Profile)
				require.Empty(t, route.Grant)
				require.Empty(t, route.AccessToken)
			} else {
				require.Equal(t, sharedv1.Profile_PROFILE_REMOTE_ONLY, route.Profile)
				require.Equal(t, "sample-grant", route.Grant)
				require.Equal(t, "signed", route.AccessToken)
			}
		})
	}
}

func TestConsentHeaderAmbiguityRefused(t *testing.T) {
	for _, header := range []string{"X-Vrooli-AI-Consent-Grant", "X-Vrooli-AI-Consent-Source"} {
		req := httptest.NewRequest(http.MethodPost, "/ai", nil)
		req.Header.Add(header, "own-key")
		req.Header.Add(header, "vrooli-credits")
		w := httptest.NewRecorder()
		PrivacyConsentContextMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("ambiguous consent reached handler") })).ServeHTTP(w, req)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}

func TestBrowserCreditsAndLocalRunsShareDeviceControlDeclaration(t *testing.T) {
	const root = "../../../.."
	data, err := os.ReadFile(filepath.Join(root, ".vrooli", "monetization.json"))
	require.NoError(t, err)
	var declaration struct {
		AppKey              string   `json:"app_key"`
		RequiresEntitlement bool     `json:"requires_entitlement"`
		AccountSurfaces     []string `json:"account_surface_paths"`
		JourneyProbes       []string `json:"journey_probe_paths"`
		ProductShape        string   `json:"product_shape"`
		Features            []struct {
			Key             string   `json:"key"`
			EnforcementPath []string `json:"enforcement_paths"`
		} `json:"features"`
		Meters []struct {
			LimitKey        string   `json:"limit_key"`
			EnforcementPath []string `json:"enforcement_paths"`
		} `json:"meters"`
	}
	require.NoError(t, json.Unmarshal(data, &declaration))
	require.Equal(t, "feature_gated", declaration.ProductShape)

	require.Equal(t, "device-control", declaration.AppKey)
	require.True(t, declaration.RequiresEntitlement)
	checkFiles := func(paths []string) {
		t.Helper()
		require.NotEmpty(t, paths)
		for _, path := range paths {
			require.True(t, filepath.IsLocal(path), "non-local enforcement path %q", path)
			require.FileExists(t, filepath.Join(root, path))
		}
	}
	checkFiles(declaration.AccountSurfaces)
	checkFiles(declaration.JourneyProbes)
	var aiFeature, aiCreditsMeter bool
	for _, feature := range declaration.Features {
		checkFiles(feature.EnforcementPath)
		if feature.Key == "ai" {
			aiFeature = true
			require.Contains(t, feature.EnforcementPath, "api/browser/handlers/ai/route.go")
			require.Contains(t, feature.EnforcementPath, "api/browser/handlers/vision_navigation/connect_handler.go")
		}
	}
	for _, meter := range declaration.Meters {
		checkFiles(meter.EnforcementPath)
		if meter.LimitKey == "ai_credits" {
			aiCreditsMeter = true
			require.Contains(t, meter.EnforcementPath, "api/browser/handlers/ai/route.go")
			require.Contains(t, meter.EnforcementPath, "api/browser/handlers/vision_navigation/connect_handler.go")
			require.Contains(t, meter.EnforcementPath, "api/browser/handlers/ai/gateway_client.go")
		}
		require.NotEqual(t, "workflow_executions", meter.LimitKey, "ordinary workflow runs are free")
	}
	require.True(t, aiFeature, "Device Control must retain the declared AI feature")
	require.True(t, aiCreditsMeter, "Device Control must retain the shared ai_credits meter")
}
