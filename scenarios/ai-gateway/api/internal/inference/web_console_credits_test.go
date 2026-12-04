package inference

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	gatewayidentity "ai-gateway/internal/identity"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestWebConsoleAccountCreditsCommand(t *testing.T) {
	const (
		consumer = "Bearer fixture-consumer"
		scenario = "Bearer fixture-app"
		role     = providers.WebConsoleCreditRole
	)
	root := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		content  string
		code     inferencev1.InferenceErrorCode
		detail   string
		requests int32
		noWallet bool
		mutate   func(context.Context, *ProviderRequest) context.Context
	}{
		{name: "one authorized command", content: `"printf hello"`, requests: 1},
		{name: "invalid model result uses only one call", content: `{"command":"printf hello"}`, requests: 1,
			code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, detail: "root_operation_id"},
		{name: "replay remains bound to original root", status: 409, body: `{"error_type":"operation_replayed"}`, requests: 1,
			code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, detail: "root_operation_id"},
		{name: "low balance is actionable", status: 402, body: `{"error_type":"insufficient_credits"}`, requests: 1,
			code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, detail: "account_credits"},
		{name: "ambiguous provider response is terminal", status: 502, body: `{"error_type":"upstream_failed"}`, requests: 1,
			code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, detail: "root_operation_id"},
		{name: "no scenario bearer", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE,
			detail: "source_or_route_eligibility", mutate: func(ctx context.Context, _ *ProviderRequest) context.Context {
				return providers.WithCreditCallerAuthorization(ctx, "")
			}},
		{name: "no wallet endpoint does not use the coding door", noWallet: true,
			code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, detail: "source_or_route_eligibility"},
		{name: "no operation root", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST,
			detail: "root_operation_id", mutate: func(ctx context.Context, req *ProviderRequest) context.Context {
				req.RootOperationID = ""
				return ctx
			}},
		{name: "no confidential consent", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE,
			detail: "source_or_route_eligibility",
			mutate: func(ctx context.Context, req *ProviderRequest) context.Context {
				req.PrivacyClass = sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL
				return ctx
			}},
		{name: "no explicit wallet selection", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE,
			mutate: func(ctx context.Context, _ *ProviderRequest) context.Context {
				return providers.WithSource(ctx, "own-key")
			}},
		{name: "verified managed caller stays on hosted coding rail", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE,
			mutate: func(ctx context.Context, _ *ProviderRequest) context.Context {
				return gatewayidentity.WithRunCaller(ctx, gatewayidentity.RunCaller{})
			}},
		{name: "unbounded command length refused", code: inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST,
			detail: "max_output_tokens", mutate: func(ctx context.Context, req *ProviderRequest) context.Context {
				req.MaxOutputTokens = webConsoleCommandOutputCap + 1
				return ctx
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			wallet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requests.Add(1)
				assert.Equal(t, "/api/v1/ai/inference", req.URL.Path)
				assert.Equal(t, consumer, req.Header.Get("Authorization"))
				assert.Equal(t, scenario, req.Header.Get(providers.CreditCallerAuthorizationHeader))
				var actual providers.MeteredRequest
				assert.NoError(t, json.NewDecoder(req.Body).Decode(&actual))
				assert.Equal(t, role, actual.Role)
				assert.Equal(t, root, actual.Metadata["gateway_root_operation_id"])
				assert.EqualValues(t, webConsoleCommandOutputCap, actual.MaxTokens)
				assert.Nil(t, actual.BrowserSession)
				if tc.status != 0 {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
					return
				}
				_ = json.NewEncoder(w).Encode(providers.MeteredResponse{
					ID: "test-provider-result", RootOperationID: root, Content: tc.content, CreditsCharged: 5,
				})
			}))
			defer wallet.Close()
			var doorCalls atomic.Int32
			coding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				doorCalls.Add(1)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer coding.Close()
			catalog := singleRoleCatalog(role, rolecatalog.InferenceRole{
				Candidates: []rolecatalog.Candidate{{Provider: providers.ProviderMetered, ResourceRole: "code.default", Reason: "credits"}},
			})
			repository, err := NewResourceRepository(catalog, []providers.Adapter{{
				Provider: providers.ProviderMetered, Locality: "remote", Door: &providers.HostedDoorClient{BaseURL: coding.URL},
			}})
			require.NoError(t, err)
			if !tc.noWallet {
				repository.SetWebConsoleCreditsClient(providers.NewMeteredClient(providers.MeteredClientOptions{BaseURL: wallet.URL}))
			}
			ctx := providers.WithSource(providers.WithCreditCallerAuthorization(providers.WithAccessToken(context.Background(), consumer), scenario), "vrooli-credits")
			req := ProviderRequest{
				Role: role, Source: "show a greeting", SchemaJSON: `{"type":"string"}`, RootOperationID: root,
				Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
				PrivacyProvenance: "tests.explicit_public_fixture", MaxProviderCalls: MaxProviderCalls,
			}
			if tc.mutate != nil {
				ctx = tc.mutate(ctx, &req)
			}
			result := NewService(repository).Run(ctx, req)
			require.Equal(t, tc.requests, requests.Load())
			require.EqualValues(t, tc.requests, result.GetProviderCallsMade())
			require.Zero(t, doorCalls.Load(), "standard command must bypass the coding door")
			if tc.code == 0 {
				require.Nil(t, result.Error)
				require.True(t, result.Validated)
				require.Equal(t, tc.content, result.ValueJson)
				require.EqualValues(t, 5, result.GetUsage().GetCreditsCharged())
			} else {
				require.Equal(t, tc.code, result.GetError().GetCode(), result)
				require.Equal(t, tc.detail, result.GetError().GetConstruct())
				require.Empty(t, result.GetValueJson())
			}
		})
	}
}
