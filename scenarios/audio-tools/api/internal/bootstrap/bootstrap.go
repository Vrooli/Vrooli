package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	lpbsclients "audio-tools/integrations/lpbs/clients"
	"audio-tools/internal/byok"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/evidence"
	"audio-tools/internal/logx"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/server"
	intsession "audio-tools/internal/session"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/native"
	sttsession "audio-tools/internal/stt/session"
	intsumm "audio-tools/internal/summarize"
	inttts "audio-tools/internal/tts"
	"audio-tools/internal/usagereport"
	"audio-tools/internal/voiceclone"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

// Deps is the bundle of everything Build constructs. main.go does not
// read it (it only needs the *server.Server and a cleanup func); the
// struct is exported for tests that want to introspect individual
// singletons without re-running Build.
type Deps struct {
	NativeTurns *native.Lifetime
	Env         Env
	DB          *database.RoutedDB
	FileRoots   *filerouting.RoutedRoots
	DSN         string
	Stores      Stores
	Chains      Chains
	BYOK        byok.Registries
	TTS         *inttts.Service
	Summ        *intsumm.Summarizer
	Cache       *inttts.Cache
	Session     *intsession.Registry
	Usage       *usagereport.AsyncRecorder
	Cleanup     func() error
}

// BuildWithDeps constructs the server and exposes the constructed singletons
// to the process composition root. In particular, main uses DB to mount the
// dev-only routed-pool service before requests reach the scenario handler.
func BuildWithDeps(ctx context.Context) (*server.Server, *Deps, func() error, error) {
	hosted, err := loadHostedSpeech()
	if err != nil {
		return nil, nil, nil, err
	}
	return BuildWithHostedSpeech(ctx, hosted)
}

// BuildWithHostedSpeech exposes prepared-result speech clients to an owner
// composition that has independently qualified the matching LPBS routes.
func BuildWithHostedSpeech(ctx context.Context, hosted HostedSpeech) (*server.Server, *Deps, func() error, error) {
	return buildWithLedger(ctx, hosted, "")
}

