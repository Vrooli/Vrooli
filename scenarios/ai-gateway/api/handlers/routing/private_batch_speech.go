package routing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	internalrouting "ai-gateway/internal/routing"
	"github.com/vrooli/api-core/lpbsbatch"
)

const privateBatchSpeechPath = internalrouting.PrivateBatchSpeechPath

// The routing module mounts this handler only for configured batch destinations
// with a credit assertion verifier.
func privateBatchSpeechHandler(stt internalrouting.PrivateBatchSpeechRoute, tts internalrouting.PrivateBatchSynthesisRoute, assertions CreditAssertionVerifier) http.HandlerFunc {
	authority := &connectHandler{creditAssertions: assertions}
	tts.Presets = slices.Clone(tts.Presets)
	sttConfigured, ttsConfigured := stt.Configured(), tts.Configured()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var request internalrouting.PrivateBatchSpeechRequest[json.RawMessage]
		if err := decodeBoundedPrivateJSON(w, r, &request, lpbsbatch.MaxGatewayRequestBytes); err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writePrivateError(w, status, "batch_invalid_request", "invalid bounded batch speech request")
			return
		}
		if request.MaxCostMicros <= 0 {
			writeBatchSpeechRefusal(w)
			return
		}
		if !authority.verifyCreditAssertion(w, r, request.BusinessAccountID, request.ActorID, request.AppKey, request.FeatureID, request.MaxCredits, request.MaxCostMicros, request.OperationID) {
			return
		}
		switch request.FeatureID {
		case internalrouting.PrivateBatchSpeechFeature:
			if sttConfigured {
				dispatchBatchSpeech(w, r.Context(), request, lpbsbatch.DecodeTranscriptionInput, stt.Dispatch)
				return
			}
		case internalrouting.PrivateBatchSynthesisFeature:
			if ttsConfigured {
				dispatchBatchSpeech(w, r.Context(), request, lpbsbatch.DecodePresetSynthesisInput, tts.Dispatch)
				return
			}
		}
		writeBatchSpeechRefusal(w)
	}
}

func dispatchBatchSpeech[Input, Result any](
	w http.ResponseWriter,
	ctx context.Context,
	request internalrouting.PrivateBatchSpeechRequest[json.RawMessage],
	decode func([]byte) (Input, error),
	dispatch func(context.Context, internalrouting.PrivateBatchSpeechScope, Input) (Result, error),
) {
	input, err := decode(request.Payload)
	if err != nil {
		writePrivateError(w, http.StatusBadRequest, "batch_invalid_request", "invalid bounded batch speech payload")
		return
	}
	result, err := dispatch(ctx, request.PrivateBatchSpeechScope, input)
	switch {
	case errors.Is(err, internalrouting.ErrPrivateBatchSpeechRefused):
		writeBatchSpeechRefusal(w)
	case err != nil:
		writePrivateError(w, http.StatusBadGateway, "batch_pending", "provider outcome requires reconciliation")
	default:
		writePrivateJSON(w, http.StatusOK, result)
	}
}

func writeBatchSpeechRefusal(w http.ResponseWriter) {
	writePrivateError(w, http.StatusUnprocessableEntity, "batch_refused", "batch speech was refused before dispatch")
}
