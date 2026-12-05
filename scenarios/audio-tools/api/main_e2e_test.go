//go:build e2e

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/lpbsbatch"
	hostedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/hosted/hosted_v1connect"
)

// Verify this API entry point serves its own healthy response and terminates.
// boottest owns process setup, isolated storage, deadlines, and diagnostics.
func TestE2E_BinaryBootsAndServesHealth(t *testing.T) {
	boottest.Run(t, boottest.Config{
		Service: "audio-tools-api",
		Env:     audioToolsBootFixtureEnv(t, ""),
	})
}

func TestE2E_BinaryBootsWithHostedSpeechPolicyAndKeepsOptionsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosted-speech.json")
	const policy = `{"version":1,"transcription":{"provider":"fixture","model":"stt-v1",
		"receipt_origin":"http://127.0.0.1:1","meter_version":"fixture-v1","units_per_credit":16000,
		"max_cost_micros":10,"work_timeout_seconds":10,"delivery_window_seconds":60}}`
	if err := os.WriteFile(path, []byte(policy), 0o600); err != nil {
		t.Fatal(err)
	}
	boottest.Run(t, boottest.Config{
		Service: "audio-tools-api",
		Env:     audioToolsBootFixtureEnv(t, path),
		AfterHealthy: func(ctx context.Context, origin string) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost,
				origin+hostedconnect.HostedSpeechServiceGetOptionsProcedure, strings.NewReader("{}"))
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized {
				return fmt.Errorf("anonymous GetOptions status = %d, want 401", response.StatusCode)
			}
			return nil
		},
	})
}

func audioToolsBootFixtureEnv(t *testing.T, hostedPolicyPath string) []string {
	t.Helper()
	probes := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("binary boot attempted a provider request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/", "/ready", "/healthz", "/healthz/stt", "/api/tags", "/v1/audio/voices":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(probes.Close)
	return []string{
		"VROOLI_SCENARIO=audio-tools",
		"VROOLI_HOME=" + t.TempDir(),
		lpbsbatch.HostedSpeechPolicyPathEnv + "=" + hostedPolicyPath,
		"AUDIO_LPBS_BASE_URL=http://127.0.0.1:1",
		"AUDIO_AI_ENABLE_VROOLI=true",
		"AUDIO_AI_ENABLE_BYOK=false",
		"AUDIO_AI_ENABLE_LOCAL=false",
		"AUDIO_TTS_BACKEND=kokoro",
		"AUDIO_KOKORO_URL=" + probes.URL,
		"AUDIO_KALE_URL=" + probes.URL,
		"AUDIO_KYUTAI_URL=" + probes.URL,
		"AUDIO_SHERPA_URL=" + probes.URL,
		"AUDIO_WHISPER_URL=" + probes.URL,
		"AUDIO_OLLAMA_URL=" + probes.URL,
	}
}
