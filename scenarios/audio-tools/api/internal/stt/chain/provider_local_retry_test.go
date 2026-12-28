package sttchain_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/pipeline"

	"github.com/stretchr/testify/require"
)

func TestWhisperRollingContextRecovery(t *testing.T) {
	loop := strings.TrimSpace(strings.Repeat("Big up. ", 30))
	repeated := "Change purple to orange. Change purple to orange."
	for _, tc := range []struct {
		name, first, second, want string
		calls                     int
	}{
		{"empty", "", "Recovered", "Recovered", 2},
		{"loop", loop, "Recovered", "Recovered", 2},
		{"confirmed repetition", loop, loop, loop, 2},
		{"ordinary repetition", repeated, "wrong", repeated, 1},
		{"empty retry", loop, "", loop, 2},
		{"suppressed retry", loop, "Thanks for watching.", loop, 2},
		{"single token loop retry", loop, strings.TrimSpace(strings.Repeat("4s, ", 73)), loop, 2},
		{"single token original", strings.Repeat("No ", 39) + "No", "wrong", strings.Repeat("No ", 39) + "No", 1},
		{"transport error", loop, "error", loop, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prompts := make(chan string, 3)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				prompt := r.URL.Query().Get("initial_prompt")
				select {
				case prompts <- prompt:
				default:
					t.Error("unbounded retry")
				}
				text := tc.first
				if prompt == "Vrooli" {
					text = tc.second
				}
				if text == "error" {
					http.Error(w, "unavailable", 503)
					return
				}
				json.NewEncoder(w).Encode(map[string]string{"text": text})
			}))
			defer srv.Close()
			p := sttchain.NewLocalProvider(pipeline.NewWhisperTranscriber(nil, srv.URL+"/asr?output=json", srv.Client(), nil))
			base := "Vrooli"
			req := sttchain.Request{Audio: make([]byte, 32000), Format: "pcm_s16le", Language: "en", InitialPrompt: "Vrooli previous", PromptWithoutHistory: &base}
			req.Audio[0] = 1
			got, err := p.Transcribe(t.Context(), req)
			require.NoError(t, err)
			require.Equal(t, tc.want, strings.TrimSpace(got.Text))
			require.Len(t, prompts, tc.calls)
			require.Equal(t, req.InitialPrompt, <-prompts)
			if tc.calls == 2 {
				require.Equal(t, base, <-prompts)
			}
		})
	}
}
