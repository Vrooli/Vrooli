package stt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"audio-tools/internal/capabilities"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"

	"audio-tools/internal/catalog"
	"github.com/stretchr/testify/require"
)

type observableSTTProvider struct {
	*sttmocks.FakeProvider
}

func (observableSTTProvider) IsServiceable(context.Context) bool { return true }

// A healthy alternative and Sherpa's general health endpoint cannot mask the
// failure of the pinned Sherpa streaming workload.
func TestDictationStreamReadinessRespectsConfiguredEngineAndStrategy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		engine   string
		mode     string
		strategy string
		sherpaUp bool
		want     capabilities.Status
		provider string
	}{
		{"pinned Sherpa", "sherpa-streaming", "auto", "auto", true, capabilities.StatusAvailable, "sherpa-stt"},
		{"pinned Sherpa down while Whisper is up", "sherpa-streaming", "auto", "auto", false, capabilities.StatusUnavailable, "sherpa-stt"},
		{"pinned engine does not support forced strategy", "sherpa-streaming", "auto", "vad", true, capabilities.StatusUnavailable, "sherpa-stt"},
		{"explicitly disabled streaming", "sherpa-streaming", "off", "auto", true, capabilities.StatusUnavailable, ""},
		{"local Whisper serving bounded VAD segmentation", "whisper-local", "auto", "auto", false, capabilities.StatusAvailable, "whisper-stt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz/stt" {
					t.Error("expected workload-specific health probe, got", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if !tc.sherpaUp {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				_, _ = w.Write([]byte(`{"streaming_model_loaded":` + strconv.FormatBool(tc.sherpaUp) + `}`))
			}))
			defer server.Close()
			whisper := observableSTTProvider{sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})}
			chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{
				"whisper-local":    whisper,
				"sherpa-streaming": sttchain.NewSherpaProvider(server.URL),
			}})
			registry := catalog.DefaultEngines()
			config := newStreamCfgStoreT(t)
			ctx := context.Background()
			require.NoError(t, config.Set(ctx, `{"engine_id":"`+tc.engine+`","streaming_mode":"`+tc.mode+`","strategy_preference":"`+tc.strategy+`"}`))
			read := DictationStreamReadiness(Deps{Chain: chain, Selector: sttpkg.NewSelectorWithRegistry(chain, nil, registry), Registry: registry, StreamConfig: config})
			got := read(ctx, nil)
			require.Equal(t, tc.want, got.Status, "%+v", got)
			require.Equal(t, tc.provider, got.ProviderID)
		})
	}
}