func buildWithLedger(ctx context.Context, hosted HostedSpeech, ledger string) (*server.Server, *Deps, func() error, error) {
	env := Load()
	env.inferenceLedger = ledger
	ttsPlan, env, err := resolveTTSStartupPlan(ctx, env)
	if err != nil {
		return nil, nil, nil, err
	}
	env.hostedSpeech, err = validateHostedSpeech(hosted, env.LPBSBaseURL)
	if err != nil {
		return nil, nil, nil, err
	}

	db, _, err := OpenDB(ctx, env)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open db: %w", err)
	}
	stores, err := BuildStores(db, env)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("build stores: %w", err)
	}
	byokCheckers, err := declaredBYOKCredentialCheckers(stores.BYOK.List, stores.BYOK.Get)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("build BYOK credential checkers: %w", err)
	}

	logger := logx.Std{L: log.Default()}

	capabilityDeps, err := buildCapabilitySubsystem(env, ttsPlan.url, ttsPlan.backend, ttsPlan.provider, byokCheckers)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	capsRegistry := capabilityDeps.registry
	livenessCheckers := capabilityDeps.livenessCheckers
	summCfg := capabilityDeps.summarizeConfig
	speech, err := buildSpeechSubsystem(env, ttsPlan, logger, capsRegistry, capabilityDeps.doer, summCfg)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, err
	}
	audioEngine, engineRegistry := speech.audioEngine, speech.engineRegistry
	speakerClient := speech.speakerClient
	ttsCache, ttsSvc, summarizer := speech.cache, speech.tts, speech.summarizer
	byokRegistries, chs := speech.byok, speech.chains
	providerRoutingLimits := providerRoutingUpperBounds(env)
	if err := applyStoredProviderRouting(ctx, stores.ProviderConfig, chs.Coordinator, env); err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("load persisted provider routing: %w", err)
	}

	// BYOK health reports credential presence without exposing its value.
	// Browser availability is observed by the client that owns that capability.
	for id, checker := range byokCheckers {
		livenessCheckers[id] = checker
	}
	// Time the liveness checks at the registry seam so the health response can
	// report a measured latency instead of a permanent zero. Readiness checks
	// keep their own path; only the liveness tier feeds Get/Refresh/Stream.
	livenessLatency := capabilities.NewLatencyRecorder()
	capsRegistry.SetLivenessCheckers(livenessLatency.WrapAll(livenessCheckers))

	sessionRegistry := intsession.NewRegistry()
	// The streaming ledger owns recoverable captured PCM until processed
	// acknowledgement. Keep it in the scenario-private runtime data directory
	// (not the repository) so a process restart can resume a turn.
	streamNamespace, err := storage.ScenarioNamespace("audio-tools")
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("resolve stt session namespace: %w", err)
	}
	streamResolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("create stt session storage resolver: %w", err)
	}
	streamPaths, err := streamResolver.Resolve(storage.Options{ScenarioID: streamNamespace})
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("resolve stt session storage: %w", err)
	}
	fileRoots := filerouting.New(streamPaths)
	streamLedgers, err := sttsession.NewRoutedDiskRegistry(fileRoots, 0)
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("create stt session ledger: %w", err)
	}
	usageRecorder := usagereport.New(stores.Usage, logger)

	cloneService := voiceclone.NewService(voiceclone.Config{
		ModelDir:           env.VoiceCloneModelDir,
		QwenPython:         env.VoiceCloneQwenPython,
		ExtractPython:      env.VoiceCloneExtractPython,
		ExtractNeuralModel: env.VoiceCloneExtractNeuralModel,
		ExtractNeuralSite:  env.VoiceCloneExtractNeuralSite,
		ConsentKeyFile:     env.VoiceCloneConsentKeyFile,
		RevocationFile:     env.VoiceCloneRevocationFile,
	}, logger)

	diarizationClient := diarization.NewNemotronClient(env.NemotronURL)

	nativeTurns := native.NewLifetime(ctx)
	// The live request path and the `evidence explain` CLI share one evidence
	// store and one checked lexicographic rule.
	evidenceStore, err := evidence.Wrap(ctx, db.Primary())
	if err != nil {
		_ = db.Close()
		return nil, nil, nil, fmt.Errorf("wrap evidence store: %w", err)
	}
	evidenceRouter := evidence.NewRouter(evidenceStore, evidence.DefaultRule())
	compositionDeps := server.CompositionDeps{
		NativeTurnLifetime: nativeTurns,
		DB:                 db, Capabilities: capsRegistry, Logger: logger, CapabilityLivenessLatency: livenessLatency,
		Env: server.Env{
			OllamaURL:         env.OllamaURL,
			SpeechActivityURL: env.SpeechActivityURL,
			TTSCacheBackend:   ttsPlan.cacheBackend,
			TestIsolationActive: func() bool {
				return db.HasTestPool() && fileRoots.HasTestRoots()
			},
		},
		Chains:                server.Chains{STT: chs.STT, TTS: chs.TTS, Summarize: chs.Summarize, Coordinator: chs.Coordinator},
		ProviderRoutingLimits: &providerRoutingLimits,
		SpeakerResource:       speakerClient, Diarization: diarizationClient, AudioEngine: audioEngine, EngineRegistry: engineRegistry, Usage: usageRecorder,
		Stores:   server.CompositionStores{ProviderConfig: stores.ProviderConfig, VoiceOverrides: stores.VoiceOverrides, BYOK: stores.BYOK, STTStream: stores.STTStream, STTSpeaker: stores.STTSpeaker, Wakeword: stores.Wakeword, Speaker: stores.Speaker, TTSConfig: stores.TTSConfig, Playback: stores.Playback, Usage: stores.Usage},
		Sessions: sessionRegistry, StreamLedgers: streamLedgers, Cache: ttsCache, SummarizeConfig: &summCfg,
		VoiceCloneService: cloneService,
		EvidenceRouter:    evidenceRouter,
	}
	compositionDeps.Duplex = buildDuplex(ctx, env, chs, logger)
	recordingRuntime := recordingjobs.NewRuntime(ctx, stores.Recordings)
	compositionDeps.RecordingJobs = recordingRuntime
	compositionDeps.RecordingUploads = stores.RecordingUploads
	if env.hostedSpeech.BatchSTT || len(env.hostedSpeech.PresetVoices) != 0 {
		compositionDeps.HostedSpeechCancellation = lpbsclients.NewHostedBatchCancellation(
			env.LPBSBaseURL, env.hostedSpeech.BatchSTT, len(env.hostedSpeech.PresetVoices) != 0,
		)
		compositionDeps.HostedSpeechOptions = hostedOptions(env, stores.ProviderConfig)
	}
	stopUploadSweep := stores.RecordingUploads.StartExpirySweep(ctx, func(err error) {
		logger.Printf("recording upload retention sweep failed: %T", err)
	})
	engineInventoryCtx, stopEngineInventory := context.WithCancel(ctx)
	compositionDeps.EngineInventoryContext = engineInventoryCtx
	if env.WhisperOwner != nil {
		// Warm only an already running managed worker. Never start a resource here.
		go func() {
			if _, live := env.WhisperOwner.LiveOwner(); live {
				speech.whisper.WhisperAvailable(engineInventoryCtx)
			}
		}()
	}
	srv := server.Compose(compositionDeps)

	cleanup := func() error {
		stopEngineInventory()
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = nativeTurns.Close(stopCtx)
		stopUploadSweep()
		recordingRuntime.Close()
		return errors.Join(cloneService.Close(), chs.inference.Close(), db.Close())
	}
	return srv, &Deps{NativeTurns: nativeTurns, Env: env, DB: db, FileRoots: fileRoots, Stores: stores, Chains: chs, BYOK: byokRegistries, TTS: ttsSvc, Summ: summarizer, Cache: ttsCache, Session: sessionRegistry, Usage: usageRecorder, Cleanup: cleanup}, cleanup, nil
}

// Build is the compatibility constructor used by in-process tests and callers
// that only need the server. Production should use BuildWithDeps to mount the
// routed database's dev-only isolation endpoint.
func Build(ctx context.Context) (*server.Server, func() error, error) {
	srv, _, cleanup, err := BuildWithDeps(ctx)
	return srv, cleanup, err
}
