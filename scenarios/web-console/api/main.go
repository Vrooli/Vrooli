package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"

	capsH "web-console/handlers/capabilities"
	"web-console/internal/audioports"
	"web-console/internal/backend"
	"web-console/internal/capabilities"
	"web-console/internal/config"
	"web-console/internal/dbx"
	"web-console/internal/errorcontract"
	"web-console/internal/events"
	"web-console/internal/filepreview"
	"web-console/internal/legacymigrate"
	"web-console/internal/metrics"
	"web-console/internal/sessionstore"
	"web-console/internal/tailer"
	"web-console/session"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	healthstatusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status"
	_ "modernc.org/sqlite"
	sessionsH "web-console/handlers/sessions"
	audiotoolsint "web-console/integrations/audiotools"
	intai "web-console/internal/ai"
	internalContinuity "web-console/internal/continuity"

	intsessions "web-console/internal/sessions"

	intgrouptemplates "web-console/internal/grouptemplates"
	inthandoffrules "web-console/internal/handoffrules"
	intsnippets "web-console/internal/snippets"
	intworkspace "web-console/internal/workspace"
)

// Audio fields: speechProcessor, sttPort, ttsPort and summarizer are audio
// capability ports backed by the audio-tools scenario in production; tests
// substitute via the Set* methods. audio-tools is an optional try-start
// dependency declared in .vrooli/service.json: lifecycle may bring it up, but
// terminal workspace boot must not fail when audio-tools is absent. All
// voice/TTS synthesis, summarization, voice listing, and cache logic lives in
// audio-tools. The web-console-side state is limited to: the small Claude-hook
// routing diagnostics
// (lastTTS* fields), the Claude-hook auto/backend/startMuted preference
// triple (ttsHookConfigState), and the auto-summarize policy cache
// (summarizeAutoPolicy*).
type Server struct {
	db *database.RoutedDB
	// contentReceipts caches the explicit integrity audit's content hash.
	contentReceipts *internalContinuity.ContentReceiptCache
	roots           *filerouting.RoutedRoots
	router          *mux.Router
	sessions        *session.Manager
	hub             *ConversationHub
	webSockets      *webSocketQuiescer
	privateBrowsers privateBrowserLaunches
	// agentTypes caches each session's agent harness for activity detection.
	agentTypes agentTypeCache
	// promptAnswering is the host policy for answering prompts from Messages.
	promptAnswering promptAnswering
	events          *events.Logger
	metrics         *metrics.Metrics
	backendRegistry *backend.Registry
	sessionStore    sessionstore.Store
	// lifecycleDelete is installed from the sessions transport adapter so
	// retention cleanup cannot bypass the canonical lifecycle owner.
	lifecycleDelete        func(context.Context, string) error
	desktopCreateSession   func(context.Context, sessionsH.CreateInput) (sessionsH.Session, error)
	aiChain                *intai.Chain
	shortcuts              ShortcutStore
	aiConfig               intai.ConfigStore
	ai                     *intai.Service
	sweeper                *session.ExpirationSweeper
	conversationRetention  *conversationRetentionSweeper
	conversationControlMu  sync.Mutex
	clientFailureEvents    clientFailureEventCache
	catalogApplyMu         sync.Mutex
	conversationControl    *conversationControlState
	managedCodex           *managedCodexRegistry
	agentVoiceMu           sync.Mutex
	agentVoiceControllers  map[string]*agentVoiceLease
	idempotency            *intsessions.IdempotencyCache // replay-safe session creation
	capabilities           *capabilities.Registry
	agentUpdates           agentUpdateCache
	agentUpdateActions     agentUpdateActions
	agentLifecycle         localHarnessLifecycle
	agentUsageURL          string
	codingBackupOperations sync.Mutex
	codingBackupMu         sync.Mutex
	codingBackups          map[string]*codingBackupGrant
	workspace              intworkspace.Store
	groupTemplates         intgrouptemplates.Store
	handoffRules           inthandoffrules.Store
	snippets               intsnippets.Store
	hookAuthToken          string
	credentialClient       credentialclient.Client
	integrationHubURL      string
	subscriptionResolver   *credentialclient.ConsumerSessionResolver
	entitlements           *entitlementclient.Client
	codexTailer            *CodexTailer
	sharedCodexClaims      sync.Map // rollout path -> in-flight recovery
	claudeTailer           *ClaudeTailer
	grokTailer             *GrokTailer
	opencodeWatcher        *OpenCodeWatcherGroup
	nativeArchiveEngine    *tailer.Engine
	agentCheckpointStore   AgentTranscriptCheckpointStore
	// usageModeQuota overrides the quota reading used to resolve a reset time (tests).
	usageModeQuota func(context.Context, string) (capsH.AgentUsageResult, error)
	// compaction compacts idle sessions and watches context size (context_compaction.go).
	compaction     *compactionManager
	compactionOnce sync.Once

	// Audio ports — all backed by audio-tools in production.
	speechProcessor audioports.SpeechTextProcessor
	sttPort         audioports.SpeechToText
	ttsPort         audioports.TextToSpeech
	summarizer      audioports.Summarizer
	// summaryPreparation owns the short-lived, demand-bound speech preview.
	summaryPreparation speechSummaryPreparation

	// Admin / runtime ports backing the audio_admin + audio_runtime
	// handlers that web-console exposes to its own UI. All same-origin
	// from the UI; these ports delegate to audio-tools.
	streamConfigAdmin    audioports.StreamConfigAdmin
	wakeWordAdmin        audioports.WakeWordAdmin
	speakerAdmin         audioports.SpeakerAdmin
	ttsConfigAdmin       audioports.TTSConfigAdmin
	summarizeConfigAdmin audioports.SummarizeConfigAdmin
	playbackRecorder     audioports.PlaybackEventRecorder

	// audioToolsResolver is the live audio-tools URL resolver, kept on
	// the server so consumers can re-query it (e.g. health probes).
	audioToolsResolver audiotoolsint.URLResolver

	// Hook routing diagnostics + auto-config (web-console-internal).
	ttsHookConfigState    hookConfigState
	summarizeAutoPolicyMu sync.RWMutex
	summarizeAutoPolicy   SummarizeAutoPolicy

	conversations *ConversationStore

	// File-preview subsystem: a transport-neutral resolver + an opaque,
	// session-bound, expiring preview-id store the REST blob route serves
	// bytes against. See internal/filepreview and api/file_preview_handlers.go.
	filePreviewResolver *filepreview.Resolver
	filePreviews        *filepreview.Store

	ttsStatusMu     sync.RWMutex
	lastTTSRouting  *ConversationAppendResult
	lastTTSAt       time.Time
	lastTTSBySource map[string]conversationAppendSnapshot
	lastTTSAck      *TTSClientAck
	lastTTSAckAt    time.Time
	lastTTSAckBySrc map[string]ttsAckSnapshot
	lastTTSPlayback *TTSPlaybackEvent
	lastTTSPlayAt   time.Time
	systemContext   *intai.SystemContext
	// nextWSGen is a monotonically increasing generation counter; each
	// new terminal WebSocket connection gets a fresh Gen that is echoed
	// to the client in session_ready. Clients use it as the wsGen write
	// barrier on cumulative-offset stdin reconciliation.
	nextWSGen           atomic.Int64
	remoteTargetCatalog func() []targetConnection
	// resolveConsoleURL turns another scenario's slug into a link this browser
	// can open, against the origin the request arrived on. Nil means the seam
	// was never wired, and every cross-scenario link is then withheld rather
	// than guessed — which is why unit tests that build a bare Server see no
	// link and fork no CLI.
	resolveConsoleURL func(ctx context.Context, scenarioSlug, requestHost string) (string, error)
	monetization      *monetization.Gate
	// sessionNotifier raises generic *.notification.v1 events when a session
	// needs the operator or finishes a turn (api/session_notifications.go).
	sessionNotifier *sessionNotifier
}

