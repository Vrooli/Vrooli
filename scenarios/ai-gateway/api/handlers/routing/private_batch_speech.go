package routing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"

	internalrouting "ai-gateway/internal/routing"
)

const privateBatchSpeechPath = "/api/v1/private/provider-routes/batch"

// This handler needs an explicitly configured route. The production routing
// module does not mount it while hosted voice authority is pending.
func privateBatchSpeechHandler(stt internalrouting.PrivateBatchSpeechRoute, tts internalrouting.PrivateBatchSynthesisRoute, assertions CreditAssertionVerifier) http.HandlerFunc {
	authority := &connectHandler{creditAssertions: assertions}
	maxBody := int64(base64.StdEncoding.EncodedLen(internalrouting.PrivateBatchSpeechMaxBytes) + (32 << 10))
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var request internalrouting.PrivateBatchSpeechRequest[json.RawMessage]
		if err := decodeBoundedPrivateJSON(w, r, &request, maxBody); err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writePrivateError(w, status, "batch_invalid_request", "invalid bounded batch speech request")
			return
		}
		if !authority.verifyCreditAssertion(w, r, request.BusinessAccountID, request.ActorID, request.AppKey, request.FeatureID, request.MaxCredits, request.OperationID) {
			return
		}
		switch request.FeatureID {
		case internalrouting.PrivateBatchSpeechFeature:
			dispatchBatchSpeech(w, r.Context(), request, stt.Dispatch)
		case internalrouting.PrivateBatchSynthesisFeature:
			dispatchBatchSpeech(w, r.Context(), request, tts.Dispatch)
		default:
			writeBatchSpeechRefusal(w)
		}
	}
}

func dispatchBatchSpeech[Input, Result any](w http.ResponseWriter, ctx context.Context, request internalrouting.PrivateBatchSpeechRequest[json.RawMessage], dispatch func(context.Context, internalrouting.PrivateBatchSpeechScope, Input) (Result, error)) {
	var input Input
	if err := decodePrivateJSONValue(bytes.NewReader(request.Payload), &input); err != nil {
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
