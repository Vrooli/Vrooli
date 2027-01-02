package server

import (
	"context"
	"time"

	audioH "audio-tools/handlers/audio"
	diagH "audio-tools/handlers/diagnostics"
	duplexH "audio-tools/handlers/duplex"
	healthH "audio-tools/handlers/health"
	hsH "audio-tools/handlers/health_status"
	hostedH "audio-tools/handlers/hosted"
	measuresH "audio-tools/handlers/measures"
	modelsH "audio-tools/handlers/models"
	plH "audio-tools/handlers/provider_lifecycle"
	uploadH "audio-tools/handlers/recordinguploads"
	sessionH "audio-tools/handlers/session"
	settingsH "audio-tools/handlers/settings"
	sttH "audio-tools/handlers/stt"
	summarizeH "audio-tools/handlers/summarize"
	ttsH "audio-tools/handlers/tts"
	usageH "audio-tools/handlers/usage"
	voicecloneH "audio-tools/handlers/voiceclone"

	"audio-tools/internal/ai/chains"
	"audio-tools/internal/ai/summarizechain"
	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/buildidentity"
	"audio-tools/internal/byokstore"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/controlplane"
	diagcore "audio-tools/internal/diagnostics"
	"audio-tools/internal/duplex"
	"audio-tools/internal/evidence"
	"audio-tools/internal/logx"
	"audio-tools/internal/modulekit"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"
	intsession "audio-tools/internal/session"
	"audio-tools/internal/store"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/capacity"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/native"
	sttpipeline "audio-tools/internal/stt/pipeline"
	sttsession "audio-tools/internal/stt/session"
	intsumm "audio-tools/internal/summarize"
	inttts "audio-tools/internal/tts"
	"audio-tools/internal/usagereport"
	"audio-tools/internal/voiceclone"

	"github.com/vrooli/api-core/schedule"

	"audio-tools/internal/catalog"
	"github.com/vrooli/api-core/database"
)

// Env is the small runtime configuration surface required by HTTP modules.
type (
	Env struct {
		OllamaURL           string
		SpeechActivityURL   string
		TTSCacheBackend     string
		TestIsolationActive func() bool
	}
	Chains struct {
		STT         *sttchain.Chain
		TTS         *ttschain.Chain
		Summarize   *summarizechain.Chain
		Coordinator *chains.Coordinator
	}
	CompositionStores struct {
		ProviderConfig *store.ProviderConfigStore
		VoiceOverrides *store.VoiceOverrideStore
		BYOK           *byokstore.Store
		STTStream      *store.STTStreamConfigStore
		STTSpeaker     *store.STTSpeakerConfigStore
		Wakeword       *store.WakeWordStore
		Speaker        *store.SpeakerStore
		TTSConfig      *store.TTSConfigStore
		Playback       *store.PlaybackStore
		Usage          *store.UsageStore
	}
	CompositionDeps struct {
		DB                        *database.RoutedDB
		Capabilities              *capabilities.Registry
		CapabilityLivenessLatency *capabilities.LatencyRecorder
		Logger                    logx.Logger
		Env                       Env
		Chains                    Chains
		ProviderRoutingLimits     *chains.Config
		SpeakerResource           *sttpipeline.SpeakerClient
		Diarization               diarization.Client
		AudioEngine               *audioformat.Engine
		EngineRegistry            *catalog.EngineRegistry
		EngineInventoryContext    context.Context
		Usage                     *usagereport.AsyncRecorder
		Stores                    CompositionStores
		Sessions                  *intsession.Registry
		StreamLedgers             *sttsession.Registry
		NativeTurnLifetime        *native.Lifetime
		RecordingJobs             *recordingjobs.Runtime
		RecordingUploads          *recordinguploads.Service
		HostedSpeechCancellation  hostedH.Canceler
		HostedSpeechOptions       hostedH.OptionsReader
		Duplex                    *duplex.Coordinator
		Cache                     *inttts.Cache
		SummarizeConfig           *intsumm.SummarizeConfig
		VoiceCloneService         *voiceclone.Service
		EvidenceRouter            *evidence.Router
	}
)

// composeServer is the transport composition boundary. Bootstrap constructs
// domain services; this function is the only place that adapts them to HTTP
// modules, keeping handler packages out of the dependency wiring file.
func Compose(d CompositionDeps) *Server {
	return compose(d, nil)
}