// getSummarizeAutoPolicy returns the cached auto-summarize policy. The
// canonical config lives in audio-tools; web-console caches the subset the
// auto path needs (enabled + char threshold + level + timeout) so the
// router doesn't make a Connect call on every assistant event.
func (s *Server) getSummarizeAutoPolicy() SummarizeAutoPolicy {
	s.summarizeAutoPolicyMu.RLock()
	defer s.summarizeAutoPolicyMu.RUnlock()
	if s.summarizeAutoPolicy.CharThreshold == 0 && !s.summarizeAutoPolicy.Enabled {
		return defaultSummarizeAutoPolicy()
	}
	return s.summarizeAutoPolicy
}

// SetSummarizeAutoPolicy updates the cached policy. Production wiring polls
// audio-tools' GetSummarizeConfig on a slow schedule; tests inject directly.
func (s *Server) SetSummarizeAutoPolicy(p SummarizeAutoPolicy) {
	s.summarizeAutoPolicyMu.Lock()
	defer s.summarizeAutoPolicyMu.Unlock()
	s.summarizeAutoPolicy = p
}

type conversationAppendSnapshot struct {
	Result ConversationAppendResult
	At     time.Time
}

type ttsAckSnapshot struct {
	Result TTSClientAck
	At     time.Time
}

