package aidoor

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
)

func TestPreparedBatchRejectsIncompleteWholeResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(BatchResult{
			Format: "wav", Audio: []byte{1, 2, 3}, Voice: "fixture-voice", Provider: "fixture", Model: "fixture-model",
			ProcessedUnits: 4, CostMicros: 1, ReceiptID: "fixture-partial",
		})
	}))
	defer server.Close()
	door := &BatchDoor{
		Door: &Door{GatewayURL: server.URL},
		Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) { return "fixture-assertion", nil },
	}
	binding := batchBinding{ID: "operation", Units: 5, MaxCostMicros: 2}
	result, err := door.dispatch(t.Context(), binding, json.RawMessage(`{"text":"hello"}`), BatchFeature{FullDelivery: true})
	require.ErrorContains(t, err, "output is incomplete")
	require.Empty(t, result.Audio)
	require.Empty(t, result.ReceiptID)
}

func TestPreparedPresetRejectsAudioBeyondRawLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(BatchResult{
			Format: "wav", Audio: make([]byte, lpbsbatch.MaxPresetWAVBytes+2), Voice: "fixture-voice", Provider: "fixture", Model: "fixture-model",
			ProcessedUnits: 5, CostMicros: 1, ReceiptID: "fixture-oversize",
		})
	}))
	t.Cleanup(server.Close)
	door := &BatchDoor{
		Door: &Door{GatewayURL: server.URL},
		Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) { return "fixture-assertion", nil },
	}
	binding := batchBinding{BatchScope: BatchScope{Feature: lpbsbatch.PresetSynthesisFeature}, ID: "operation", Units: 5, MaxCostMicros: 2}
	result, err := door.dispatch(t.Context(), binding, json.RawMessage(`{"text":"hello"}`), BatchFeature{FullDelivery: true})
	require.ErrorContains(t, err, "invalid batch provider receipt")
	require.Empty(t, result.Audio)
	require.Empty(t, result.ReceiptID)
}

func TestPreparedPresetRequiresExactVoiceScalarCountAndWAV(t *testing.T) {
	raw := json.RawMessage(`{"text":"é界a","voice":"fixture-voice","format":"wav","speed":1}`)
	validWAV := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\xc0\x5d\x00\x00\x80\xbb\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
	require.True(t, lpbsbatch.ValidPresetWAV(validWAV))
	cases := []struct {
		name     string
		mutate   func(*BatchResult)
		wantErr  bool
		reserved int64
	}{
		{name: "canonical three scalar result", reserved: 3},
		{name: "wrong voice", reserved: 3, wantErr: true, mutate: func(result *BatchResult) { result.Voice = "other-voice" }},
		{name: "wrong format", reserved: 3, wantErr: true, mutate: func(result *BatchResult) { result.Format = "mp3" }},
		{name: "reported UTF-8 bytes", reserved: 6, wantErr: true, mutate: func(result *BatchResult) { result.ProcessedUnits = 6 }},
		{name: "sample count instead of scalar units", reserved: 3, wantErr: true, mutate: func(result *BatchResult) {
			result.ProcessedSamples, result.ProcessedUnits = 3, 0
		}},
		{name: "incorrect WAV data geometry", reserved: 3, wantErr: true, mutate: func(result *BatchResult) {
			binary.LittleEndian.PutUint32(result.Audio[40:44], 4)
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			provided := BatchResult{Format: lpbsbatch.PresetWAVFormat, Audio: append([]byte(nil), validWAV...), Voice: "fixture-voice",
				Provider: "fixture", Model: "fixture-model", ProcessedUnits: 3, CostMicros: 1, ReceiptID: "fixture-provider-receipt"}
			if test.mutate != nil {
				test.mutate(&provided)
			}
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(provided)
			}))
			t.Cleanup(gateway.Close)
			ownerChecks := 0
			door := &BatchDoor{Door: &Door{GatewayURL: gateway.URL},
				Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) { return "fixture-assertion", nil }}
			binding := batchBinding{BatchScope: BatchScope{Feature: lpbsbatch.PresetSynthesisFeature}, ID: "operation",
				Units: test.reserved, MaxCostMicros: 2}
			result, err := door.dispatch(t.Context(), binding, raw, BatchFeature{FullDelivery: true,
				ValidateOutput: func(json.RawMessage, BatchResult) error { ownerChecks++; return nil },
			})
			if test.wantErr {
				require.ErrorContains(t, err, "invalid batch provider receipt")
				require.Empty(t, result)
				require.Zero(t, ownerChecks)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, ownerChecks)
			require.Equal(t, validWAV, result.Audio)
			require.Equal(t, provided.ReceiptID, result.ProviderReceiptID)
			require.NotEqual(t, provided.ReceiptID, result.ReceiptID)
		})
	}
}
