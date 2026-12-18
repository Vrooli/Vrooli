package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
)

func TestRuntimeHostedSpeechPolicyMountsOnlyConfiguredFeatures(t *testing.T) {
	var full map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(joinedHostedFixturePolicy), &full))
	for _, tc := range []struct {
		name, feature string
		stt, tts      int
	}{
		{"default", "", 404, 404},
		{"transcription", "transcription", 401, 404},
		{"preset", "preset_synthesis", 404, 401},
		{"both", "both", 401, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var path string
			if tc.feature != "" {
				policy := full
				if tc.feature != "both" {
					policy = map[string]json.RawMessage{"version": full["version"], tc.feature: full[tc.feature]}
				}
				raw, err := json.Marshal(policy)
				require.NoError(t, err)
				path = filepath.Join(t.TempDir(), "speech-policy.json")
				require.NoError(t, os.WriteFile(path, raw, 0o600))
			}
			dependencies, err := loadHostedSpeechRuntimeDependencies(path)
			require.NoError(t, err)
			features, err := dependencies.validate()
			require.NoError(t, err)
			server := &Server{router: mux.NewRouter(), hostedSpeechBatches: features}
			registerHostedSpeechBatchRoutes(server, nil)

			for _, feature := range []struct {
				path string
				want int
			}{{hostedSTTBatchPath, tc.stt}, {hostedPresetBatchPath, tc.tts}} {
				for _, endpoint := range []struct{ method, path string }{
					{http.MethodPost, feature.path}, {http.MethodDelete, feature.path}, {http.MethodPost, feature.path + "/ack"},
				} {
					request := httptest.NewRequest(endpoint.method, endpoint.path, nil)
					response := httptest.NewRecorder()
					server.Router().ServeHTTP(hostedSpeechDeadlineRecorder{response}, request)
					require.Equal(t, feature.want, response.Code, "%s %s", endpoint.method, endpoint.path)
					if feature.want == http.StatusUnauthorized {
						routed := httptest.NewRecorder()
						server.Router().ServeHTTP(hostedSpeechDeadlineRecorder{routed}, request.WithContext(database.WithTestMode(request.Context())))
						require.Equal(t, http.StatusServiceUnavailable, routed.Code)
						require.Equal(t, "no-store", routed.Header().Get("Cache-Control"))
					}
				}
			}
		})
	}
}

func TestRuntimeHostedSpeechPolicyFailsBeforeDatabaseInitialization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speech-policy.json")
	t.Setenv(lpbsbatch.HostedSpeechPolicyPathEnv, path)
	server, err := newServerFromRuntimePolicy()
	require.Nil(t, server)
	require.ErrorContains(t, err, "inspect hosted speech policy")

	require.NoError(t, os.WriteFile(path, []byte(`{"version":2}`), 0o600))
	server, err = newServerFromRuntimePolicy()
	require.Nil(t, server)
	require.ErrorContains(t, err, "requires version 1")
}

func TestRuntimeHostedSpeechPolicyMetersAndPinsReceipts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speech-policy.json")
	require.NoError(t, os.WriteFile(path, []byte(joinedHostedFixturePolicy), 0o600))
	dependencies, err := loadHostedSpeechRuntimeDependencies(path)
	require.NoError(t, err)
	features, err := dependencies.validate()
	require.NoError(t, err)
	require.Len(t, features, 2)
	stt, tts := features[0], features[1]
	require.Equal(t, 10*time.Second, stt.WorkTimeout)
	require.Equal(t, time.Minute, stt.DeliveryWindow)
	require.EqualValues(t, 8000, stt.Feature.UnitsPerCredit)
	require.EqualValues(t, 30, stt.Feature.MaxCostMicros)
	require.False(t, stt.Feature.FullDelivery)
	units, err := stt.Feature.InputUnits(json.RawMessage(`{"audio":"AAAAAA==","sample_rate_hz":16000,"format":"pcm_s16le"}`))
	require.NoError(t, err)
	require.EqualValues(t, 2, units)
	quiet := aidoor.BatchResult{Provider: "fixture-stt", Model: "fixture-batch-stt-v1", ReceiptID: "stt-receipt", ProcessedSamples: 1}
	require.NoError(t, stt.Feature.ValidateOutput(nil, quiet))
	wrongShape := quiet
	wrongShape.Audio = []byte{1}
	require.Error(t, stt.Feature.ValidateOutput(nil, wrongShape))
	wrongShape = quiet
	wrongShape.Text = strings.Repeat("a", (32<<10)+1)
	require.Error(t, stt.Feature.ValidateOutput(nil, wrongShape))
	wrongShape = quiet
	wrongShape.Model = "another-model"
	require.Error(t, stt.Feature.ValidateOutput(nil, wrongShape))

	require.True(t, tts.Feature.FullDelivery)
	require.Equal(t, "joined-scalar-v1", tts.Feature.MeterVersion)
	require.EqualValues(t, 5, tts.Feature.UnitsPerCredit)
	require.EqualValues(t, 50, tts.Feature.MaxCostMicros)
	preset := json.RawMessage(`{"text":"é界a","voice":"af_heart","language":"en","format":"wav","speed":1}`)
	units, err = tts.Feature.InputUnits(preset)
	require.NoError(t, err)
	require.EqualValues(t, 3, units)
	for _, unapproved := range []string{"af_other", "voice.neutral.default"} {
		raw := json.RawMessage(strings.Replace(string(preset), "af_heart", unapproved, 1))
		_, err = tts.Feature.InputUnits(raw)
		require.ErrorContains(t, err, "not a qualified provider preset")
	}
	speech := aidoor.BatchResult{Provider: "fixture-tts", Model: "fixture-preset-tts-v1", ReceiptID: "tts-receipt", Language: "en"}
	require.NoError(t, tts.Feature.ValidateOutput(preset, speech))
	speech.Language = "es"
	require.Error(t, tts.Feature.ValidateOutput(preset, speech))
	speech.Language, speech.Provider = "en", "another-provider"
	require.Error(t, tts.Feature.ValidateOutput(preset, speech))
}
