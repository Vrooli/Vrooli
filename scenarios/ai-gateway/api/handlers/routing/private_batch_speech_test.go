package routing

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	internalrouting "ai-gateway/internal/routing"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
)

func batchSpeechTestIdentity(t *testing.T) (*consumeridentity.Signer, CreditAssertionVerifier) {
	t.Helper()
	const issuer = "batch-stt-gateway.fixture.invalid"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signer, err := consumeridentity.NewSigner("batch-stt-fixture", key, issuer, time.Minute)
	require.NoError(t, err)
	keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &key.PublicKey}).JWKS()
	require.NoError(t, err)
	return signer, batchSpeechFixtureVerifier(issuer, keys)
}

func invokeBatchSpeechTest(t *testing.T, handler http.HandlerFunc, payload any, assertion string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, privateBatchSpeechPath, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if assertion != "" {
		request.Header.Set("Authorization", "Bearer "+assertion)
	}
	response := httptest.NewRecorder()
	handler(response, request)
	return response
}

func TestPrivateBatchSpeechRequiresScopedAssertionAndBoundedPCM(t *testing.T) {
	signer, verifier := batchSpeechTestIdentity(t)
	fixture := &batchSpeechFixture{}
	handler := privateBatchSpeechHandler(batchSpeechFixtureRoute(fixture), internalrouting.PrivateBatchSynthesisRoute{}, verifier)
	base := internalrouting.PrivateBatchSpeechRequest[internalrouting.PrivateBatchSpeechInput]{
		PrivateBatchSpeechScope: internalrouting.PrivateBatchSpeechScope{
			OperationID: "8c91694d-cd69-4233-87ba-62696d56aa8e", BusinessAccountID: "fixture-account", ActorID: "fixture-actor",
			AppKey: internalrouting.PrivateBatchSpeechApp, FeatureID: internalrouting.PrivateBatchSpeechFeature, MaxCredits: 2, MaxCostMicros: 30,
		},
		Payload: internalrouting.PrivateBatchSpeechInput{
			Audio: make([]byte, 2*internalrouting.PrivateBatchSpeechRate), Format: internalrouting.PrivateBatchSpeechFormat,
			SampleRateHz: internalrouting.PrivateBatchSpeechRate,
		},
	}
	expect := consumeridentity.CreditAssertionExpectation{
		OperationID: base.OperationID, BusinessAccountID: base.BusinessAccountID, ActorID: base.ActorID,
		AppKey: base.AppKey, FeatureID: base.FeatureID, MaxCredits: base.MaxCredits, MaxCostMicros: base.MaxCostMicros, Audience: consumeridentity.CreditGatewayAudience,
		Source: consumeridentity.CreditAssertionSource,
	}
	token, _, err := signer.SignCreditAssertion(expect, time.Minute)
	require.NoError(t, err)
	invoke := func(t *testing.T, payload any, assertion string) *httptest.ResponseRecorder {
		return invokeBatchSpeechTest(t, handler, payload, assertion)
	}

	require.Equal(t, http.StatusUnauthorized, invoke(t, base, "").Code)
	wrongScope := base
	wrongScope.BusinessAccountID = "fixture-other-account"
	require.Equal(t, http.StatusUnauthorized, invoke(t, wrongScope, token).Code)
	wrongScope = base
	wrongScope.OperationID = "wrong-operation"
	require.Equal(t, http.StatusUnauthorized, invoke(t, wrongScope, token).Code)
	wrongScope = base
	wrongScope.MaxCredits++
	require.Equal(t, http.StatusUnauthorized, invoke(t, wrongScope, token).Code)
	for _, cap := range []int64{29, 31} {
		wrongScope = base
		wrongScope.MaxCostMicros = cap
		require.Equal(t, http.StatusUnauthorized, invoke(t, wrongScope, token).Code)
	}
	body, err := json.Marshal(base)
	require.NoError(t, err)
	var missingCap map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &missingCap))
	delete(missingCap, "max_cost_micros")
	require.Equal(t, http.StatusUnprocessableEntity, invoke(t, missingCap, token).Code)
	wrongScope = base
	wrongScope.MaxCostMicros = -1
	require.Equal(t, http.StatusUnprocessableEntity, invoke(t, wrongScope, token).Code)
	missingClaim := expect
	missingClaim.MaxCostMicros = 0
	missingClaimToken, _, err := signer.SignCreditAssertion(missingClaim, time.Minute)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, invoke(t, base, missingClaimToken).Code)
	wrongScope = base
	wrongScope.FeatureID = "audio-tools.summarize"
	expect.FeatureID = wrongScope.FeatureID
	wrongFeatureToken, _, err := signer.SignCreditAssertion(expect, time.Minute)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnprocessableEntity, invoke(t, wrongScope, wrongFeatureToken).Code)
	wrongAudio := base
	wrongAudio.Payload.SampleRateHz = 8_000
	require.Equal(t, http.StatusUnprocessableEntity, invoke(t, wrongAudio, token).Code)
	wrongAudio = base
	wrongAudio.Payload.Audio = make([]byte, internalrouting.PrivateBatchSpeechMaxBytes+2)
	require.Equal(t, http.StatusUnprocessableEntity, invoke(t, wrongAudio, token).Code)
	wrongAudio.Payload.Audio = make([]byte, 2*internalrouting.PrivateBatchSpeechMaxBytes)
	require.Equal(t, http.StatusRequestEntityTooLarge, invoke(t, wrongAudio, token).Code)
	require.Zero(t, fixture.dispatchCount.Load())

	binary.LittleEndian.PutUint16(base.Payload.Audio, 1)
	response := invoke(t, base, token)
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	var result internalrouting.PrivateBatchSpeechResult
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, batchSpeechFixtureText, result.Text)
	require.Equal(t, "en", result.Language)
	require.Equal(t, batchSpeechFixtureProvider, result.Provider)
	require.Equal(t, batchSpeechFixtureModel, result.Model)
	require.NotEmpty(t, result.ReceiptID)
	require.Equal(t, internalrouting.PrivateBatchSpeechRate/2, result.ProcessedSamples)
	require.EqualValues(t, 1, result.CostMicros)

	expect.FeatureID = base.FeatureID
	for _, sample := range []uint16{2, 4} {
		failure := base
		failure.OperationID = fmt.Sprintf("8c91694d-cd69-4233-87ba-62696d56aa%02d", sample)
		expect.OperationID = failure.OperationID
		assertion, _, err := signer.SignCreditAssertion(expect, time.Minute)
		require.NoError(t, err)
		binary.LittleEndian.PutUint16(failure.Payload.Audio, sample)
		response := invoke(t, failure, assertion)
		require.Equal(t, http.StatusBadGateway, response.Code)
		require.JSONEq(t, `{"error":"batch_pending","message":"provider outcome requires reconciliation"}`, response.Body.String())
	}
	require.EqualValues(t, 3, fixture.dispatchCount.Load())
}