type TTSPlaybackEvent struct {
	Source    string `json:"source"`
	Stage     string `json:"stage"`
	Backend   string `json:"backend,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Message   string `json:"message,omitempty"`
}

// NewServer initializes database, session manager, and routes.
// It runs the schema initialization against the database and creates
// SQLite-backed stores for shortcuts and AI config.
func NewServer(db *database.RoutedDB) *Server {
	return newServer(db, "unverified")
}

func newServer(db *database.RoutedDB, boot string) *Server {
	ctx := context.Background()
	if err := initSchema(ctx, db.Primary()); err != nil {
		log.Fatalf("Schema initialization failed: %v", err)
	}

	// A leased test pool starts empty. Initializing it through the same
	// applier the primary uses means a test-mode request finds a fully
	// migrated schema instead of "no such table".
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		return initSchema(ctx, pool)
	})

	// Routed file roots are the storage leg of the same lease: session state,
	// uploads, and per-session agent homes resolve through RoutedRoots.Pick so
	// a test-mode request writes into the leased throwaway tree.
	roots := filerouting.New(scenarioPrimaryPaths())

	// Relocate any pre-runtime-home State-class artifacts (hook-token,
	// voice/TTS/wakeword configs) before anything reads them. Without this,
	// loadOrCreateHookToken silently mints a fresh canonical token whenever the
	// legacy XDG copy is still the only one on disk, breaking the X-Hook-Token
	// contract with claude-code hooks and zeroing the conversation_events
	// stream until .claude/settings.json is hand-edited. See
	// legacy_db_migration_test.go for the regression.
	migrateLegacyStateFiles()

	// Load the small Claude-hook routing preference triple (auto/backend/
	// startMuted). Voice/speed/summarize knobs live in audio-tools — fetched
	// lazily by the UI via the audio-integration module, not loaded here.
	hookCfgPath := resolveTTSHookConfigPath()
	hookCfg, err := loadTTSHookConfig(hookCfgPath)
	if err != nil {
		log.Printf("tts-hook-config: using defaults: %v", err)
		hookCfg = DefaultTTSHookConfig()
	}
	log.Printf("tts-hook-config: loaded: autoEnabled=%v backend=%s startMuted=%v",
		hookCfg.AutoEnabled, hookCfg.Backend, hookCfg.StartMuted)

	// Generate or load hook auth token for Claude Stop hook validation.
	hookToken := loadOrCreateHookToken(resolveHookTokenPath())

	eventLog := events.NewLogger(1000)
	metrics := metrics.New()
	sessions := newSessionManager()

	// Initialize backend registry and session metadata store
	backendRegistry := InitDefaultRegistry()
	// Session metadata is read on every conversation request (read
	// authorisation); its SELECTs share the read pool with the conversation
	// store, while its writes and transactions stay on the single writer.
	readWrite := dbx.ReadWrite{Writes: db, Reads: db.Reader()}
	sessionStore := sessionstore.NewSQL(readWrite)
	sessions.SetRegistry(backendRegistry)
	sessions.SetStore(sessionStore)
	sessions.SetMetrics(metrics)
	sessions.SetEvents(eventLog)
	continuityCatalog := internalContinuity.NewSQLCatalogStore(db)
	sessions.SetProcessExitObserver(func(ctx context.Context, sessionID string) error {
		activePaidCodingSessions.RemoveSession(sessionID)
		return continuityCatalog.UpdateLifecycleState(ctx, sessionID, internalContinuity.StateRecoverable)
	})
	sessions.SetProcessRecoveryObserver(func(ctx context.Context, sessionID string) error {
		return continuityCatalog.UpdateLifecycleState(ctx, sessionID, internalContinuity.StateLive)
	})

	// Reconcile process-local terminals before the listener can accept new ones.
	if err := interruptStandardAgents(context.Background(), readWrite); err != nil {
		log.Printf("recovery: failed to reconcile standard agent terminals: %v", err)
	}

	// Resolve "auto" default backend now that the registry knows tmux availability.
	if sessions.GetConfig().DefaultBackend == "auto" {
		resolved := backendRegistry.ResolveAuto()
		sessions.SetConfigField(func(cfg *config.Config) { cfg.DefaultBackend = string(resolved) })
		log.Printf("default-backend: resolved 'auto' -> %q", resolved)
	}

	// Recover surviving tmux sessions from previous run — ASYNCHRONOUSLY.
	// Reattaching many persisted tmux sessions can take minutes; doing it here
	// synchronously delayed the HTTP listener past the lifecycle health-check
	// timeout, so the scenario was killed as "unhealthy" even though every
	// session was about to come back. Recovery now runs in the background while
	// the server listens immediately; progress is published via
	// sessions.RecoveryProgress() and surfaced on Sessions.List so the UI shows
	// an honest "sessions still recovering" state. MarkRecoveryStarted is called
	// synchronously so a client that lists in the scheduling gap still sees it.
	// The reattach watchdog starts only after recovery completes, so the two do
	// not race to reattach the same session.
	sessions.MarkRecoveryStarted()
	go func() {
		report := sessions.Recover(context.Background(), sessionStore, backendRegistry)
		log.Printf("recovery: recovered=%d adopted=%d awaiting_recovery=%d orphaned_tmux=%d (awaiting_recovery rows preserved for explicit recovery via /api/v1/sessions/recoverable; orphaned_tmux are live sessions we could not adopt and left running)",
			report.Recovered, report.Adopted, report.AwaitingRecovery, report.OrphanedTmux)
		sessions.StartReattachWatchdog()
	}()

	integrationHubURL := strings.TrimSpace(os.Getenv("INTEGRATION_HUB_URL"))
	if integrationHubURL == "" {
		if resolved, resolveErr := discovery.ResolveScenarioURLDefault(context.Background(), "integration-hub"); resolveErr == nil {
			integrationHubURL = resolved
		}
	}
	srv := &Server{
		roots:             roots,
		integrationHubURL: integrationHubURL,
		db:                db,
		contentReceipts:   internalContinuity.NewContentReceiptCache(),
		router:            mux.NewRouter(),
		resolveConsoleURL: discovery.ResolveExternalURL,
		sessions:          sessions,
		hub:               NewConversationHub(),
		webSockets:        newWebSocketQuiescer(),
		sessionNotifier:   newSessionNotifier(),
		events:            eventLog,
		metrics:           metrics,
		backendRegistry:   backendRegistry,
		sessionStore:      sessionStore,
		aiChain:           intai.NewGatewayChain(),
		shortcuts:         NewSQLShortcutStore(db),
		aiConfig:          intai.NewSQLConfigStore(context.Background(), db),
		sweeper:           session.NewExpirationSweeper(sessions, eventLog, metrics),
		idempotency:       intsessions.NewIdempotencyCache(),
		workspace:         intworkspace.NewSQLStore(db),
		groupTemplates:    intgrouptemplates.NewSQLStore(db),
		handoffRules:      inthandoffrules.NewSQLStore(db),
		snippets:          intsnippets.NewSQLStore(db),
		hookAuthToken:     hookToken,
		ttsHookConfigState: hookConfigState{
			cfg:  hookCfg,
			path: hookCfgPath,
		},
		summarizeAutoPolicy:  defaultSummarizeAutoPolicy(),
		agentCheckpointStore: NewSQLAgentTranscriptCheckpointStore(db),
		conversations:        NewConversationStoreWithRepository(NewSQLConversationRepository(readWrite)),
		filePreviewResolver:  &filepreview.Resolver{ProjectRoot: config.ResolveWorkingDir()},
		filePreviews:         filepreview.NewStore(filepreview.DefaultTTL),
		lastTTSBySource:      make(map[string]conversationAppendSnapshot),
		lastTTSAckBySrc:      make(map[string]ttsAckSnapshot),
		speechProcessor:      audioports.PassthroughSpeechTextProcessor{},
	}
	if err := srv.reconcileOrphanedControlReceipts(context.Background()); err != nil {
		log.Printf("conversation control recovery: %v", err)
	}
	if prompts, ok := srv.conversations.repository.(mainThreadPromptLookup); ok {
		srv.conversations.launchPrompts = newSessionLaunchPrompts(sessionStore, prompts)
	}
	srv.sessionNotifier.label = srv.sessionNoticeLabel
	srv.managedCodex = newManagedCodexRegistry(sessionStore)
	srv.managedCodex.reviewOwner = newManagedReviewHTTPClient()
	srv.managedCodex.intents = &codexRecoveryIntents{db: db.Primary(), boot: boot}
	srv.managedCodex.setRegistrar(srv.registerManagedCodexOwner)
	srv.managedCodex.setEventSink(srv.captureManagedCodexEvent)
	srv.managedCodex.captureChanged = srv.captureChanged
	if pruner, ok := srv.conversations.repository.(conversationEventPruner); ok {
		srv.conversationRetention = newConversationRetentionSweeper(
			pruner,
			func() int { return srv.sessions.GetConfig().ConversationRetentionDays },
			func() int { return srv.sessions.GetConfig().ConversationMaxEventsPerSession },
			internalContinuity.NewSQLLedger(db),
		)
		srv.conversationRetention.maintain = newConsoleSQLiteMaintenance(db.Primary())
	}
	if authority, authorityErr := credentialauthority.Default(); authorityErr == nil {
		if credentials, clientErr := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority}); clientErr == nil {
			srv.credentialClient = credentials
			resolver := &credentialclient.ConsumerSessionResolver{Credentials: credentials, LPBSBaseURL: getEnvOrDefault("LPBS_URL", "http://localhost:15000")}
			srv.subscriptionResolver = resolver
			resolveToken := func(ctx context.Context, baseURL string) (string, error) {
				access, err := resolver.ResolveAt(ctx, baseURL)
				return access.AccessToken, err
			}
			srv.entitlements = entitlementclient.NewClient(resolver.LPBSBaseURL, resolveToken, &http.Client{Timeout: 15 * time.Second})
			if leaseStore, storeErr := newWebConsoleLeaseStore(); storeErr != nil {
				log.Printf("monetization lease cache unavailable: %v", storeErr)
			} else {
				srv.entitlements.SetStore(leaseStore)
			}
			srv.entitlements.SetIssuerKeyStore(monetization.NewCredentialIssuerKeyStore(credentials))
			srv.monetization = monetization.NewGateForApp(srv.entitlements, resolver, "business_suite", "web-console")
		}
	}
	if srv.credentialClient != nil {
		tokens := lpbsidentity.GatewayCreditInference.NewTokens("web-console", func(ctx context.Context) (string, error) {
			identity, err := credentialauthority.ParseIdentity(lpbsidentity.GatewayCreditInference.CredentialIdentity("web-console"))
			if err != nil {
				return "", err
			}
			return srv.credentialClient.Resolve(ctx, string(identity), "credential")
		})
		// Keep the credential read/exchange lazy and refreshable. Missing or
		// unissued service authority closes only the paid source at request time.
		srv.aiChain = intai.NewGatewayChain(tokens.Token)
	}
	// Every session (including those recovered before the server existed)
	// gets an activity detector that publishes session_activity on the hub.
	srv.agentTypes.server = srv
	claudeVersion := localClaudeVersion()
	srv.promptAnswering = newPromptAnswering(promptAnsweringSetting(os.Getenv(promptAnsweringEnv), filepath.Join(scenarioPrimaryPaths().DataDir, promptAnsweringFile)), claudeVersion)
	if srv.promptAnswering.harnesses["claude"] {
		// Read the version now, not under an activity detector lock later.
		go claudeVersion()
	}
	srv.sessions.SetActivityFactory(srv.newActivityDetector)
	srv.systemContext = intai.DiscoverSystemContext(intai.DefaultLookPath)
	log.Printf("system-context: os=%s/%s shell=%s tools-found=%d",
		srv.systemContext.OS, srv.systemContext.Arch,
		srv.systemContext.Shell, intai.CountFoundTools(srv.systemContext.Tools))
	srv.ai = intai.NewService(srv.aiChain, srv.aiConfig, srv.systemContext, srv.events, &srv.metrics.AIGenerations, &srv.metrics.AISuggestions)
	srv.ai.SetActivationEmitter(func(eventType string) {
		srv.emitActivationOnce(context.Background(), eventType)
	})
	if srv.credentialClient != nil {
		srv.ai.SetKeyResolver(intai.NewCredentialKeyResolver(srv.credentialClient))
	}

	ollamaURL := getEnvOrDefault("OLLAMA_URL", "http://localhost:11434")
	openrouterKey := os.Getenv("OPENROUTER_API_KEY")
	bridgeOwnerToken, bridgeReauthToken := resolveBridgeOwnerCredentials()
	// Bridge endpoint selection is a Web Console setting. An empty value is
	// passed through to nodereach for local slug discovery.
	bridgeURL := config.Load().BridgeURL
	if warning := bridgeURLSecurityWarning(bridgeURL); warning != "" {
		log.Printf("bridge endpoint warning: %s", warning)
	}

	// audio-tools powers voice (STT/TTS/wake-word/speaker) but NOT the core
	// terminal workspace. Resolve it lazily and wire the audioports.Remote*
	// adapters: web-console must not refuse to boot (log.Fatal) just because a
	// voice dependency is momentarily unavailable — e.g. audio-tools is still
	// starting, or temporarily failing its own build. With Required:false the
	// client resolves on demand, so voice features report unavailable via the
	// capabilities surface (and fall back to Web Speech / disabled in the UI)
	// and recover automatically once audio-tools is reachable, no restart
	// needed. The lifecycle still declares audio-tools a dependency and starts
	// it first in the normal case. AUDIO_TOOLS_URL pins an explicit URL for
	// dev/test override.
	var atResolver audiotoolsint.ContextURLResolver
	if explicit := strings.TrimSpace(os.Getenv("AUDIO_TOOLS_URL")); explicit != "" {
		atResolver = audiotoolsint.EnvResolver{EnvVar: "AUDIO_TOOLS_URL", Default: explicit}
	} else {
		atResolver = &audiotoolsint.CachedResolver{
			Inner: audiotoolsint.ScenarioResolver{Slug: "audio-tools"},
			TTL:   30 * time.Second,
		}
	}
	atClient, err := audiotoolsint.New(atResolver, audiotoolsint.Policy{
		Required:       false,
		PerCallTimeout: 150 * time.Second,
	})
	if err != nil {
		// Required:false never returns an error today (lazy resolution), but keep
		// this non-fatal so a future change can't silently reintroduce a
		// boot-blocking dependency on a voice add-on.
		log.Printf("audio-tools adoption: not reachable yet (%v); voice features degraded until it is up", err)
	}
	srv.audioToolsResolver = atResolver
	audioProviderHealth := func(ctx context.Context) (*healthstatusv1.GetProviderHealthResponse, error) {
		if atClient == nil {
			return nil, fmt.Errorf("audio-tools client is not initialized")
		}
		return atClient.ProviderHealth(ctx)
	}
	checkers := newCapabilityCheckers(ollamaURL, openrouterKey, bridgeURL, bridgeOwnerToken, bridgeReauthToken, audioCapabilityProbe{
		Health:     audioProviderHealth,
		ResolveURL: func(ctx context.Context, _ string) (string, error) { return atResolver.ResolveContext(ctx) },
	})
	srv.capabilities = capabilities.NewRegistry(capabilities.Known, checkers, 30*time.Second)
	srv.capabilities.SetLivenessCheckers(map[string]capabilities.Checker{
		"ollama": &capabilities.ResourceChecker{
			URL:    ollamaURL + "/api/tags",
			Client: &http.Client{Timeout: 5 * time.Second},
		},
		"openrouter": &capabilities.OpenRouterChecker{
			APIKey: openrouterKey,
		},
		"audio-tools": checkers["audio-tools"],
		"vrooli-bridge": &capabilities.BridgeChecker{
			BaseURL: bridgeURL, OwnerToken: bridgeOwnerToken, ReauthToken: bridgeReauthToken, Credentials: bridgeCredentialSource(bridgeOwnerToken),
			ResolveURL: resolveBridgeScenarioURL,
			Client:     &http.Client{Timeout: 3 * time.Second}, Probe: true,
		},
	})
	// Warm capability cache so the first /capabilities request returns instantly.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.capabilities.Resolve(ctx)
		log.Println("capabilities: initial check complete")
	}()

	audioCredentials := func(ctx context.Context) audiotoolsint.Credentials {
		creds := audiotoolsint.Credentials{BYOKProvider: "openrouter"}
		if srv.credentialClient != nil {
			if key, resolveErr := srv.credentialClient.Resolve(ctx, webConsoleOpenRouterIdentity, webConsoleOpenRouterField); resolveErr == nil {
				creds.BYOKKey = key
			}
		}
		if srv.subscriptionResolver != nil {
			if access, resolveErr := srv.subscriptionResolver.Resolve(ctx); resolveErr == nil {
				creds.LPBSToken = access.AccessToken
				if identity, identityErr := srv.subscriptionResolver.ResolveIdentityAt(ctx, srv.subscriptionResolver.LPBSBaseURL, access.AccessToken); identityErr == nil {
					creds.UserIdentity = identity
				}
			}
		}
		return creds
	}
	srv.sttPort = &audioports.RemoteSpeechToText{Client: atClient, Credentials: audioCredentials}
	srv.ttsPort = &audioports.RemoteTextToSpeech{Client: atClient, Credentials: audioCredentials}
	srv.speechProcessor = &audioports.RemoteSpeechTextProcessor{Client: atClient}
	srv.summarizer = &audioports.RemoteSummarizer{Client: atClient, Credentials: audioCredentials}
	srv.streamConfigAdmin = &audioports.RemoteStreamConfigAdmin{Client: atClient, Credentials: audioCredentials}
	srv.wakeWordAdmin = &audioports.RemoteWakeWordAdmin{Client: atClient, Credentials: audioCredentials}
	srv.speakerAdmin = &audioports.RemoteSpeakerAdmin{Client: atClient, Credentials: audioCredentials}
	srv.ttsConfigAdmin = &audioports.RemoteTTSConfigAdmin{Client: atClient, Credentials: audioCredentials}
	srv.summarizeConfigAdmin = &audioports.RemoteSummarizeConfigAdmin{Client: atClient, Credentials: audioCredentials}
	srv.playbackRecorder = &audioports.RemotePlaybackEventRecorder{Client: atClient, Credentials: audioCredentials}
	log.Printf("audio-tools adoption: STT/TTS/processor/summarize + admin/runtime ports wired to %s", atClient.BaseURL())

	srv.sweeper.Start()
	if srv.conversationRetention != nil {
		srv.conversationRetention.Start()
	}
	// Fan session lifecycle events (created/deleted/terminated) from the event
	// logger onto the SSE hub so externally created/destroyed sessions appear
	// and disappear in every connected browser's sidebar live.
	srv.startSessionLifecycleBridge()
	// sessions.StartReattachWatchdog() runs after async recovery completes (see
	// the recovery goroutine above) so the watchdog and recovery never race to
	// reattach the same session.
	if srv.managedCodex != nil {
		srv.managedCodex.startRecovery()
	}
	srv.setupRoutes()

	// Start Codex rollout tailer for auto-TTS.
	srv.codexTailer = NewCodexTailer(srv)
	srv.codexTailer.Start()
	log.Println("codex-tailer: started watching for per-session rollout files")

	// Claude hooks deliver promptly when healthy; this cursor-backed reader is
	// the durable fallback for resumed sessions and hook regressions.
	srv.claudeTailer = NewClaudeTailer(srv)
	srv.claudeTailer.Start()
	log.Println("claude-tailer: started watching Claude transcripts")

	// Start Grok transcript tailer (per-session GROK_HOME updates.jsonl).
	srv.grokTailer = NewGrokTailer(srv)
	srv.grokTailer.Start()
	log.Println("grok-tailer: started watching for per-session grok transcripts")

	// Start the OpenCode watcher: owns a loopback `opencode serve` instance,
	// subscribes to its event stream, and reconciles transcripts by directory.
	// Best-effort — a missing/unstartable opencode binary must not fail boot.
	srv.opencodeWatcher = NewOpenCodeWatcherGroup(srv)
	srv.opencodeWatcher.Start()
	log.Println("opencode-watcher: started")

	return srv
}

// StartNativeArchiveIndex backfills the explicitly supported native archives
// into Web Console's own store. It is called by the production entry point so
// constructing isolated Server instances in tests does not scan the operator's
// home directory.
func (srv *Server) StartNativeArchiveIndex() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Printf("native-archive-index: home unavailable: %v", err)
		return
	}
	archiveIndexer := NewNativeArchiveIndexer(srv.conversations, srv.agentCheckpointStore, log.Default())
	engine, err := archiveIndexer.NewLazyDiscoveredEngine(NativeArchiveRootsFromHome(home))
	if err != nil {
		log.Printf("native-archive-index: discovery failed: %v", err)
		return
	}
	srv.nativeArchiveEngine = engine
	engine.Start()
	log.Println("native-archive-index: started")
}

func newWebConsoleLeaseStore() (*entitlementclient.FileLeaseStore, error) {
	base := strings.TrimSpace(os.Getenv("APP_DATA_DIR"))
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user config directory: %w", err)
		}
		base = filepath.Join(base, "Vrooli", "Web Console")
	}
	return entitlementclient.NewFileLeaseStore(filepath.Join(base, "monetization", "leases"))
}

func bridgeURLSecurityWarning(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "Bridge URL is not a valid absolute URL"
	}
	if u.Scheme != "http" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || net.ParseIP(host).IsLoopback() {
		return ""
	}
	return "a non-loopback Bridge URL uses http; owner credentials and shell traffic are not encrypted (use https/wss)"
}

type audioCapabilityProbe struct {
	Health     func(context.Context) (*healthstatusv1.GetProviderHealthResponse, error)
	ResolveURL func(context.Context, string) (string, error)
}

// newCapabilityCheckers is the production checker map kept separate from
// server construction so tests can assert that every catalogue entry has a
// real status producer. The integrations panel must never silently fall back
// to a fixture or an unregistered capability.
func newCapabilityCheckers(ollamaURL, openrouterKey, bridgeURL, bridgeOwnerToken, bridgeReauthToken string, audioClient ...audioCapabilityProbe) map[string]capabilities.Checker {
	var audio audioCapabilityProbe
	if len(audioClient) > 0 {
		audio = audioClient[0]
	}
	var audioFeatures []string
	for _, definition := range capabilities.Known {
		if definition.ID == "audio-tools" {
			audioFeatures = definition.Features
			break
		}
	}
	checkers := map[string]capabilities.Checker{
		"ollama": &capabilities.OllamaChecker{
			BaseURL: ollamaURL,
			Client:  &http.Client{Timeout: 5 * time.Second},
		},
		"openrouter": &capabilities.OpenRouterChecker{
			APIKey: openrouterKey,
			Client: &http.Client{Timeout: 5 * time.Second},
		},
		// Connected scenarios. Each DependencyScenario entry in
		// capabilities.Known needs a checker so the integrations UI can
		// render real status. Scenario-to-scenario calls use their owned
		// API clients and api-core discovery; host capability checks may still
		// use the control-plane CLI where no scenario API exists.
		"audio-tools":                &capabilities.AudioToolsChecker{Scenario: capabilities.ScenarioChecker{Slug: "audio-tools", ResolveURL: audio.ResolveURL}, ProviderHealth: audio.Health, Features: audioFeatures, Timeout: time.Second},
		"session-backend-standard":   &capabilities.StaticChecker{Available: probeStandard},
		"session-backend-persistent": &capabilities.StaticChecker{Available: backend.CheckTmuxAvailable},
		"vrooli-bridge": &capabilities.BridgeChecker{
			BaseURL: bridgeURL, OwnerToken: bridgeOwnerToken, ReauthToken: bridgeReauthToken, Credentials: bridgeCredentialSource(bridgeOwnerToken),
			ResolveURL: resolveBridgeScenarioURL,
			Client:     &http.Client{Timeout: 3 * time.Second}, Probe: true,
		},
		"agent-manager":   &capabilities.ScenarioChecker{Slug: "agent-manager"},
		"ai-gateway":      &capabilities.ScenarioChecker{Slug: "ai-gateway"},
		"integration-hub": &capabilities.ScenarioChecker{Slug: "integration-hub", ActionKind: capabilities.ActionKindScenarioStart, ActionLabel: "Start Integration Hub", OperatorCommand: "vrooli scenario start integration-hub --json"},
		// notification-hub owns the operator's notification preferences and the
		// approvals inbox the shared operator-decision rail surfaces. The approvals
		// inbox makes it a hard runtime dependency, so it needs a live reachability
		// checker like any other declared scenario — discovery-probed, same as
		// integration-hub.
		"notification-hub": &capabilities.ScenarioChecker{Slug: "notification-hub"},
	}
	for _, definition := range capabilityprobe.AITools {
		checkers[definition.ID] = capabilities.HostCapabilityChecker{Definition: definition}
	}
	return checkers
}

// Handler returns the router wrapped with CORS, security, and panic-recovery
// middleware.
// CORS accepts both localhost and 127.0.0.1 on the UI port so that desktop
// bundles (where the UI and API run on separate ports) work without a proxy.
func (s *Server) Handler() http.Handler {
	uiPort := getEnvOrDefault("UI_PORT", "36233")
	allowedOrigins := []string{
		fmt.Sprintf("http://localhost:%s", uiPort),
		fmt.Sprintf("http://127.0.0.1:%s", uiPort),
	}
	cors := handlers.CORS(
		handlers.AllowedOrigins(allowedOrigins),
		handlers.AllowedMethods([]string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}),
		handlers.AllowedHeaders([]string{"Content-Type", "X-Request-ID"}),
	)
	// Dev-only routed-isolation control plane: workflow-health calls
	// InstallTestPool/Heartbeat/Clear here before running a mutating BAS case,
	// which is what lets those cases run without touching the operator's real
	// database or storage roots. It mounts on the root mux because gorilla's
	// Handle returns *mux.Route and so does not satisfy devrouting.Mux.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(operationCapturingServeMux{mux: rootMux}, s.db, s.roots)
	rootMux.Handle("/", webConsoleUIAvailabilityFallback(s.router))

	// Request identity and completion logging wrap the root mux so unmatched
	// routes and root-mounted control endpoints receive the same diagnostics.
	// TestModeMiddleware marks isolated requests for RoutedDB and RoutedRoots;
	// in production mode it is a no-op pass-through.
	return requestIDMiddleware(loggingMiddleware(apiRecoveryMiddleware(securityHeadersMiddleware(cors(apihttp.TestModeMiddleware(rootMux))))))
}

func apiRecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				cause := fmt.Errorf("handler panic (%T): %v\n%s", recovered, recovered, debug.Stack())
				if observed, ok := w.(*observedResponseWriter); ok && observed.status != 0 {
					logRequestCatalogFailure(r, "api.panic", "internal_error", observed.status, false, cause)
					return
				}
				errorcontract.WriteRequestFailure(w, r, "api.panic", "internal_error", "The request could not be completed", false, nil, cause)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// securityHeadersMiddleware stamps the baseline browser protections on every
// response, including health and error responses produced outside a route
// handler. HSTS is emitted only for HTTPS (or a TLS-terminating proxy that
// forwards the original scheme) so local HTTP development is not pinned to an
// unavailable HTTPS endpoint.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-XSS-Protection", "0")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// SetSpeechToText substitutes the SpeechToText port. Tests use this to inject
// fakes; production wires the audioports.RemoteSpeechToText backed by
// audio-tools in NewServer.
func (s *Server) SetSpeechToText(p audioports.SpeechToText) {
	s.sttPort = p
}

// SetTextToSpeech substitutes the TextToSpeech port. Tests use this to inject
// fakes; production wires the audioports.RemoteTextToSpeech backed by
// audio-tools in NewServer.
func (s *Server) SetTextToSpeech(p audioports.TextToSpeech) {
	s.ttsPort = p
}

type contextKey string

// httpWriteTimeout bounds every response this server writes.
//
// It is exported within the package rather than inlined at the listener
// because at least one handler has to fit inside it: a governed capability
// install relays a command to another machine and then waits for that machine
// to confirm the result, and a budget larger than this timeout would simply
// have the response cut off mid-flight with nothing to show for the wait.
// See capabilityInstallBudget, which is asserted to be smaller.
const httpWriteTimeout = 150 * time.Second

const requestIDKey contextKey = "request_id"

// requestIDMiddleware generates a short request ID and stores it in context.
// The ID is returned in the X-Request-ID response header so clients and logs
// can correlate errors to the same request.
func requestIDMiddleware(next http.Handler) http.Handler {
	var counter uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if !validRequestID(id) {
			id = fmt.Sprintf("req-%d-%d", time.Now().UnixMilli()%(100*1000), atomic.AddUint64(&counter, 1))
		}
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		w.Header().Set("X-Request-ID", id)
		// Carry the server-assigned ID into Connect request metadata as well as
		// the response so domain failure logs can name the same reference.
		r.Header.Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func validRequestID(value string) bool {
	if len(value) == 0 || len(value) > 80 || !isASCIIAlphaNumeric(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		b := value[i]
		if !isASCIIAlphaNumeric(b) && b != '.' && b != '_' && b != '-' {
			return false
		}
	}
	return true
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

// getRequestID returns the request ID from context, or "" if not set.
func getRequestID(r *http.Request) string {
	if id, ok := r.Context().Value(requestIDKey).(string); ok {
		return id
	}
	return ""
}

// loggingMiddleware prints structured request logs including request ID.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		observed := &observedResponseWriter{ResponseWriter: w, requestID: getRequestID(r)}
		ctx := context.WithValue(r.Context(), responseObservationKey{}, observed)
		next.ServeHTTP(observed, r.WithContext(ctx))
		reqID := getRequestID(r)
		status := observed.status
		if status == 0 {
			status = http.StatusOK
		}
		code := observed.Header().Get("X-Web-Console-Error-Code")
		category := observed.Header().Get("X-Web-Console-Error-Category")
		retry := observed.Header().Get("X-Web-Console-Retry")
		log.Printf("request_complete method=%q path=%q status=%d duration_ms=%d request_id=%q error_code=%q category=%q retry=%q", r.Method, r.URL.Path, status, time.Since(start).Milliseconds(), reqID, code, category, retry)
	})
}

// observedResponseWriter adds outcome capture without hiding the streaming
// interfaces used by SSE and WebSocket routes.
type observedResponseWriter struct {
	http.ResponseWriter
	status                     int
	requestID                  string
	operation                  string
	logged                     bool
	responseWriteFailureLogged bool
}

func (w *observedResponseWriter) MarkFailureLogged() { w.logged = true }

func (w *observedResponseWriter) ReportAPIResponseWriteFailure(failure apihttp.APIResponseWriteFailure) bool {
	if w.responseWriteFailureLogged {
		return true
	}
	if failure.Operation == "" {
		failure.Operation = w.operation
		if failure.Operation == "" {
			failure.Operation = "http.unclassified"
		}
	}
	if failure.RequestID == "" {
		failure.RequestID = w.requestID
	}
	if failure.Status == 0 {
		failure.Status = w.status
	}
	apihttp.LogAPIResponseWriteFailure(log.Default(), failure)
	w.responseWriteFailureLogged = true
	return true
}

type responseObservationKey struct{}

// captureRouteOperation runs inside the matched mux route, so legacy HTTP
// failures can be logged under a stable path template without resource IDs.
func captureRouteOperation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if observed, ok := r.Context().Value(responseObservationKey{}).(*observedResponseWriter); ok {
			observed.operation = requestCatalogOperation(r)
		}
		next.ServeHTTP(w, r)
	})
}

// operationCapturingServeMux gives root-mounted control services a stable
// operation label. These handlers bypass Gorilla's route middleware, so
// without this adapter their failures fall through to http.unclassified.
type operationCapturingServeMux struct {
	mux *http.ServeMux
}

func (m operationCapturingServeMux) Handle(pattern string, handler http.Handler) {
	m.mux.Handle(pattern, captureServeMuxOperation(pattern, handler))
}

func captureServeMuxOperation(pattern string, next http.Handler) http.Handler {
	operation := "root." + strings.ToLower(strings.Trim(strings.ReplaceAll(pattern, "/", "."), "."))
	if operation == "root." {
		operation = "root.handler"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if observed, ok := r.Context().Value(responseObservationKey{}).(*observedResponseWriter); ok {
			observed.operation = operation
		}
		next.ServeHTTP(w, r)
	})
}

func (w *observedResponseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	failureLogged := w.logged || w.Header().Get(errorcontract.FailureLoggedHeader) == "true"
	w.Header().Del(errorcontract.FailureLoggedHeader)
	if status >= http.StatusBadRequest {
		code := w.Header().Get("X-Web-Console-Error-Code")
		definition, known := errorcontract.Lookup(code)
		if !known {
			code = errorcontract.FallbackCodeForHTTPStatus(status)
			definition, _ = errorcontract.Lookup(code)
		}
		// Keep middleware-generated failures on the same catalog-backed header
		// path as explicit REST failures (including no-store).
		errorcontract.SetFailureHeaders(w, code, definition, w.Header().Get("X-Web-Console-Retry") == "true")
		if !failureLogged {
			operation := w.operation
			if operation == "" {
				operation = "http.unclassified"
			}
			errorcontract.LogFailure(w, nil, apihttp.APIFailure{
				Operation: operation, RequestID: w.requestID, Code: code,
				Retry:          w.Header().Get("X-Web-Console-Retry") == "true",
				ResponseStatus: status, Transport: apihttp.FailureTransportHTTP,
			})
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *observedResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		apihttp.ReportAPIResponseWriteFailure(log.Default(), w, apihttp.APIResponseWriteFailure{
			Status: w.status, Cause: err,
		})
	}
	return n, err
}

func (w *observedResponseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *observedResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("underlying response writer does not support hijacking")
	}
	conn, rw, err := hijacker.Hijack()
	if err == nil && w.status == 0 {
		w.status = http.StatusSwitchingProtocols
	}
	return conn, rw, err
}

func (w *observedResponseWriter) Push(target string, opts *http.PushOptions) error {
	if pusher, ok := w.ResponseWriter.(http.Pusher); ok {
		return pusher.Push(target, opts)
	}
	return http.ErrNotSupported
}

func (w *observedResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// getEnvOrDefault returns the value of the named environment variable, or
// fallback if the variable is empty or unset.
func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// resolveSQLiteDSN builds the writer's SQLite DSN with performance pragmas.
func resolveSQLiteDSN() string {
	writer, err := storage.SQLiteDSNAt(resolveSQLitePath(), storage.SQLiteTuning{})
	if err != nil {
		log.Fatalf("build SQLite writer DSN: %v", err)
	}
	return writer
}

// resolveSQLitePath resolves the database file via api-core/storage for
// cross-platform portability, after any legacy-location migration.
func resolveSQLitePath() string {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		log.Fatalf("storage resolver: %v", err)
	}

	scenarioNamespace, err := storage.ScenarioNamespace("web-console")
	if err != nil {
		log.Fatalf("resolve scenario storage namespace: %v", err)
	}
	opts := storage.Options{ScenarioID: scenarioNamespace}
	if _, err := storage.EnsureClassDir(resolver, opts, storage.ClassData, 0); err != nil {
		log.Fatalf("ensure data dir: %v", err)
	}

	dbPath, err := resolver.Path(opts, storage.ClassData, "web-console.db")
	if err != nil {
		log.Fatalf("resolve db path: %v", err)
	}

	// Legacy migration is a live-instance compatibility operation. Copying the
	// live database into a shadow/variant would defeat the namespace boundary
	// and expose operator sessions to isolated validation.
	if scenarioNamespace == "web-console" {
		legacymigrate.MigrateDatabase(dbPath)
	}

	log.Printf("SQLite database: %s", dbPath)
	return dbPath
}

// migrateLegacyStateFiles adapts the application storage resolver to the
// standalone legacy-migration package and runs before any state file is read.
func migrateLegacyStateFiles() {
	// Legacy files belong to live, just like the legacy database above. A
	// fresh variant must mint its own token and defaults rather than import
	// the operator's credentials and audio preferences.
	namespace, err := storage.ScenarioNamespace("web-console")
	if err != nil || namespace != "web-console" {
		return
	}
	legacymigrate.MigrateStateFiles(func(name string) string {
		return mustResolveScenarioStoragePath(storage.ClassState, name)
	}, legacymigrate.DefaultStateFiles)
}

func resolveHookTokenPath() string {
	return mustResolveScenarioStoragePath(storage.ClassState, "hook-token.txt")
}

func resolveClaudeProjectSettingsPath() string {
	if explicit := os.Getenv("CLAUDE_PROJECT_SETTINGS"); explicit != "" {
		return explicit
	}
	exe, err := os.Executable()
	if err == nil {
		candidate := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", "..", "..", ".claude", "settings.json"))
		if _, statErr := os.Stat(candidate); statErr == nil || !os.IsNotExist(statErr) {
			return candidate
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		candidate := filepath.Join(cwd, ".claude", "settings.json")
		if _, statErr := os.Stat(candidate); statErr == nil || !os.IsNotExist(statErr) {
			return candidate
		}
	}
	return filepath.Join(".claude", "settings.json")
}

func (s *Server) expectedClaudeHookURL() string {
	apiPort := strings.TrimSpace(os.Getenv("API_PORT"))
	if apiPort == "" {
		return ""
	}
	return fmt.Sprintf("http://localhost:%s/api/v1/hooks/stop", apiPort)
}

func (s *Server) getClaudeHookStatus() (bool, string, string, string) {
	return s.checkClaudeHooks(false)
}

// Session identification needs only Stop. A broken notification route
// affects activity reporting, but cannot prevent transcript discovery.
func (s *Server) checkClaudeHooks(stopOnly bool) (bool, string, string, string) {
	settingsPath := resolveClaudeProjectSettingsPath()
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, "hook_missing_file", "Claude project settings file does not exist; the Stop hook has not been registered", settingsPath
		}
		return false, "hook_read_failed", "Claude project settings could not be read", settingsPath
	}

	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				ID      string            `json:"_id"`
				Type    string            `json:"type"`
				URL     string            `json:"url"`
				Command string            `json:"command"`
				Timeout int               `json:"timeout"`
				Headers map[string]string `json:"headers"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, "hook_invalid_json", "Claude project settings file is not valid JSON", settingsPath
	}

	// Keep the three delivery paths in sync with cli/domains/hooks/register.go.
	base := strings.TrimSuffix(s.expectedClaudeHookURL(), "/stop")
	for _, required := range []struct{ event, id, route string }{
		{"Stop", "web-console-tts", "stop"},
		{"UserPromptSubmit", "web-console-prompt", "prompt-submit"},
		{"Notification", "web-console-activity", "notification"},
	} {
		if stopOnly && required.event != "Stop" {
			continue
		}
		label := "Claude " + required.event + " hook"
		found := false
		for _, group := range doc.Hooks[required.event] {
			for _, hook := range group.Hooks {
				if hook.ID != required.id {
					continue
				}
				found = true
				url, token := hook.URL, hook.Headers["X-Hook-Token"]
				switch hook.Type {
				case "http":
				case "command":
					if missing, _ := claudeHookCommandTargetMissing(hook.Command); missing {
						// Never reflect settings text (including credentials) in status.
						return false, "hook_unrunnable", label + " cannot run. Check the Web Console executable and hook script.", settingsPath
					}
					args := splitShellTokens(hook.Command)
					if len(args) != 9 || !strings.EqualFold(strings.TrimSuffix(filepath.Base(args[0]), ".exe"), "web-console") ||
						args[1] != "hooks" || args[2] != "dispatch" || args[3] != "--event" || args[4] != required.event ||
						args[5] != "--url" || args[7] != "--token" {
						return false, "hook_stale", label + " uses an unexpected command", settingsPath
					}
					url, token = args[6], args[8]
				default:
					return false, "hook_stale", label + " uses an unsupported hook type", settingsPath
				}
				if url == "" || (base != "" && url != base+"/"+required.route) {
					return false, "hook_stale", label + " points to a different API URL", settingsPath
				}
				if token == "" || token != s.hookAuthToken {
					return false, "hook_stale", label + " has an outdated authentication token", settingsPath
				}
			}
		}
		if !found {
			code := "hook_stale"
			if required.event == "Stop" {
				code = "hook_missing"
			}
			return false, code, label + " is missing from project settings", settingsPath
		}
	}
	if stopOnly {
		return true, "hook_registered", "Claude Stop hook is registered", settingsPath
	}
	return true, "hook_registered", "Claude message and activity hooks are registered", settingsPath
}

