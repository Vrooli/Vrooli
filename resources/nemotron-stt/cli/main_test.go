package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckReadyRequiresWarmedStreamingModelOnReportedDevice(t *testing.T) {
	const savedModel = "nemotron-3.5-asr-streaming-0.6b"
	for _, tc := range []struct {
		name, model, device           string
		ready, streaming, diarization bool
		wantReady                     bool
	}{
		{name: "Vulkan", model: savedModel, device: "vulkan:0", ready: true, streaming: true, diarization: true, wantReady: true},
		{name: "cold engine", model: savedModel, device: "vulkan:0", streaming: true},
		{name: "wrong model", model: "other", device: "vulkan:0", ready: true, streaming: true, diarization: true},
		{name: "batch only", model: savedModel, device: "vulkan:0", ready: true, diarization: true},
		{name: "wrong device", model: savedModel, device: "cpu", ready: true, streaming: true, diarization: true},
		{name: "diarization unavailable", model: savedModel, device: "vulkan:0", ready: true, streaming: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
				capabilities := `"asr"`
				if tc.diarization {
					capabilities += `,"diarization"`
				}
				fmt.Fprintf(w, `{"ready":%t,"capabilities":[%s],"device":"vulkan:0"}`, tc.ready, capabilities)
			})
			mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, `{"data":[{"id":%q,"capability":"transcription","streaming":%t,"device":%q,"speaker_diarization":%t}]}`, tc.model, tc.streaming, tc.device, tc.diarization)
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			if err := checkReady(server.Client(), server.URL, savedModel); (err == nil) != tc.wantReady {
				t.Fatalf("checkReady returned %v, want readiness %t", err, tc.wantReady)
			}
		})
	}
}
