package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/vrooli/api-core/lpbsbatch"
)

const joinedHostedQuoteRefusalOperation = "00000000-0000-4000-8000-000000047507"

func startJoinedHostedReceiptService(t *testing.T, sttMayComplete, ttsMayComplete <-chan struct{}) string {
	t.Helper()
	var speech, synthesis, canceled, quoteRefusals atomic.Int64
	mux := http.NewServeMux()
	read := func(w http.ResponseWriter, r *http.Request, token string, expectedCap int64) ([]byte, string, int64, bool) {
		id := r.Header.Get("Idempotency-Key")
		if r.Header.Get("Authorization") != "Bearer "+token || id == "" || r.Header.Get("Cookie") != "" {
			t.Error("receipt service received incorrect credentials or operation scope")
			w.WriteHeader(http.StatusUnauthorized)
			return nil, "", 0, false
		}
		maxCost, err := strconv.ParseInt(r.Header.Get(lpbsbatch.ReceiptMaxCostHeader), 10, 64)
		if err != nil || maxCost != expectedCap {
			t.Error("receipt service lost the admission ceiling")
			w.WriteHeader(http.StatusBadRequest)
			return nil, "", 0, false
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, lpbsbatch.MaxLPBSRequestBytes))
		if err != nil {
			t.Errorf("invalid receipt service body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return nil, "", 0, false
		}
		return raw, id, maxCost, true
	}
	mux.HandleFunc("POST /v1/hosted-speech/transcribe", func(w http.ResponseWriter, r *http.Request) {
		raw, id, _, ok := read(w, r, "fixture-stt-receipt-token", 30)
		if !ok {
			return
		}
		input, err := lpbsbatch.DecodeTranscriptionInput(raw)
		if err != nil {
			t.Errorf("invalid supplier transcription input: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		samples, err := input.Units()
		if err != nil || samples != lpbsbatch.TranscriptionRate ||
			(id != "00000000-0000-4000-8000-000000047501" && id != "00000000-0000-4000-8000-000000047505") {
			t.Error("unexpected supplier transcription dispatch")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		speech.Add(1)
		if binary.LittleEndian.Uint16(input.Audio[:2]) == 3 {
			<-r.Context().Done()
			canceled.Add(1)
			return
		}
		select {
		case <-sttMayComplete:
		case <-r.Context().Done():
			return
		}
		digest := sha256.Sum256([]byte(id))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "Deterministic hosted transcription.", "language": "en", "provider": "fixture-stt",
			"model": "fixture-batch-stt-v1", "receipt_id": fmt.Sprintf("fixture-stt-%x", digest[:16]),
			"processed_samples": samples, "cost_micros": 1,
		})
	})
	mux.HandleFunc("POST /v1/hosted-speech/synthesize", func(w http.ResponseWriter, r *http.Request) {
		raw, id, maxCost, ok := read(w, r, "fixture-tts-receipt-token", 50)
		if !ok {
			return
		}
		input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
		if err != nil {
			t.Errorf("invalid supplier synthesis input: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		units, err := input.Units()
		if id == joinedHostedQuoteRefusalOperation && err == nil && units == 7 && input.Voice == "af_heart" {
			const quotedCostMicros = 51
			if quotedCostMicros > maxCost {
				quoteRefusals.Add(1)
				w.WriteHeader(http.StatusPaymentRequired)
				return
			}
		}
		if err != nil || units != 9 || input.Voice != "af_heart" || id != "00000000-0000-4000-8000-000000047502" {
			t.Error("unexpected supplier synthesis dispatch")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		synthesis.Add(1)
		select {
		case <-ttsMayComplete:
		case <-r.Context().Done():
			return
		}
		digest := sha256.Sum256([]byte(id))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"audio": joinedHostedReceiptWAV(input.Text, units, input.Speed), "format": input.Format,
			"voice": input.Voice, "language": "en", "provider": "fixture-tts",
			"model": "fixture-preset-tts-v1", "receipt_id": fmt.Sprintf("fixture-tts-%x", digest[:16]),
			"processed_units": units, "cost_micros": 1,
		})
	})
	mux.HandleFunc("GET /__journey/dispatch-count", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]int64{
			"dispatch_count": speech.Load(), "synthesis_dispatch_count": synthesis.Load(),
			"speech_context_cancellations": canceled.Load(), "speech_terminal_waits": 0, "speech_terminal_responses": 0,
			"spend_limit_refusals": quoteRefusals.Load(),
		})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

func joinedHostedReceiptWAV(text string, units int, speed float64) []byte {
	const rate = lpbsbatch.PresetWAVRate
	samples := 1920 + int(float64(units*24)/speed)
	audio := make([]byte, 44+samples*2)
	order := binary.LittleEndian
	copy(audio, "RIFF")
	order.PutUint32(audio[4:8], uint32(len(audio)-8))
	copy(audio[8:], "WAVEfmt ")
	order.PutUint32(audio[16:20], 16)
	order.PutUint16(audio[20:22], 1)
	order.PutUint16(audio[22:24], 1)
	order.PutUint32(audio[24:28], rate)
	order.PutUint32(audio[28:32], rate*2)
	order.PutUint16(audio[32:34], 2)
	order.PutUint16(audio[34:36], 16)
	copy(audio[36:], "data")
	order.PutUint32(audio[40:44], uint32(samples*2))
	seed := sha256.Sum256([]byte(text))
	period := 64 + int(seed[0])%32
	for i := range samples {
		order.PutUint16(audio[44+i*2:], uint16((i%period-period/2)*64))
	}
	return audio
}
