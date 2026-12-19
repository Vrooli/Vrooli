package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	aiH "web-console/handlers/ai"
	audioAdminH "web-console/handlers/audio_admin"
	audioRuntimeH "web-console/handlers/audio_runtime"
	capabilitiesH "web-console/handlers/capabilities"
	continuityH "web-console/handlers/continuity"
	conversationH "web-console/handlers/conversation"
	eventsH "web-console/handlers/events"
	filePreviewH "web-console/handlers/file_preview"
	groupTemplatesH "web-console/handlers/grouptemplates"
	handoffRulesH "web-console/handlers/handoffrules"
	hooksH "web-console/handlers/hooks"
	metricsH "web-console/handlers/metrics"
	modelselectionH "web-console/handlers/modelselection"
	sessionsH "web-console/handlers/sessions"
	settingsH "web-console/handlers/settings"
	shortcutsH "web-console/handlers/shortcuts"
	snippetsH "web-console/handlers/snippets"
	terminalH "web-console/handlers/terminal"
	workspaceH "web-console/handlers/workspace"
	"web-console/internal/buildidentity"
	internalContinuity "web-console/internal/continuity"
	"web-console/internal/dbx"
	"web-console/internal/workspaceactor"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/cli-core/cliutil"
	capreg "github.com/vrooli/vrooli/packages/capability-registry-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

