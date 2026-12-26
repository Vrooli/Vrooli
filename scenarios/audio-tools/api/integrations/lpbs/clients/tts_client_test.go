package clients

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/tts"
)

func TestTTSClient_StubContract(t *testing.T) {
	c := NewTTSClient("http://lpbs.test")
	if c.BaseURL != "http://lpbs.test" {
		t.Fatalf("BaseURL not stored")
	}
	if c.IsAvailable(context.Background()) {
		t.Fatalf("expected IsAvailable=false until gateway lands")
	}
	if c.Model() == "" {
		t.Fatalf("Model() must not be empty")
	}
	_, err := c.Synthesize(context.Background(), "tok", "user", ttschain.Request{})
	if err == nil || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("expected not-implemented error, got %v", err)
	}
}

func TestTTSPresetRejectsWrongWAVGeometryBeforeAcknowledgement(t *testing.T) {
	// A valid-length RIFF that the previous consumer acknowledged despite the
	// wrong sample rate.
	wav := []byte("RIFF\x26\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02\x00\x10\x00data\x02\x00\x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(wav[24:28], 16_000)
	binary.LittleEndian.PutUint32(wav[28:32], 32_000)
	var acknowledgements atomic.Int32
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ttsPresetBatchPath+"/ack" {
			acknowledgements.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"audio": wav, "format": "wav", "voice": "owner-preset", "model": "fixture",
			"provider": "fixture", "receipt_id": "prepared", "processed_units": 1,
		})
	}))
	defer door.Close()
	client := NewTTSPresetBatchClient(door.URL, tts.AdapterVoiceMap{"voice.neutral.default": "owner-preset"})
	out, err := client.Synthesize(t.Context(), "fixture", "actor", ttschain.Request{
		HostedBatch: true, OperationID: "fixture", Text: "é", Voice: "voice.neutral.default", ResponseFormat: "wav",
	})
	if err == nil || out != nil || acknowledgements.Load() != 0 {
		t.Fatalf("bad geometry returned a result=%t, error=%v, acknowledgements=%d", out != nil, err, acknowledgements.Load())
	}
}
