package stt

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func streamConfigSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "engine"}, {Name: "streaming-mode"}, {Name: "strategy-preference"},
		{Name: "vad-silence-ms"}, {Name: "overlap-window-ms"}, {Name: "overlap-commit-runs"},
		{Name: "overlap-max-stall-rejects"}, {Name: "hallucination-filter"}, {Name: "vad-filter"},
		{Name: "no-speech-threshold"}, {Name: "logprob-threshold"}, {Name: "denoise"},
	}}
}

func TestStreamConfigUpdateFromFlagsBuildsSparseMaskInCLIOrder(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	ctx, _ := cliapptest.NewCapturedRunContext(app, streamConfigSchema(), cliapptest.TestRunContextOptions{Flags: map[string]string{
		"engine": "auto", "streaming-mode": "off", "strategy-preference": "overlap",
		"vad-silence-ms": "900", "overlap-window-ms": "2400", "overlap-commit-runs": "3",
		"overlap-max-stall-rejects": "0", "hallucination-filter": "false", "vad-filter": "true",
		"no-speech-threshold": "0.25", "logprob-threshold": "-2", "denoise": "true",
	}})
	cfg, mask, err := streamConfigUpdateFromFlags(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"streaming_mode", "strategy_preference", "engine_id", "vad_silence_ms", "overlap_window_ms", "overlap_commit_runs", "overlap_max_stall_rejects", "hallucination_filter_enabled", "vad_filter_enabled", "no_speech_threshold", "logprob_threshold", "denoise_enabled"}, mask.GetPaths())
	require.Empty(t, cfg.GetEngineId(), "auto clears the engine pin")
	require.Equal(t, sttv1.StreamingMode_STREAMING_MODE_OFF, cfg.GetStreamingMode())
	require.Equal(t, sttv1.StrategyPreference_STRATEGY_PREFERENCE_OVERLAP, cfg.GetStrategyPreference())
	require.EqualValues(t, 900, cfg.GetVadSilenceMs())
	require.EqualValues(t, 2400, cfg.GetOverlapWindowMs())
	require.EqualValues(t, 3, cfg.GetOverlapCommitRuns())
	require.EqualValues(t, 0, cfg.GetOverlapMaxStallRejects())
	require.False(t, cfg.GetHallucinationFilterEnabled())
	require.True(t, cfg.GetVadFilterEnabled())
	require.Equal(t, 0.25, cfg.GetNoSpeechThreshold())
	require.Equal(t, -2.0, cfg.GetLogprobThreshold())
	require.True(t, cfg.GetDenoiseEnabled())
}

func TestStreamConfigUpdateFromFlagsRejectsEmptyAndMalformedValues(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	for _, tc := range []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"empty", nil, "at least one streaming/egress lever flag"},
		{"invalid engine mode", map[string]string{"streaming-mode": "always"}, "--streaming-mode must be auto|off"},
		{"invalid bool", map[string]string{"hallucination-filter": "yes"}, "--hallucination-filter must be true|false"},
		{"invalid integer", map[string]string{"vad-silence-ms": "many"}, "--vad-silence-ms must be integer"},
		{"invalid float", map[string]string{"no-speech-threshold": "quiet"}, "--no-speech-threshold must be a number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := cliapptest.NewCapturedRunContext(app, streamConfigSchema(), cliapptest.TestRunContextOptions{Flags: tc.flags})
			_, _, err := streamConfigUpdateFromFlags(ctx)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRenderEngineImpactCoversResourceAndConsumerStates(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	for _, tc := range []struct {
		name string
		msg  *sttv1.GetEngineSwitchImpactResponse
		want string
	}{
		{"no resource", &sttv1.GetEngineSwitchImpactResponse{}, "has no local backing resource"},
		{"unknown consumers", &sttv1.GetEngineSwitchImpactResponse{Resource: "whisper", StopCommand: "make stop-whisper"}, "not safe to stop blindly"},
		{"no consumers", &sttv1.GetEngineSwitchImpactResponse{Resource: "whisper", ConsumersKnown: true, StopCommand: "make stop-whisper"}, "safe to stop to reclaim compute/VRAM"},
		{"shared consumer", &sttv1.GetEngineSwitchImpactResponse{Resource: "whisper", ConsumersKnown: true, Consumers: []*sttv1.ScenarioResourceConsumer{{DisplayName: "Audio Lab", Scenario: "audio-lab", Required: true}}}, "Audio Lab (audio-lab) (required)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, buf := cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "engine"}}}, cliapptest.TestRunContextOptions{Positionals: map[string]string{"engine": "whisper-local"}})
			require.NoError(t, renderEngineImpact(ctx, tc.msg))
			require.Contains(t, buf.String(), tc.want)
		})
	}
}

func TestRenderEnginesEmptyAndHumanDetails(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	ctx, buf := cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{}, cliapptest.TestRunContextOptions{})
	require.NoError(t, renderEngines(ctx, &sttv1.ListEnginesResponse{}))
	require.Contains(t, buf.String(), "No STT engines declared in the manifest.")

	ctx, buf = cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{}, cliapptest.TestRunContextOptions{})
	require.NoError(t, renderEngines(ctx, &sttv1.ListEnginesResponse{Engines: []*sttv1.EngineInfo{{
		Id: "whisper", DisplayName: "Whisper", NativeStreaming: true, Available: true, IsActive: true, Verdict: "selected", Reason: "operator pin",
	}}}))
	require.Contains(t, buf.String(), "* whisper")
	require.Contains(t, buf.String(), "[, native-streaming, available, selected]")
	require.Contains(t, buf.String(), "verdict=selected reason=operator pin")
}