// setupRoutes is the transport assembly point for the API. Domain handlers
// own their request semantics; this file owns only mounting and the small set
// of deliberate REST exceptions (WebSocket, SSE, uploads, and blob streaming).
func (s *Server) setupRoutes() *sessionsH.Adapter {
	s.router.Use(captureRouteOperation)
	s.router.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeRequestCatalogError(w, r, "api.route.not_found", "endpoint_not_found", "The requested endpoint was not found")
	})
	s.router.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeRequestCatalogError(w, r, "api.route.method_not_allowed", "method_not_allowed", "The request method is not supported for this endpoint")
	})
	// Keep the same shared paid-surface bearer context as Device Control. Web Console is
	// meter-only, so AI Gateway remains the authorization and spend boundary;
	// this middleware only carries the signed session token to trusted handlers.
	installMonetizationRequestContext(s.router)
	// Cross-scenario links are resolved against the origin the browser used, so
	// the host has to survive the hop into a Connect handler. Go moves the Host
	// header onto Request.Host, where connect.Request.Header() cannot see it.
	s.router.Use(discovery.ExternalHostMiddleware)
	s.privateBrowsers.mount(s.router)

	healthBuilder := health.New().Version("1.0.0").
		BuildIdentity(os.Getenv("VROOLI_BUILD_IDENTITY")).
		ArtifactBuildIdentity(buildidentity.SourceIdentity)
	if s.db != nil {
		healthBuilder = healthBuilder.Check(health.CheckerFunc(func(ctx context.Context) health.CheckResult {
			started := time.Now()
			var ready int
			err := s.db.Reader().QueryRowContext(ctx, `SELECT 1`).Scan(&ready)
			return health.CheckResult{Name: "database", Connected: err == nil, Latency: time.Since(started), Error: err}
		}), health.Critical)
		healthBuilder = healthBuilder.Functional(func(ctx context.Context) health.FunctionalStatus {
			report, err := s.observeContinuityHealth(ctx)
			if err != nil {
				return health.FunctionalStatus{Healthy: false, Reason: "continuity catalog health is unavailable: " + err.Error()}
			}
			if report.UncatalogedConversations > 0 {
				return health.FunctionalStatus{Healthy: false, Reason: fmt.Sprintf("%d conversation projections have no continuity catalog", report.UncatalogedConversations)}
			}
			return health.FunctionalStatus{Healthy: true}
		})
	}
	hostedRegistered := s.registerHostedAccount()
	healthHandler := healthBuilder.Metric("hosted_web_console_registered", func(time.Time) any { return hostedRegistered }).Handler()
	s.router.HandleFunc("/health", healthHandler).Methods("GET")
	s.router.HandleFunc("/api/v1/health", healthHandler).Methods("GET")
	registerClientFailureRoute(s.router, s)
	// Read-only continuity audit. Reconciliation and permanent deletion are
	// separate explicit workflows and are never triggered by this endpoint.
	s.router.HandleFunc("/api/v1/conversations/integrity", s.handleConversationIntegrity).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/conversations/publish", s.handleConversationPublish).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/conversations/catalog", s.handleConversationCatalog).Methods(http.MethodGet, http.MethodPost)
	continuityH.Module(continuityH.ModuleDeps{Service: s}).Mount(s.router)
	if session := s.subscriptionSessionModule(); session != nil {
		s.router.HandleFunc("/api/v1/auth/subscription/authorization", s.subscriptionAuthorizationURL).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/auth/subscription/session/exchange", s.subscriptionAuthorizationExchange).Methods(http.MethodPost)
		s.router.HandleFunc("/api/v1/auth/subscription/access-token", s.subscriptionAccessTokenHandler).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/auth/subscription/session", machineImport(session.Provision)).Methods(http.MethodPost)
		s.router.HandleFunc("/api/v1/auth/subscription/session", machineStatus(session.Status)).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/auth/subscription/session", func(w http.ResponseWriter, r *http.Request) {
			if !webConsoleSameOrigin(w, r) {
				return
			}
			if err := session.Remove(r.Context()); err != nil {
				writeRequestCatalogFailure(w, r, "auth.subscription_session.remove", "upstream_failed", "Subscription session could not be removed", err)
				return
			}
			s.backupGrant(r.Context(), "codex")
			s.backupGrant(r.Context(), "opencode")
			activePaidCodingSessions.Clear()
			s.clearCodingBackups()
			w.WriteHeader(http.StatusNoContent)
		}).Methods(http.MethodDelete)
		s.router.HandleFunc("/api/v1/auth/subscription/summary", s.subscriptionSummaryHandler).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/auth/subscription/plans", s.subscriptionPlansHandler).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/business-accounts", s.businessAccountsHandler).Methods(http.MethodGet)
		s.router.HandleFunc("/api/v1/business-account-usage", s.businessAccountUsageHandler).Methods(http.MethodGet)
	}
	s.router.HandleFunc("/api/v1/coding-backup", s.codingBackupHandler).Methods(http.MethodGet, http.MethodPost, http.MethodDelete)
	s.router.HandleFunc("/api/v1/coding-backup/offer", s.codingContinuationOfferHandler).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/coding-backup/continue", s.codingContinuationContinueHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/coding-backup/funding", s.codingContinuationFundingHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/credentials/provision", s.credentialProvisionHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/credentials/provision", s.credentialDeleteHandler).Methods(http.MethodDelete)
	s.router.HandleFunc("/api/v1/credentials/test", s.credentialTestHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/activation/status", s.activationStatusHandler).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/portal-origins", portalOriginsHandler).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/phone-access", s.phoneAccessHandler).Methods(http.MethodGet, http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/connections", s.connectionsHandler).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/integrations/mcp-checks", s.mcpChecksHandler).Methods(http.MethodGet, http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/provider-checks", s.providerCheckHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/keys", s.keyActionHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/google/client-profile", s.googleProfileProxy).Methods(http.MethodGet, http.MethodPut)
	s.router.HandleFunc("/api/v1/integrations/google/client-secret", s.googleSecretProxy).Methods(http.MethodPost, http.MethodPut)
	s.router.HandleFunc("/api/v1/integrations/google/oauth/start", s.googleStartProxy).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/google/oauth/candidates", s.googleCandidatesProxy).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/integrations/google/oauth/candidate", s.googleCandidateProxy).Methods(http.MethodGet, http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/google/oauth/callback", s.googleOAuthCallbackProxy).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/integrations/google/mail-binding", s.googleMailBindingHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/integrations/google/mail-register", s.googleMailRegisterHandler).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/commercial-context", s.commercialContextHandler).Methods(http.MethodGet)
	s.router.Handle("/api/v1/internal/monetization/journey", monetization.JourneyModule{Deps: monetization.JourneyDeps{
		AppKey: subscriptionAppKey, BundleKey: subscriptionBundleKey,
		Operations: map[monetization.JourneyOperation]func(context.Context) (string, error){
			monetization.JourneyProviderObservation: func(ctx context.Context) (string, error) {
				// A liveness probe of the continuity store, not a conservation
				// audit: Health answers from indexes in milliseconds.
				if _, err := s.Health(ctx); err != nil {
					return "", fmt.Errorf("web-console integrity unavailable: %w", err)
				}
				return "provider=tier1-local-vrooli;route=scenario-api-proxy", nil
			},
			monetization.JourneyCommunication: func(ctx context.Context) (string, error) {
				if _, err := s.Health(ctx); err != nil {
					return "", fmt.Errorf("web-console communication unavailable: %w", err)
				}
				return "operation=thin-client;mode=thin-client", nil
			},
		},
	}}.Handler()).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/internal/desktop-journey/terminal", s.desktopTerminalFixture).Methods(http.MethodGet)
	sessionAdapter := &sessionsH.Adapter{
		PaneTitles:               tmuxPaneTitles,
		NativeUsage:              s.readSessionNativeUsage,
		NativeThreadState:        s.readSessionNativeThreadState,
		Manager:                  s.sessions,
		ManagedCodex:             s.managedCodex,
		Store:                    s.sessionStore,
		Idempotency:              s.idempotency,
		Events:                   s.events,
		Metrics:                  s.metrics,
		Conversations:            s.conversations,
		CodexCheckpoints:         s.agentCheckpointStore,
		AgentCheckpoints:         s.agentCheckpointStore,
		Workspace:                s.workspace,
		ReleaseTranscriptReaders: s.releaseTranscriptReaders,
		DirectAgentHome:          desktopAgentHome,
		PrepareOpenCode:          s.prepareDesktopOpenCode,
		PlanAgentRecovery:        s.planAgentRecovery,
		RecoveryCommandAvailable: recoveryCommandAvailable,
		RemoveAgentHomes:         removeSessionAgentHomes,
		AgentDaemons:             newSessionDaemons(resolveSessionStateRoot),
		AgentHistoryPresent:      archivedAgentHistoryPresent,
		ClaudeTrackingDelayed:    claudeTrackingDelayed,
		InterruptedCodexHistory:  interruptedCodexHistory,
		InstalledOpenCodeMajors:  s.installedOpenCodeMajors,
		OpenCodeHistory:          openCodeHistory,
		RetentionPolicy: func() sessionsH.ArchiveRetentionPolicy {
			cfg := s.sessions.GetConfig()
			return sessionsH.ArchiveRetentionPolicy{
				MessageLessAge: time.Duration(cfg.ArchiveMessageLessAgeDays) * 24 * time.Hour,
				AgentHomeAge:   time.Duration(cfg.ArchiveAgentHomeAgeDays) * 24 * time.Hour,
				MaxBytes:       cfg.ArchiveMaxBytes,
			}
		},
		AgentHistorySize:   archivedAgentHistorySize,
		PruneAgentHistory:  pruneArchivedAgentHistory,
		LifecycleLedger:    internalContinuity.NewSQLLedger(s.db),
		ContinuityCatalog:  internalContinuity.NewSQLCatalogStore(s.db),
		Remote:             s,
		ComposeAgentLaunch: s.composeAgentLaunch,
	}
	sessionAdapter.ResolveCodingBackup = s.resolveCodingBackup
	sessionAdapter.PreparePaidCodingSession = s.preparePaidCodingSession
	sessionAdapter.RemovePaidCodingSession = activePaidCodingSessions.RemoveSession
	s.lifecycleDelete = sessionAdapter.Delete
	s.desktopCreateSession = sessionAdapter.Create
	// A session whose terminal exits owns no agent runtime any more. The
	// manager observes the exit; the adapter knows how to reach the daemon.
	s.sessions.SetAgentDaemonStopper(sessionAdapter.StopAgentDaemon)
	if s.sweeper != nil {
		s.sweeper.SetArchiveHandler(sessionAdapter.ArchiveWithNote)
		s.sweeper.SetIdleJudge(s.newSessionIdleJudge().judge)
	}
	sessionsH.Module(sessionAdapter, nil, mintSessionDelegation).Mount(s.router)
	s.registerOwnerCleanupRoutes()
	s.mountUsageMode()
	s.mountContextCompaction()
	s.mountTargetCatalog()
	s.mountMachines()
	s.mountDevices()
	// The browser WebSocket itself is same-origin. Device Control issues its short-lived
	// path-scoped Hub cookie only after validating the opaque role receipt; this
	// proxy keeps that cookie and the discovered Device Control origin on the server.
	paneResolver := newWebConsoleBrowserPaneReceiptResolver(s.sessionStore)
	var targetActors *workspaceTargetActors
	if s.db != nil {
		paneResolver.hosts = newChromeHosts(s.db)
		paneResolver.hosts.hub = s.hub
		paneResolver.hosts.mount(s.router, paneResolver)
		targetActors = &workspaceTargetActors{
			bindings: workspaceactor.New(dbx.ReadWrite{Writes: s.db, Reads: s.db.Reader()}),
			sessions: s.sessionStore,
		}
	}
	s.mountBrowserTargets(paneResolver, targetActors)
	s.mountDeviceTargets(paneResolver, targetActors)
	s.router.HandleFunc(chromeExtensionPath, chromeExtensionHandler).Methods(http.MethodGet)
	s.router.HandleFunc(workspaceConversationTargetPath, targetActors.conversationTarget).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/internal/workspace/sessions/{id}/invocation",
		workspaceNativeInvocationHandler(s.sessionStore, s.managedCodex.readWorkspaceInvocation)).Methods(http.MethodGet)
	s.router.Handle("/api/v1/browser/stream", newBrowserStreamProxy(func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "device-control")
	}, paneResolver)).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/browser/pane/sessions", browserPaneSessionsHandler(paneResolver)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/browser/pane/pair", browserPanePairHandler(paneResolver)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/browser/pane/return", browserPaneReturnHandler(paneResolver)).Methods(http.MethodPost)
	s.router.PathPrefix(desktopServicePath).Handler(newDesktopProxy())
	// Same-origin facade for the operator's notification preferences. The
	// browser calls Web Console's own API; this proxy forwards to
	// notification-hub (resolved per request) carrying the operator's Bearer
	// token. An unreachable hub returns a clean 503 for the Notifications tab.
	s.router.PathPrefix("/api/v1/notifications/").Handler(newNotificationsProxy(func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
	}, s.sessionStore))
	// Same-origin facade for the Approvals inbox. notification-hub's
	// ConversationsService is Connect-RPC only, so these REST routes are
	// translated to Connect server-side by approvalsFacade (resolving the hub
	// via the same discovery as the notifications prefix). Centralizing the hub
	// call here is what lets the facade inject the operator Bearer AND the
	// Cloudflare Access assertion onto the OUTBOUND call so answers attribute to
	// the signed-in human (Phase 7). The inbox lists open asks and answers them
	// through this one hub surface — it never reaches agent-manager or any
	// producer directly (the decoupling the approvals inbox was built to keep).
	approvals := newApprovalsFacade(func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
	})
	s.router.HandleFunc("/api/v1/approvals", approvals.handleList).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/approvals/answer", approvals.handleAnswer).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/approvals/{id}", approvals.handleGet).Methods(http.MethodGet)
	// Staging uses the durable Deployment Manager release operation contract.
	// Start remains a blocked decision until all server-owned release and
	// admitted-compute facts exist; Resume delegates only an eligible persisted
	// operation after a fresh read-back.
	staging := newDeploymentStagingFacade(func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "deployment-manager")
	}, func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-to-cloud")
	})
	stagingPath, stagingHandler := mountStagingConnect(staging)
	s.router.PathPrefix(stagingPath).Handler(stagingHandler)
	s.router.HandleFunc("/api/v1/deployments/staging", staging.handleProfile).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/deployments/staging/start", staging.handleStart).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/deployments/staging/operations", staging.handleOperations).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/deployments/staging/operations/{operation_id}", staging.handleOperation).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/deployments/staging/operations/{operation_id}/resume", staging.handleResume).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/deployments/staging/operations/{operation_id}/recovery", staging.handleRecoveryStatus).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/deployments/staging/operations/{operation_id}/recovery/preview", staging.handleRecoveryPreview).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/deployments/staging/operations/{operation_id}/recovery/confirm", staging.handleRecoveryConfirm).Methods(http.MethodPost)
	// Resolve a person-openable link to another scenario's interface, relative
	// to the origin this browser used (tunnel subdomain when present, localhost
	// otherwise). The Notifications tab uses it to link to Notification Hub.
	s.router.HandleFunc("/api/v1/external-url", handleExternalURL).Methods(http.MethodGet)
	desktopBridge := func(ctx context.Context) (*nodereach.Client, error) {
		client, base := bridgeNodeClient(ctx)
		if client == nil || !base.Available {
			return nil, fmt.Errorf("Bridge credentials or endpoint unavailable")
		}
		return client, nil
	}
	s.router.PathPrefix("/api/v1/desktop/{nodeID}/").Handler(newDesktopTargetProxy(desktopBridge))
	desktopControl := newBridgeControlProxy(desktopBridge)
	desktopControl.sockets = s.webSockets
	s.router.PathPrefix("/api/v1/desktop-bridge/").Handler(desktopControl)

	terminalH.Module(&terminalH.Adapter{Manager: s.sessions, Replier: opencodeReplier{server: s}}, terminalH.LegacyDeps{
		Upload:     s.handleUpload,
		WS:         s.handleTerminalWS,
		AgentVoice: s.handleAgentVoiceWS,
	}, nil).Mount(s.router)

	workspaceH.Module(&workspaceH.Adapter{Store: s.workspace, Events: s.events}, nil).Mount(s.router)
	// Templates and rules are plain configuration: the domain Store already
	// satisfies the handler's Service seam, so there is no adapter to add.
	groupTemplatesH.Module(s.groupTemplates, nil).Mount(s.router)
	handoffRulesH.Module(s.handoffRules, nil).Mount(s.router)
	snippetsH.Module(s.snippets, nil).Mount(s.router)
	conversationH.Module(newConversationAdapter(s), nil).Mount(s.router)
	s.router.HandleFunc("/api/v1/sessions/{id}/conversation/control/preflight", conversationControlRESTHandler("conversation.control.preflight", s.handleConversationControlPreflight)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/sessions/{id}/conversation/control/execute", conversationControlRESTHandler("conversation.control.execute", s.handleConversationControlExecute)).Methods(http.MethodPost)
	filePreviewH.Module(newFilePreviewAdapter(s), nil).Mount(s.router)
	s.router.HandleFunc("/api/v1/sessions/{id}/file-previews/{previewId}/blob", s.handleFilePreviewBlob).Methods("GET", "HEAD")
	s.router.HandleFunc("/api/v1/sessions/{id}/file-previews/{previewId}/thumbnail", s.handleFilePreviewThumbnail).Methods("GET", "HEAD")
	s.router.HandleFunc("/api/v1/sessions/{id}/file-previews/{previewId}/runtime/", s.handleFilePreviewRuntime).Methods("GET", "HEAD")
	s.router.HandleFunc("/api/v1/sessions/{id}/file-previews/{previewId}/runtime/{resource:.*}", s.handleFilePreviewRuntime).Methods("GET", "HEAD")
	settingsH.Module(newSettingsAdapter(s), nil).Mount(s.router)
	shortcutsH.Module(newShortcutsAdapter(s), nil).Mount(s.router)
	modelselectionH.Module(s, nil).Mount(s.router)
	aiH.Module(&aiH.Adapter{Backend: s.ai}, nil).Mount(s.router)
	metricsH.Module(&metricsH.Adapter{Metrics: s.metrics}, nil).Mount(s.router)
	eventsH.Module(&eventsH.Adapter{Logger: s.events}, nil).Mount(s.router)
	capabilitiesH.Module(&capabilitiesH.Adapter{
		Registry:        s.capabilities,
		BackendRegistry: s.backendRegistry,
		DefaultBackend:  func() string { return string(s.sessions.GetConfig().DefaultBackend) },
		RemoteInstall:   s.installCapabilityRemote,
		ReadAgentUpdate: s.readAgentUpdate,
		RunUpdateAction: func(ctx context.Context, targetID, agentID, action, cleanupPlanID, idempotencyKey string) (capabilitiesH.AgentUpdateActionResult, error) {
			return s.runAgentUpdateAction(ctx, targetID, agentID, action, cleanupPlanID, idempotencyKey)
		},
		GuardUpdateAction: guardAgentUpdateAction,
		ReadAgentUsage:    s.readAgentUsage,
		ListHarnessesOn:   s.listHarnesses,
		ConfirmInstall:    s.confirmCapabilityInstall,
		ActionTracker:     capreg.NewActionTracker(),
	}, nil).Mount(s.router)

	audioAdminH.Module(audioAdminH.Deps{
		StreamConfig:    s.streamConfigAdmin,
		WakeWord:        s.wakeWordAdmin,
		Speaker:         s.speakerAdmin,
		TTSConfig:       s.ttsConfigAdmin,
		SummarizeConfig: s.summarizeConfigAdmin,
	}).Mount(s.router)
	audioRuntimeH.Module(audioRuntimeH.Deps{
		STT:         s.sttPort,
		TTS:         s.ttsPort,
		Playback:    s.playbackRecorder,
		Summ:        s.summarizer,
		VoiceStream: newVoiceConnectProxy(s.audioToolsResolver),
	}).Mount(s.router)
	var resolveAudioTools func() (string, error)
	if s.audioToolsResolver != nil {
		resolveAudioTools = s.audioToolsResolver.Resolve
	}
	s.router.Handle("/api/v1/voice/transcribe-stream-v2",
		apihttp.NewFixedWebSocketProxy(resolveAudioTools, "/ws/stt/transcribe-stream-v2", apihttp.MatchesWebSocketOrigin),
	).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/events/stream", s.handleEventStream).Methods("GET")
	hooksH.Module(hooksH.Deps{Stop: s.handleHookStop, PromptSubmit: s.handleHookPromptSubmit, Notification: s.handleHookNotification}).Mount(s.router)
	s.registerTTSHookRoutes()
	return sessionAdapter
}

func installMonetizationRequestContext(router *mux.Router) {
	router.Use(monetization.InjectEntitlement)
}

// Bare commands inherit the terminal parent's PATH. Desktop OpenCode instead
// resolves a version-compatible binary in prepareDesktopOpenCode before spawn.
func recoveryCommandAvailable(binary string) bool {
	if binary == "opencode" && os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return true
	}
	// A launcher alias can survive uninstall. Check its backing executable
	// without invoking the agent or bypassing the launcher during recovery.
	_, err := cliutil.ResolveAgentBinary(binary)
	return err == nil
}