func compose(d CompositionDeps, labModules []modulekit.Module) *Server {
	db, capsRegistry, logger, chains := d.DB, d.Capabilities, d.Logger, d.Chains
	speakerResource, audioEngine, engineRegistry, usage := d.SpeakerResource, d.AudioEngine, d.EngineRegistry, d.Usage
	stores, sessions, streamLedgers, cache := d.Stores, d.Sessions, d.StreamLedgers, d.Cache
	summarizeConfig := d.SummarizeConfig
	controlPlane := controlplane.New()
	engineResolver := catalog.NewLiveResolver(controlPlane.Run, 30*time.Second)
	engineResolver.SetAvailability(func(ctx context.Context, id string) bool {
		return chains.STT != nil && chains.STT.LocalEngineServiceable(ctx, id)
	})
	selector := sttpkg.NewSelectorWithRegistry(chains.STT, audioEngine, engineRegistry)
	selector.SpeechActivityURL = d.Env.SpeechActivityURL
	selector.EngineResolver = engineResolver
	defaultCredential := func(ctx context.Context, capability string) (string, string, bool) {
		if stores.BYOK == nil {
			return "", "", false
		}
		credentials, err := stores.BYOK.List(ctx)
		if err != nil {
			return "", "", false
		}
		for _, credential := range credentials {
			if credential.Capability != capability {
				continue
			}
			key, ok, err := stores.BYOK.Get(ctx, credential.ProviderID, credential.Capability)
			if err == nil && ok && key != "" {
				return credential.ProviderID, key, true
			}
		}
		return "", "", false
	}
	sttDeps := sttH.Deps{
		// The resolver combines bounded control-plane facts with the chain's
		// provider-owned liveness signal. Its cache is shared by the picker and
		// automatic stream selection.
		Chain:              chains.STT,
		EvidenceRouter:     d.EvidenceRouter,
		Selector:           selector,
		Registry:           engineRegistry,
		EngineResolver:     engineResolver,
		SpeakerResource:    speakerResource,
		Diarization:        d.Diarization,
		Engine:             audioEngine,
		Logger:             logger,
		Clock:              schedule.System(),
		Usage:              usage,
		StreamConfig:       stores.STTStream,
		SpeakerConfig:      stores.STTSpeaker,
		Wakeword:           stores.Wakeword,
		Speaker:            stores.Speaker,
		Capacity:           sttcapacity.NewLedgerReporter(),
		Sessions:           streamLedgers,
		NativeTurnLifetime: d.NativeTurnLifetime,
		RecordingJobs:      d.RecordingJobs,
		RecordingUploads:   d.RecordingUploads,
		DefaultCredential:  defaultCredential,
	}
	diagnostics := diagcore.New(diagcore.Deps{
		STT:       chains.STT,
		TTS:       chains.TTS,
		Summarize: chains.Summarize,
		Transcode: audioformat.Transcoder{},
		Usage:     usage,
		STTConfig: func(ctx context.Context) (sttpkg.StreamConfig, error) {
			return sttH.ResolveStreamPipelineConfig(ctx, stores.STTStream)
		},
		Registry:        engineRegistry,
		QualityFixtures: diagcore.DefaultQualityFixtures(),
	})

	productModules := []modulekit.Module{
		healthH.Module(db, capsRegistry, "audio-tools-api", "1.0.0", healthH.BuildIdentity{
			BuildTime:      buildidentity.RuntimeBuildTime(),
			SourceIdentity: buildidentity.SourceIdentity,
		}),
		hsH.Module(hsH.Deps{Registry: capsRegistry, Logger: logger, Clock: schedule.System(), Latency: d.CapabilityLivenessLatency, DictationStream: sttH.DictationStreamReadiness(sttDeps)}),
		plH.Module(plH.Deps{Registry: capsRegistry, Controller: capabilities.NewCLIController(), Logger: logger, Clock: schedule.System(), InvalidateEngineCache: engineResolver.Invalidate}),
		// The model registry is static, validated data: one embedded seed, one
		// projection. It is mounted here so the CLI, UI, and operators read the
		// same facts the selector uses instead of hardcoding model ids.
		modelsH.Module(modelsH.Deps{Catalog: catalog.DefaultModels(), SupportsLocalBatchModel: chains.STT.SupportsLocalBatchModel}),
		measuresH.Module(measuresH.Deps{BYOK: stores.BYOK, Speakers: stores.Speaker, Wakewords: stores.Wakeword, Logger: logger, Clock: schedule.System()}),
		audioH.Module(logger),
		hostedH.Module(d.HostedSpeechCancellation, d.HostedSpeechOptions),
		duplexH.Module(duplexH.Deps{Coordinator: d.Duplex, Logger: logger, Clock: schedule.System()}),
		sessionH.Module(sessions, logger, schedule.System()),
		settingsH.Module(settingsH.Deps{Logger: logger, ProviderConfig: stores.ProviderConfig, BYOK: stores.BYOK, VoiceOverrides: stores.VoiceOverrides, Coordinator: chains.Coordinator, ProviderRoutingLimits: d.ProviderRoutingLimits}),
		sttH.Module(sttDeps),
		uploadH.Module(d.RecordingUploads),
		summarizeH.Module(chains.Summarize, func() intsumm.SummarizeConfig { return *summarizeConfig }, func(c intsumm.SummarizeConfig) { *summarizeConfig = c }, func(ctx context.Context) ([]intsumm.SummarizeModelInfo, error) {
			return intsumm.ListSummarizeModels(ctx)
		}, logger, schedule.System(), usage),
		ttsH.Module(ttsH.Deps{Chain: chains.TTS, SummarizeChain: chains.Summarize, Engine: audioEngine, Logger: logger, Clock: schedule.System(), Usage: usage, Cache: cache, CacheBackend: d.Env.TTSCacheBackend, ConfigStore: stores.TTSConfig, Playback: stores.Playback, DefaultCredential: defaultCredential}),
		usageH.Module(usageH.Deps{Logger: logger, Clock: schedule.System(), Store: stores.Usage}),
		diagH.Module(diagnostics, logger),
		voicecloneH.Module(voicecloneH.Deps{Service: d.VoiceCloneService, Logger: logger, Clock: schedule.System()}),
	}
	productModules = append(productModules, labModules...)
	composed := New(Deps{Clock: schedule.System(), Logger: logger}, productModules...)
	if chains.STT != nil && controlPlane.Available() {
		engineResolver.StartInventoryRefresh(d.EngineInventoryContext, engineRegistry)
	}
	return composed
}
