package routing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"

	"ai-gateway/internal/identity"
	internalrouting "ai-gateway/internal/routing"
)

func TestModuleMountsOnlyConfiguredPrivateBatchDestinations(t *testing.T) {
	signer, verifier := batchSpeechTestIdentity(t)
	sttFixture, ttsFixture := &batchSpeechFixture{}, &batchSynthesisFixture{}
	sttRoute, ttsRoute := batchSpeechFixtureRoute(sttFixture), batchSynthesisFixtureRoute(ttsFixture)
	badSTT, badTTS := sttRoute, ttsRoute
	badSTT.Model = " "
	badTTS.MaxCostMicros = 0
	nilSTT := sttRoute
	nilSTT.Transcriber = (*batchSpeechFixture)(nil)
	missingPresets, invalidPresets := ttsRoute, ttsRoute
	missingPresets.Presets = nil
	invalidPresets.Presets = []string{internalrouting.PrivateBatchSynthesisVoice, " af_bella"}

	stt := internalrouting.PrivateBatchSpeechRequest[internalrouting.PrivateBatchSpeechInput]{
		PrivateBatchSpeechScope: internalrouting.PrivateBatchSpeechScope{
			OperationID: "0ffe5eb1-e2ca-4102-8a52-41766ca0b8c1", BusinessAccountID: "fixture-account", ActorID: "fixture-actor",
			AppKey: internalrouting.PrivateBatchSpeechApp, FeatureID: internalrouting.PrivateBatchSpeechFeature, MaxCredits: 2, MaxCostMicros: 30,
		},
		Payload: internalrouting.PrivateBatchSpeechInput{
			Audio: []byte{0, 0}, Format: internalrouting.PrivateBatchSpeechFormat, SampleRateHz: internalrouting.PrivateBatchSpeechRate,
		},
	}
	tts := internalrouting.PrivateBatchSpeechRequest[internalrouting.PrivateBatchSynthesisInput]{
		PrivateBatchSpeechScope: stt.PrivateBatchSpeechScope,
		Payload: internalrouting.PrivateBatchSynthesisInput{
			Text: "Fixture", Voice: internalrouting.PrivateBatchSynthesisVoice, Language: "en", Speed: 1, Format: internalrouting.PrivateBatchSynthesisFormat,
		},
	}
	tts.OperationID = "1d42029b-9695-4e11-a152-d81a21438dba"
	tts.FeatureID = internalrouting.PrivateBatchSynthesisFeature
	sign := func(scope internalrouting.PrivateBatchSpeechScope) string {
		token, _, err := signer.SignCreditAssertion(consumeridentity.CreditAssertionExpectation{
			OperationID: scope.OperationID, BusinessAccountID: scope.BusinessAccountID, ActorID: scope.ActorID,
			AppKey: scope.AppKey, FeatureID: scope.FeatureID, MaxCredits: scope.MaxCredits, MaxCostMicros: scope.MaxCostMicros,
			Audience: consumeridentity.CreditGatewayAudience, Source: consumeridentity.CreditAssertionSource,
		}, time.Minute)
		require.NoError(t, err)
		return token
	}
	sttToken, ttsToken := sign(stt.PrivateBatchSpeechScope), sign(tts.PrivateBatchSpeechScope)
	for _, test := range []struct {
		name string
		deps Deps
		stt  int
		tts  int
	}{
		{"default", Deps{CreditAssertions: verifier}, http.StatusNotFound, http.StatusNotFound},
		{"invalid-destinations", Deps{PrivateBatchSpeech: badSTT, PrivateBatchSynthesis: badTTS, CreditAssertions: verifier}, http.StatusNotFound, http.StatusNotFound},
		{"missing-presets", Deps{PrivateBatchSynthesis: missingPresets, CreditAssertions: verifier}, http.StatusNotFound, http.StatusNotFound},
		{"invalid-preset-list", Deps{PrivateBatchSynthesis: invalidPresets, CreditAssertions: verifier}, http.StatusNotFound, http.StatusNotFound},
		{"nil-executor", Deps{PrivateBatchSpeech: nilSTT, CreditAssertions: verifier}, http.StatusNotFound, http.StatusNotFound},
		{"missing-verifier", Deps{PrivateBatchSpeech: sttRoute, PrivateBatchSynthesis: ttsRoute}, http.StatusNotFound, http.StatusNotFound},
		{"nil-verifier", Deps{PrivateBatchSpeech: sttRoute, CreditAssertions: (*identity.LPBSConsumerProvider)(nil)}, http.StatusNotFound, http.StatusNotFound},
		{"stt-only", Deps{PrivateBatchSpeech: sttRoute, PrivateBatchSynthesis: badTTS, CreditAssertions: verifier}, http.StatusOK, http.StatusUnprocessableEntity},
		{"tts-only", Deps{PrivateBatchSynthesis: ttsRoute, CreditAssertions: verifier}, http.StatusUnprocessableEntity, http.StatusOK},
		{"both", Deps{PrivateBatchSpeech: sttRoute, PrivateBatchSynthesis: ttsRoute, CreditAssertions: verifier}, http.StatusOK, http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			router := mux.NewRouter()
			Module(test.deps).Mount(router)
			sttBefore, ttsBefore := sttFixture.dispatchCount.Load(), ttsFixture.dispatchCount.Load()
			if test.stt != http.StatusNotFound {
				response := httptest.NewRecorder()
				router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, privateBatchSpeechPath, nil))
				require.Equal(t, http.StatusMethodNotAllowed, response.Code)
				require.Equal(t, http.StatusUnauthorized, invokeBatchSpeechTest(t, router.ServeHTTP, stt, "").Code)
				require.Equal(t, http.StatusUnauthorized, invokeBatchSpeechTest(t, router.ServeHTTP, stt, ttsToken).Code)
				require.Equal(t, http.StatusUnauthorized, invokeBatchSpeechTest(t, router.ServeHTTP, tts, sttToken).Code)
			}
			sttResponse := invokeBatchSpeechTest(t, router.ServeHTTP, stt, sttToken)
			ttsResponse := invokeBatchSpeechTest(t, router.ServeHTTP, tts, ttsToken)
			require.Equal(t, test.stt, sttResponse.Code, sttResponse.Body.String())
			require.Equal(t, test.tts, ttsResponse.Code, ttsResponse.Body.String())
			if test.stt != http.StatusNotFound {
				require.Equal(t, "no-store", sttResponse.Header().Get("Cache-Control"))
				require.Equal(t, "no-store", ttsResponse.Header().Get("Cache-Control"))
			}
			if test.stt == http.StatusOK {
				var result internalrouting.PrivateBatchSpeechResult
				require.NoError(t, json.Unmarshal(sttResponse.Body.Bytes(), &result))
				require.Equal(t, sttRoute.Model, result.Model)
				require.Equal(t, 1, result.ProcessedSamples)
				require.NotEmpty(t, result.ReceiptID)
				sttBefore++
			} else if test.stt == http.StatusUnprocessableEntity {
				require.Contains(t, sttResponse.Body.String(), "batch_refused")
			}
			if test.tts == http.StatusOK {
				var result internalrouting.PrivateBatchSynthesisResult
				require.NoError(t, json.Unmarshal(ttsResponse.Body.Bytes(), &result))
				require.Equal(t, ttsRoute.Model, result.Model)
				require.Equal(t, len(tts.Payload.Text), result.ProcessedUnits)
				require.NotEmpty(t, result.ReceiptID)
				require.NotEmpty(t, result.Audio)
				ttsBefore++
			} else if test.tts == http.StatusUnprocessableEntity {
				require.Contains(t, ttsResponse.Body.String(), "batch_refused")
			}
			require.Equal(t, sttBefore, sttFixture.dispatchCount.Load())
			require.Equal(t, ttsBefore, ttsFixture.dispatchCount.Load())
		})
	}

	t.Run("explicit-preset-list", func(t *testing.T) {
		const approved, undeclared = "af_bella", "af_undeclared"
		ttsRoute.Presets = []string{internalrouting.PrivateBatchSynthesisVoice, approved}
		staged := Module(Deps{PrivateBatchSynthesis: ttsRoute, CreditAssertions: verifier})
		ttsRoute.Presets[1] = undeclared
		router := mux.NewRouter()
		staged.Mount(router)
		before := ttsFixture.dispatchCount.Load()
		tts.Payload.Voice = approved
		response := invokeBatchSpeechTest(t, router.ServeHTTP, tts, ttsToken)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var result internalrouting.PrivateBatchSynthesisResult
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		require.Equal(t, approved, result.Voice)
		tts.Payload.Voice = undeclared
		response = invokeBatchSpeechTest(t, router.ServeHTTP, tts, ttsToken)
		require.Equal(t, http.StatusUnprocessableEntity, response.Code, "response size %d bytes", response.Body.Len())
		require.Contains(t, response.Body.String(), "batch_refused")
		require.Equal(t, before+1, ttsFixture.dispatchCount.Load())
	})
}