// claudeHookCommandTargetMissing reports whether a registered hook command
// names something that cannot be executed, and why.
//
// String-matching a hook command proves only that the settings file says the
// right thing. It does not prove the hook works, and the difference is not
// academic: a registered command pointing at a deleted script fails on every
// single turn while reporting itself healthy. This check closes that gap.
//
// Interpreter invocations are unwrapped one level, because that is the form
// that hides the failure — `bash /path/to/hook.sh` resolves fine on the
// strength of `bash` alone while the script it runs is long gone.
func claudeHookCommandTargetMissing(command string) (bool, string) {
	tokens := splitShellTokens(command)
	if len(tokens) == 0 {
		return true, "the command is empty"
	}
	if missing, reason := executableTargetMissing(tokens[0]); missing {
		return true, reason
	}
	if isShellInterpreter(tokens[0]) {
		for _, script := range tokens[1:] {
			if strings.HasPrefix(script, "-") {
				continue
			}
			info, err := os.Stat(script)
			if err != nil || !info.Mode().IsRegular() {
				return true, "the hook script is unavailable"
			}
			return false, ""
		}
		return true, "the shell command has no script"
	}
	return false, ""
}

// executableTargetMissing resolves one command word the way a shell would.
func executableTargetMissing(word string) (bool, string) {
	if word == "" {
		return true, "the command is empty"
	}
	if _, err := exec.LookPath(word); err != nil {
		return true, "the hook executable is unavailable"
	}
	return false, ""
}

