package main

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	diagnosticsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/diagnostics"
	healthstatusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status"
	healthstatusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status/health_status_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/shared"
)

type voiceHealthFixture struct {
	healthstatusconnect.UnimplementedHealthStatusServiceHandler
	stt *healthstatusv1.CapabilityHealth
}

func (f voiceHealthFixture) GetProviderHealth(context.Context, *connect.Request[healthstatusv1.GetProviderHealthRequest]) (*connect.Response[healthstatusv1.GetProviderHealthResponse], error) {
	return connect.NewResponse(&healthstatusv1.GetProviderHealthResponse{Capabilities: []*healthstatusv1.CapabilityHealth{f.stt}}), nil
}

func TestAudioToolsFeatureResolverDistinguishesBatchAndDictation(t *testing.T) {
	const available = sharedv1.ProviderState_PROVIDER_STATE_AVAILABLE
	const unavailable = sharedv1.ProviderState_PROVIDER_STATE_UNAVAILABLE

	for _, tc := range []struct {
		name         string
		batch        sharedv1.ProviderState
		dictation    *healthstatusv1.DictationStreamReadiness
		wantBatch    string
		wantStream   string
		streamReason string
	}{
		{"native stream only", unavailable, &healthstatusv1.DictationStreamReadiness{State: available}, "unavailable", "available", ""},
		{"batch despite failed selected stream", available, &healthstatusv1.DictationStreamReadiness{State: unavailable, Reason: "selected engine unavailable"}, "available", "unavailable", "selected engine unavailable"},
		{"older owner without typed stream readiness", available, nil, "available", "unknown", "dictation_stream_unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stt := &healthstatusv1.CapabilityHealth{
				Capability:      diagnosticsv1.Capability_CAPABILITY_STT,
				EffectiveState:  available,
				DictationStream: tc.dictation,
				Providers: []*sharedv1.ProviderHealth{
					{ProviderId: "browser", Tier: commonv1.ProviderTier_PROVIDER_TIER_BROWSER, State: available},
					{ProviderId: "sherpa", Tier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL, State: available},
					{ProviderId: "whisper", Tier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL, State: tc.batch},
				},
				ProviderFeatures: map[string]*healthstatusv1.ProviderFeatures{
					"browser": {Features: []string{"voice-input", "voice-streaming"}},
					"sherpa":  {Features: []string{"voice-streaming"}},
					"whisper": {Features: []string{"voice-input"}},
				},
			}
			_, handler := healthstatusconnect.NewHealthStatusServiceHandler(voiceHealthFixture{stt: stt})
			server := httptest.NewServer(handler)
			defer server.Close()
			statuses, reasons := (audioToolsFeatureResolverAdapter{}).ResolveFeatures(context.Background(), server.URL)
			if statuses["voice-input"] != tc.wantBatch || statuses["voice-streaming"] != tc.wantStream {
				t.Errorf("readiness = %v, want batch %s and stream %s", statuses, tc.wantBatch, tc.wantStream)
			}
			if reasons["voice-streaming"] != tc.streamReason {
				t.Errorf("stream reason = %q, want %q", reasons["voice-streaming"], tc.streamReason)
			}
		})
	}
}
