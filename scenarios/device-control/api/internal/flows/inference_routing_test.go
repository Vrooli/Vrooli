package flows

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lpbsidentity"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestInferenceRoutingDefaultsToLocalAndDropsRemoteCredentials(t *testing.T) {
	ctx, err := WithInferenceRouting(context.Background(), InferenceRouting{
		Authorization: "Bearer must-not-forward", ConsentGrant: "must-not-forward",
	})
	require.NoError(t, err)
	req := connect.NewRequest(&inferencev1.RunRequest{})
	req.Header().Set("Authorization", "Bearer stale-remote-token")
	req.Header().Set("X-Vrooli-AI-Consent-Grant", "stale-remote-receipt")
	applyInferenceRouting(ctx, req)
	require.Equal(t, InferenceSourceLocal, req.Header().Get("X-Vrooli-AI-Source"))
	require.Empty(t, req.Header().Get("Authorization"))
	require.Empty(t, req.Header().Get("X-Vrooli-AI-Consent-Grant"))
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, req.Msg.GetProfile())
}

func TestInferenceRoutingRequiresCallerIdentityAndConsentForRemoteSources(t *testing.T) {
	for _, tc := range []struct {
		name    string
		routing InferenceRouting
	}{
		{name: "missing identity", routing: InferenceRouting{Source: InferenceSourceOwnKey, ConsentGrant: "receipt"}},
		{name: "missing consent", routing: InferenceRouting{Source: InferenceSourceVrooliCredit, Authorization: "Bearer user-token"}},
		{name: "unsupported source", routing: InferenceRouting{Source: "provider:model", Authorization: "Bearer user-token", ConsentGrant: "receipt"}},
		{name: "malformed consent", routing: InferenceRouting{Source: InferenceSourceOwnKey, Authorization: "Bearer user-token", ConsentGrant: "bad\nreceipt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := WithInferenceRouting(context.Background(), tc.routing)
			require.Error(t, err)
		})
	}
}

func TestInferenceRoutingSelectsRemoteSourceWithoutProviderSelection(t *testing.T) {
	for _, source := range []string{InferenceSourceOwnKey, InferenceSourceVrooliCredit} {
		routing := InferenceRouting{
			Source: source, Authorization: "Bearer user-token", ConsentGrant: "source-scoped-receipt",
		}
		if source == InferenceSourceVrooliCredit {
			routing.CreditCallerAuthorization = "device-control-test-caller"
			routing.MaxSpendMicros = 1000
			routing.MaxInferenceCalls = 8
		}
		ctx, err := WithInferenceRouting(context.Background(), routing)
		require.NoError(t, err)
		run := connect.NewRequest(&inferencev1.RunRequest{Role: AgentPlanRole})
		applyInferenceRouting(ctx, run)
		require.Equal(t, sharedv1.Profile_PROFILE_REMOTE_ONLY, run.Msg.GetProfile())
		require.Equal(t, source, run.Header().Get("X-Vrooli-AI-Source"))
		require.Equal(t, "Bearer user-token", run.Header().Get("Authorization"))
		require.Equal(t, "source-scoped-receipt", run.Header().Get("X-Vrooli-AI-Consent-Grant"))
		require.Empty(t, run.Msg.GetInstruction(), "routing must not inject provider or prompt choice")

		decision := connect.NewRequest(&inferencev1.DecideRequest{Role: SemanticOptionRole})
		applyInferenceRouting(ctx, decision)
		require.Equal(t, sharedv1.Profile_PROFILE_REMOTE_ONLY, decision.Msg.GetProfile())
		require.Equal(t, source, decision.Header().Get("X-Vrooli-AI-Source"))
		require.Equal(t, "Bearer user-token", decision.Header().Get("Authorization"))
		require.Equal(t, "source-scoped-receipt", decision.Header().Get("X-Vrooli-AI-Consent-Grant"))
		if source == InferenceSourceVrooliCredit {
			require.Equal(t, "Bearer device-control-test-caller", decision.Header().Get(lpbsidentity.CreditCallerAuthorizationHeader))
			require.Nil(t, decision.Msg.GetSpendLimit(), "Gateway does not admit Vrooli-credit Decide calls")
			require.Empty(t, decision.Msg.GetRootOperationId())
		}
	}
}
