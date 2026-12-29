package bootstrap

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"audio-tools/internal/ai/summarizechain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/byok"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/catalog"
	"audio-tools/internal/httpc"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/backend"
	sttpipeline "audio-tools/internal/stt/pipeline"
	intsumm "audio-tools/internal/summarize"
	inttts "audio-tools/internal/tts"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/packages/capacity"
)

type speechSubsystem struct {
	audioEngine    *audioformat.Engine
	engineRegistry *catalog.EngineRegistry
	speakerClient  *sttpipeline.SpeakerClient
	whisper        *sttpipeline.WhisperTranscriber
	cache          *inttts.Cache
	tts            *inttts.Service
	byok           byok.Registries
	chains         Chains
	summarizer     *intsumm.Summarizer
}

func buildSpeechSubsystem(env Env, plan ttsStartupPlan, logger logx.Logger, capsRegistry *capabilities.Registry, doer httpc.Doer, summarizeConfig intsumm.SummarizeConfig) (speechSubsystem, error) {
	inference := &capacity.HostBroker{DBPath: env.inferenceLedger}

	// audioEngine is the single audio-format substrate: one instance shared
	// across the STT pipeline (Whisper-container handling), the streaming
	// Segmenter (live PCM decode), the selector capability gate, and TTS
	// egress. It holds no per-session state.
	audioEngine := audioformat.New()
	// engineRegistry is the STT engine-capability manifest (single source of
	// truth). The selector derives the Local tier's eligible strategies from
	// it; the Segmenter derives the egress-gate stage set from it.
	engineRegistry := catalog.DefaultEngines()
	// Speaker Verification owns enrolled identity and target-speaker extraction.
	// It has a separate endpoint from Sherpa's STT/TTS adapter so either resource
	// can be unavailable without redirecting speaker requests to unrelated routes.
	speakerClient := &sttpipeline.SpeakerClient{BaseURL: env.SpeakerVerificationURL, Doer: doer}
	whisperSvc := sttpipeline.NewWhisperTranscriber(
		capsRegistry,
		env.WhisperURL+"/asr?output=json",
		doer, audioEngine,
	)
	whisperSvc.SetOrdinaryRecordingHTTPClient(httpc.DeadlineBoundDoer())
	whisperSvc.SetManagedInferenceClient(env.WhisperOwner)
	// On-demand STT backend recovery (plan L1): when a transcribe hits a down
	// whisper backend, ensure it is running and retry once. Single-flight +
	// cooldown + allowlist live in the Ensurer. STT_AUTO_ENSURE (default on)
	// lets operators disable the auto-start.
	autoEnsure := sttpipeline.AutoEnsureEnabledFromEnv()
	speakerResource := env.speakerRecoveryResource(engineRegistry, autoEnsure)
	ensurer := sttbackend.NewCLIEnsurer(append(sttBackendResources(engineRegistry), speakerResource))
	whisperSvc.SetBackendEnsurer(ensurer, "whisper")
	whisperSvc.SetAutoEnsure(autoEnsure)
	if speakerResource != "" {
		speakerClient.StartWorker = func(ctx context.Context) error {
			return ensurer.EnsureRunning(ctx, speakerResource)
		}
	}

	cacheNamespace, err := storage.ScenarioNamespace("audio-tools")
	if err != nil {
		return speechSubsystem{}, fmt.Errorf("resolve TTS cache namespace: %w", err)
	}
	cacheResolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return speechSubsystem{}, fmt.Errorf("create TTS cache storage resolver: %w", err)
	}
	cachePaths, err := cacheResolver.Resolve(storage.Options{ScenarioID: cacheNamespace})
	if err != nil {
		return speechSubsystem{}, fmt.Errorf("resolve TTS cache storage: %w", err)
	}
	ttsCache, err := inttts.NewPersistentCache(64*1024*1024, filepath.Join(cachePaths.DataDir, "tts-cache"), 30*24*time.Hour)
	if err != nil {
		return speechSubsystem{}, fmt.Errorf("create TTS cache: %w", err)
	}
	ttsServices := make(map[string]*inttts.Service, len(plan.providers))
	var ttsSvc *inttts.Service
	if env.TTSBackend == "auto" {
		for _, provider := range plan.providers {
			baseURL, err := declaredTTSURL(provider, plan.urls)
			if err != nil {
				return speechSubsystem{}, err
			}
			model := declaredTTSRuntimeModelID(provider.ID, provider.TTSRuntime.ModelRole)
			ttsServices[provider.ID] = newLocalTTSService(baseURL, model, provider.TTSRuntime.SpeedMode, provider.TTSRuntime.CacheBackend, provider.ID, doer, logger, capsRegistry, ttsCache, inference)
			if provider.TTSRuntime.BackendID == plan.backend {
				ttsSvc = ttsServices[provider.ID]
			}
		}
		if ttsSvc == nil {
			return speechSubsystem{}, fmt.Errorf("audio-tools/bootstrap: selected TTS backend %q has no declared service", plan.backend)
		}
	} else {
		ttsSvc = newLocalTTSService(plan.url, plan.model, plan.speedMode, plan.cacheBackend, plan.providerID, doer, logger, capsRegistry, ttsCache, inference)
		serviceProviderID := plan.provider.ID
		ttsServices[serviceProviderID] = ttsSvc
	}

	// The production Audio Tools local summarizer submits its task through AI
	// Gateway, preserving LOCAL_ONLY and the transcript/text privacy basis. The
	// summary evaluation package keeps its explicit resource-ollama runner as an
	// experiment owner; it is not the serving caller.
	summarizer := intsumm.NewSummarizerWithTaskRunner(summarizechain.NewAIGatewayRunner())

	byokRegistries := byok.NewRegistries()
	chs := BuildChains(env, whisperSvc, ttsServices, summarizer, byokRegistries, logger, inference)
	return speechSubsystem{
		audioEngine: audioEngine, engineRegistry: engineRegistry, speakerClient: speakerClient,
		whisper: whisperSvc, cache: ttsCache, tts: ttsSvc, byok: byokRegistries,
		chains: chs, summarizer: summarizer,
	}, nil
}

func sttBackendResources(registry *catalog.EngineRegistry) []string {
	if registry == nil {
		return nil
	}
	resources := make([]string, 0, len(registry.Engines()))
	for _, engine := range registry.Engines() {
		if engine.Kind == catalog.EngineKindLocalResource && engine.Resource != "" {
			resources = append(resources, engine.Resource)
		}
	}
	return resources
}

// Only the injected endpoint can wake the declared local speaker provider.
// Ignore arbitrary resource names and providers for other capabilities.
func (env Env) speakerRecoveryResource(registry *catalog.EngineRegistry, enabled bool) string {
	if !enabled || !env.managedSpeaker || registry == nil {
		return ""
	}
	_, method, ok := registry.ActiveSpeakerMethod()
	if !ok || method.Status == "reserved" {
		return ""
	}
	for _, p := range catalog.ByCapability(catalog.CapabilitySpeaker) {
		if slug, ok := catalog.ResourceSlugForProviderID(p.ID); ok && slug == method.BackendResource {
			return slug
		}
	}
	return ""
}
