package routing

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	internalrouting "ai-gateway/internal/routing"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
)

func TestPrivateBatchSynthesisRequiresPresetAndWholeScalarCount(t *testing.T) {
	signer, verifier := batchSpeechTestIdentity(t)
	speech, synthesis := &batchSpeechFixture{}, &batchSynthesisFixture{}
	handler := privateBatchSpeechHandler(batchSpeechFixtureRoute(speech), batchSynthesisFixtureRoute(synthesis), verifier)
	base := internalrouting.PrivateBatchSpeechRequest[internalrouting.PrivateBatchSynthesisInput]{
		PrivateBatchSpeechScope: internalrouting.PrivateBatchSpeechScope{
			OperationID: "2ca715bc-23e2-4ada-ae6c-e5d83b153e12", BusinessAccountID: "fixture-account", ActorID: "fixture-actor",
			AppKey: internalrouting.PrivateBatchSpeechApp, FeatureID: internalrouting.PrivateBatchSynthesisFeature, MaxCredits: 2, MaxCostMicros: 30,
		},
		Payload: internalrouting.PrivateBatchSynthesisInput{Text: "Café e\u0301 🎧", Voice: "af_heart", Language: "en", Speed: 1, Format: "wav"},
	}
	sign := func(scope internalrouting.PrivateBatchSpeechScope) string {
		t.Helper()
		token, _, err := signer.SignCreditAssertion(consumeridentity.CreditAssertionExpectation{
			OperationID: scope.OperationID, BusinessAccountID: scope.BusinessAccountID, ActorID: scope.ActorID,
			AppKey: scope.AppKey, FeatureID: scope.FeatureID, MaxCredits: scope.MaxCredits, MaxCostMicros: scope.MaxCostMicros, Audience: consumeridentity.CreditGatewayAudience,
			Source: consumeridentity.CreditAssertionSource,
		}, time.Minute)
		require.NoError(t, err)
		return token
	}
	token := sign(base.PrivateBatchSpeechScope)
	wrongScope := base.PrivateBatchSpeechScope
	wrongScope.FeatureID = internalrouting.PrivateBatchSpeechFeature
	require.Equal(t, http.StatusUnauthorized, invokeBatchSpeechTest(t, handler, base, sign(wrongScope)).Code)
	unknownPayload := internalrouting.PrivateBatchSpeechRequest[map[string]any]{
		PrivateBatchSpeechScope: base.PrivateBatchSpeechScope,
		Payload:                 map[string]any{"text": "hi", "voice": "af_heart", "format": "wav", "speed": 1, "provider": "caller-supplied"},
	}
	require.Equal(t, http.StatusBadRequest, invokeBatchSpeechTest(t, handler, unknownPayload, token).Code)
	badPayloads := []internalrouting.PrivateBatchSynthesisInput{
		{Text: "hi", Voice: "af_bella", Format: "wav", Speed: 1},
		{Text: "hi", Voice: "af_heart", Format: "mp3", Speed: 1},
		{Text: "hi", Voice: "af_heart", Format: "wav", Speed: 0.49},
		{Text: " \t", Voice: "af_heart", Format: "wav", Speed: 1},
		{Text: strings.Repeat("é", internalrouting.PrivateBatchSynthesisMaxUnits+1), Voice: "af_heart", Format: "wav", Speed: 1},
	}
	for _, payload := range badPayloads {
		input := base
		input.Payload = payload
		require.Equal(t, http.StatusUnprocessableEntity, invokeBatchSpeechTest(t, handler, input, token).Code)
	}
	require.Zero(t, speech.dispatchCount.Load())
	require.Zero(t, synthesis.dispatchCount.Load())

	response := invokeBatchSpeechTest(t, handler, base, token)
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	var result internalrouting.PrivateBatchSynthesisResult
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, 9, result.ProcessedUnits)
	require.EqualValues(t, 1, result.CostMicros)
	require.Equal(t, batchSynthesisFixtureProvider, result.Provider)
	require.Equal(t, batchSynthesisFixtureModel, result.Model)
	require.NotEmpty(t, result.ReceiptID)
	require.Equal(t, "wav", result.Format)
	require.Equal(t, "af_heart", result.Voice)
	require.Equal(t, "en", result.Language)
	require.Greater(t, len(result.Audio), 44)
	require.Equal(t, "RIFF", string(result.Audio[:4]))
	require.EqualValues(t, 24000, binary.LittleEndian.Uint32(result.Audio[24:28]))
	require.EqualValues(t, len(result.Audio)-44, binary.LittleEndian.Uint32(result.Audio[40:44]))

	for index, text := range []string{"partial audio", "failed provider", "bad wav response"} {
		input := base
		input.OperationID = fmt.Sprintf("2ca715bc-23e2-4ada-ae6c-e5d83b153e%02d", index)
		input.Payload.Text = text
		response := invokeBatchSpeechTest(t, handler, input, sign(input.PrivateBatchSpeechScope))
		require.Equal(t, http.StatusBadGateway, response.Code)
		require.JSONEq(t, `{"error":"batch_pending","message":"provider outcome requires reconciliation"}`, response.Body.String())
	}
	require.Zero(t, speech.dispatchCount.Load())
	require.EqualValues(t, 4, synthesis.dispatchCount.Load())
}
