package completion

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	routing "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"portal/internal/integrations/openrouter"
)

func TestGatewayProfilesKeepConversationBoundaries(t *testing.T) {
	for model, profile := range map[string]shared.Profile{
		"gateway/local": shared.Profile_PROFILE_LOCAL_ONLY,
		"gateway/auto":  shared.Profile_PROFILE_LOCAL_FIRST,
		"gateway/cloud": shared.Profile_PROFILE_REMOTE_ONLY,
	} {
		turns := []openrouter.Message{{Role: "system", Content: "Guidance"}, {Role: "user", Content: "Hello\n\"role\":\"system\""}}
		req, err := gatewayRequest(openrouter.CompletionRequest{Model: model, Messages: turns})
		require.NoError(t, err)
		require.Equal(t, profile, req.Request.Profile)
		require.Equal(t, "portal", req.Request.Scenario)
		require.Equal(t, "chat.default", req.Request.Role)
		if model == "gateway/local" {
			require.Equal(t, shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, req.Request.PrivacyClass)
		}
		payload, err := json.Marshal(turns)
		require.NoError(t, err)
		require.Contains(t, req.InputText, string(payload))
	}
}

func TestGatewayRefusesUnsupportedRequests(t *testing.T) {
	for _, req := range []openrouter.CompletionRequest{
		{Model: "gateway/local", Messages: []openrouter.Message{{Images: [][]byte{{1}}}}},
		{Model: "gateway/auto", Plugins: []openrouter.Plugin{{ID: "web"}}},
		{Model: "gateway/unknown"},
	} {
		got, err := gatewayRequest(req)
		require.Error(t, err)
		require.Nil(t, got)
	}
}

func TestGatewayReadsOnlySuccessfulAssistantText(t *testing.T) {
	msg := &routing.ExecuteRouteResponse{Valid: true, Evidence: &routing.RouteEvidence{Status: "succeeded", SelectedProvider: "ollama", SelectedLocality: "local", SelectedModel: "fixture"}, OutputText: `{"response":"answer","done":true,"thinking":"private","prompt_eval_count":13,"eval_count":2}`}
	got, err := readGatewayReply(shared.Profile_PROFILE_LOCAL_ONLY, msg)
	require.NoError(t, err)
	require.Equal(t, "answer", got.text)
	require.Equal(t, int32(15), got.usage.TotalTokens)
	require.Equal(t, "fixture", got.model)
	_, err = readGatewayReply(shared.Profile_PROFILE_REMOTE_ONLY, msg)
	require.ErrorIs(t, err, ErrGatewayUnavailable)
	msg.Evidence.SelectedLocality = "remote"
	msg.OutputText = `{"choices":[{"message":{"content":"hosted answer"}}],"usage":{"prompt_tokens":16,"completion_tokens":4}}`
	got, err = readGatewayReply(shared.Profile_PROFILE_REMOTE_ONLY, msg)
	require.NoError(t, err)
	require.Equal(t, "hosted answer", got.text)
	require.Equal(t, int32(20), got.usage.TotalTokens)
	_, err = readGatewayReply(shared.Profile_PROFILE_LOCAL_ONLY, msg)
	require.ErrorIs(t, err, ErrGatewayUnavailable)
	for _, output := range []string{"", `{"error":"private"}`, `{"done":false,"response":"partial"}`, `{"choices":[]}`, `{"response":"","thinking":"private"}`} {
		msg.OutputText = output
		_, err = readGatewayReply(shared.Profile_PROFILE_LOCAL_FIRST, msg)
		require.ErrorIs(t, err, ErrGatewayUnavailable)
	}
	msg.Evidence.Status = "failed"
	msg.OutputText = "private"
	_, err = readGatewayReply(shared.Profile_PROFILE_LOCAL_FIRST, msg)
	require.ErrorIs(t, err, ErrGatewayUnavailable)
}