func isShellInterpreter(word string) bool {
	switch filepath.Base(word) {
	case "sh", "bash", "zsh", "dash", "ksh":
		return true
	}
	return false
}

// splitShellTokens splits a command on whitespace while honoring the single and
// double quoting that hook registration emits around paths and tokens. It is
// intentionally not a full shell parser: it only needs to recover the words a
// registered hook command is built from.
func splitShellTokens(command string) []string {
	var tokens []string
	var current strings.Builder
	var quote rune
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, r := range command {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			current.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func (s *Server) recordLastTTSRouting(result ConversationAppendResult) {
	s.ttsStatusMu.Lock()
	defer s.ttsStatusMu.Unlock()
	if s.lastTTSBySource == nil {
		s.lastTTSBySource = make(map[string]conversationAppendSnapshot)
	}
	cp := result
	s.lastTTSRouting = &cp
	s.lastTTSAt = time.Now()
	s.lastTTSBySource[result.Source] = conversationAppendSnapshot{
		Result: cp,
		At:     s.lastTTSAt,
	}
	log.Printf("conversation-event: source=%s code=%s appended=%v session=%s event=%s reason=%s",
		result.Source, result.Code, result.Appended, sanitizeID(result.SessionID), sanitizeID(result.EventID), result.Reason)
}

func (s *Server) getLastTTSRouting() (*ConversationAppendResult, time.Time) {
	s.ttsStatusMu.RLock()
	defer s.ttsStatusMu.RUnlock()
	if s.lastTTSRouting == nil {
		return nil, time.Time{}
	}
	cp := *s.lastTTSRouting
	return &cp, s.lastTTSAt
}

func (s *Server) getLastTTSRoutingBySource(source string) (*ConversationAppendResult, time.Time) {
	s.ttsStatusMu.RLock()
	defer s.ttsStatusMu.RUnlock()
	snapshot, ok := s.lastTTSBySource[source]
	if !ok {
		return nil, time.Time{}
	}
	cp := snapshot.Result
	return &cp, snapshot.At
}

func (s *Server) recordTTSAck(event TTSClientAck) {
	s.ttsStatusMu.Lock()
	defer s.ttsStatusMu.Unlock()
	if s.lastTTSAckBySrc == nil {
		s.lastTTSAckBySrc = make(map[string]ttsAckSnapshot)
	}
	cp := event
	s.lastTTSAck = &cp
	s.lastTTSAckAt = time.Now()
	s.lastTTSAckBySrc[event.Source] = ttsAckSnapshot{
		Result: cp,
		At:     s.lastTTSAckAt,
	}
	if s.conversations != nil {
		if err := s.conversations.RecordPlaybackStage(context.Background(), event.SessionID, event.EventID, event.Stage); err != nil {
			log.Printf("conversation playback: failed to persist stage session=%s event=%s stage=%s: %v", sanitizeID(event.SessionID), sanitizeID(event.EventID), event.Stage, err)
		}
	}
	log.Printf("tts-ack: source=%s stage=%s backend=%s session=%s event=%s message=%s",
		event.Source, event.Stage, event.Backend, sanitizeID(event.SessionID), sanitizeID(event.EventID), strings.TrimSpace(event.Message))
}

func (s *Server) getLastTTSAck() (*TTSClientAck, time.Time) {
	s.ttsStatusMu.RLock()
	defer s.ttsStatusMu.RUnlock()
	if s.lastTTSAck == nil {
		return nil, time.Time{}
	}
	cp := *s.lastTTSAck
	return &cp, s.lastTTSAckAt
}

func (s *Server) getLastTTSAckBySource(source string) (*TTSClientAck, time.Time) {
	s.ttsStatusMu.RLock()
	defer s.ttsStatusMu.RUnlock()
	snapshot, ok := s.lastTTSAckBySrc[source]
	if !ok {
		return nil, time.Time{}
	}
	cp := snapshot.Result
	return &cp, snapshot.At
}

func (s *Server) recordTTSPlaybackEvent(event TTSPlaybackEvent) {
	s.ttsStatusMu.Lock()
	defer s.ttsStatusMu.Unlock()
	cp := event
	s.lastTTSPlayback = &cp
	s.lastTTSPlayAt = time.Now()
	log.Printf("tts-playback: source=%s stage=%s backend=%s session=%s message=%s",
		event.Source, event.Stage, event.Backend, sanitizeID(event.SessionID), strings.TrimSpace(event.Message))
}

func (s *Server) getLastTTSPlaybackEvent() (*TTSPlaybackEvent, time.Time) {
	s.ttsStatusMu.RLock()
	defer s.ttsStatusMu.RUnlock()
	if s.lastTTSPlayback == nil {
		return nil, time.Time{}
	}
	cp := *s.lastTTSPlayback
	return &cp, s.lastTTSPlayAt
}

// loadOrCreateHookToken reads a hook auth token from file, or generates a new
// one if the file doesn't exist. The token is 32 random bytes encoded as hex.
func loadOrCreateHookToken(path string) string {
	data, err := os.ReadFile(path)
	if err == nil {
		token := strings.TrimSpace(string(data))
		if token != "" {
			return token
		}
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("hook-token: failed to generate random token: %v", err)
	}
	token := hex.EncodeToString(b)

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("hook-token: failed to create directory: %v", err)
		return token
	}
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		log.Printf("hook-token: failed to persist token: %v", err)
	}
	return token
}

