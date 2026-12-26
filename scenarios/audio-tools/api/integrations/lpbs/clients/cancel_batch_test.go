package clients

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lpbsbatch"

	"audio-tools/internal/byok/envelope"
)

func TestHostedBatchCancellationPinsTheDeclaredFeature(t *testing.T) {
	var calls atomic.Int32
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodDelete || r.URL.Path != ttsPresetBatchPath || r.ContentLength != 0 ||
			r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Idempotency-Key") != "fixture-operation" {
			t.Error("the LPBS cancellation changed the verified request scope")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer door.Close()
	client := NewHostedBatchCancellation(door.URL, false, true)
	require.ErrorIs(t, client.CancelBatch(t.Context(), lpbsbatch.TranscriptionFeature, "fixture", "fixture-operation"), envelope.ErrHostedBatchUnavailable)
	require.ErrorIs(t, client.CancelBatch(t.Context(), lpbsbatch.PresetSynthesisFeature, "", "fixture-operation"), envelope.ErrHostedBatchUnauthenticated)
	require.Zero(t, calls.Load())
	require.NoError(t, client.CancelBatch(t.Context(), lpbsbatch.PresetSynthesisFeature, "fixture", "fixture-operation"))
	require.EqualValues(t, 1, calls.Load())
}
