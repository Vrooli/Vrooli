package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	diagnosticsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/diagnostics"
	healthstatusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status"
	healthstatusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status/health_status_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/shared"
	"swarm-manager/handlers/discovery"
	"swarm-manager/integrations/audiotools"
)

// audioToolsResolverAdapter bridges the audiotools.URLResolver (no context
// in its Resolve method) to the discovery.AudioToolsResolver interface
// the Connect handler depends on. Holds a pointer back into the Server so
// resolver swaps (e.g., env-var override late binding) are picked up live.
type audioToolsResolverAdapter struct {
	srv *Server
}

func newAudioToolsResolverAdapter(s *Server) discovery.AudioToolsResolver {
	return &audioToolsResolverAdapter{srv: s}
}

func (a *audioToolsResolverAdapter) Resolve(ctx context.Context) (string, error) {
	if a == nil || a.srv == nil || a.srv.audioToolsResolver == nil {
		return "", errors.New("audio-tools resolver not configured")
	}
	// Future: thread ctx into audiotools.URLResolver. For now Resolve()
	// uses its own short timeout (see ScenarioResolver.Timeout).
	_ = ctx
	return a.srv.audioToolsResolver.Resolve()
}

type audioToolsFeatureResolverAdapter struct{}

func (audioToolsFeatureResolverAdapter) ResolveFeatures(ctx context.Context, baseURL string) (map[string]string, map[string]string) {
	client := healthstatusconnect.NewHealthStatusServiceClient(&http.Client{Timeout: 2 * time.Second}, baseURL)
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	resp, err := client.GetProviderHealth(probeCtx, connect.NewRequest(&healthstatusv1.GetProviderHealthRequest{}))
	if err != nil || resp == nil {
		return nil, nil
	}
	for _, capability := range resp.Msg.GetCapabilities() {
		if capability.GetCapability() != diagnosticsv1.Capability_CAPABILITY_STT {
			continue
		}
		input := "unknown"
		for _, provider := range capability.GetProviders() {
			features := capability.GetProviderFeatures()[provider.GetProviderId()].GetFeatures()
			if provider.GetTier() == commonv1.ProviderTier_PROVIDER_TIER_BROWSER || !slices.Contains(features, "voice-input") {
				continue
			}
			status := providerStateStatus(provider.GetState())
			if status == "available" {
				input = status
				break
			}
			if status == "unavailable" {
				input = status
			}
		}
		route := capability.GetDictationStream()
		stream := providerStateStatus(route.GetState())
		statuses := map[string]string{"voice-input": input, "voice-streaming": stream}
		reasons := map[string]string{}
		if input != "available" {
			reasons["voice-input"] = "speech_provider_" + input
		}
		if stream != "available" {
			reason := route.GetReason()
			if reason == "" {
				reason = "dictation_stream_" + stream
			}
			reasons["voice-streaming"] = reason
		}
		return statuses, reasons
	}
	return nil, nil
}

func providerStateStatus(state sharedv1.ProviderState) string {
	switch state {
	case sharedv1.ProviderState_PROVIDER_STATE_AVAILABLE:
		return "available"
	case sharedv1.ProviderState_PROVIDER_STATE_UNAVAILABLE:
		return "unavailable"
	default:
		return "unknown"
	}
}

// resolveAudioToolsResolver constructs the resolver based on environment.
// AUDIO_TOOLS_URL takes precedence (dev/test); otherwise the lifecycle
// scenario resolver is used, wrapped in a 30s TTL cache.
func resolveAudioToolsResolver() audiotools.URLResolver {
	envResolver := audiotools.EnvResolver{EnvVar: "AUDIO_TOOLS_URL"}
	if v, err := envResolver.Resolve(); err == nil && v != "" {
		return envResolver
	}
	return &audiotools.CachedResolver{
		Inner: audiotools.ScenarioResolver{Slug: "audio-tools"},
	}
}