func main() {
	eventpublishing.Register()
	if preflight.Run(preflight.Config{
		ScenarioName: "web-console",
	}) {
		return
	}

	db, err := openConsoleDatabase(context.Background(), resolveSQLitePath())
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	// Clear web-console identity and agent markers a long-lived tmux server
	// inherited, before any pane is created or recovered.
	reconcileTmuxGlobalEnvironment()
	boot, err := currentBootID()
	if err != nil {
		log.Fatalf("read kernel boot ID: %v", err)
	}
	srv := newServer(db, boot)
	srv.StartNativeArchiveIndex()
	srv.StartConversationClassificationBackfill()
	stopContinuityPublisher := srv.startContinuityPublisher()

	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	hooks := lifecycle.Hooks{
		Snapshot: srv.maintenanceInventory,
		Quiesce: func(context.Context) error {
			srv.hub.CloseSubscribers()
			srv.webSockets.CloseAll()
			srv.privateBrowsers.setQuiesced(true)
			return nil
		},
		Resume: func(context.Context) error {
			srv.hub.OpenSubscribers()
			srv.webSockets.Open()
			srv.privateBrowsers.setQuiesced(false)
			return nil
		},
	}
	handler := srv.Handler()
	stopHost := func(context.Context) error { return nil }
	var host *hostMaintenance
	if instance := hostMaintenanceInstance(runtime.GOOS, os.Getenv); instance != "" {
		hostDB := dbx.ReadWrite{Writes: db.Primary(), Reads: db.Reader()}
		host, err = newHostMaintenance(context.Background(), hostDB, boot, instance, hooks)
		if err != nil {
			log.Fatalf("restore host maintenance: %v", err)
		}
		handler = host.Mount(handler)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := lifecycle.ServeHostLifecycle(ctx, "web-console", host); err != nil {
				log.Printf("host maintenance listener: %v", err)
			}
		}()
		stopHost = func(ctx context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	if err := server.Run(server.Config{
		Authentication:                pointerToManagedAuthentication(authConfig),
		Handler:                       handler,
		WriteTimeout:                  httpWriteTimeout,
		LifecycleHooks:                hooks,
		LifecycleConfiguredExternally: host != nil,
		Cleanup: func(ctx context.Context) error {
			hostErr := stopHost(ctx)
			srv.webSockets.CloseAll()
			srv.privateBrowsers.setQuiesced(true)
			codexErr := srv.managedCodex.Shutdown(ctx)
			stopContinuityPublisher()
			srv.sweeper.Stop()
			if srv.conversationRetention != nil {
				srv.conversationRetention.Stop()
			}
			srv.sessions.StopReattachWatchdog()
			if srv.codexTailer != nil {
				srv.codexTailer.Stop()
			}
			if srv.claudeTailer != nil {
				srv.claudeTailer.Stop()
			}
			if srv.grokTailer != nil {
				srv.grokTailer.Stop()
			}
			if srv.opencodeWatcher != nil {
				srv.opencodeWatcher.Stop()
			}
			if srv.nativeArchiveEngine != nil {
				srv.nativeArchiveEngine.Stop()
			}
			// Graceful session shutdown: detach from tmux sessions (preserving
			// them for recovery) and kill standard sessions.
			srv.sessions.Shutdown()
			activePaidCodingSessions.Clear()
			return errors.Join(hostErr, codexErr, db.Close())
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

// pointerToManagedAuthentication composes Web Console's verified callers: the
// operator's Cloudflare Access login, and scenario-authenticator tokens issued
// for the web-console resource audience. The latter carries Agent Manager's
// operator-issued service principal, which Web Console pins as the stable
// session creator. Personal-local desktop bundles also verify their runtime-owned
// renderer session token. Unverified callers still receive no principal.
func pointerToManagedAuthentication(config authn.Config) *authn.Config {
	config = config.WithScenarioAuthenticator("web-console").WithManagedCloudflare("web-console")
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		runtime, err := cliutil.ReadDesktopRuntimeConfig()
		if err == nil && runtime.AuthenticationMode == "personal_local" {
			config.Providers = append(config.Providers, authn.NewPersonalLocalProviderWithTokenFile(runtime.TokenFile))
		}
	}
	return &config
}
