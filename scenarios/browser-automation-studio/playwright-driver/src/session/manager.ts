import { monitorTransfers } from './transfer-meter';
import type {
  SessionSpec,
  SessionState,
  SessionPhase,
  SessionCloseResult,
  AppTargetSpec,
} from '../types';
import { isDeepStrictEqual } from 'node:util';
import type { Browser, BrowserContext } from 'rebrowser-playwright';
import path from 'node:path';
import type { Config } from '../config';
import {
  logger,
  metrics,
  InvalidInstructionError,
  SessionNotFoundError,
  ResourceLimitError,
  scopedLog,
  LogContext,
} from '../utils';
import { v4 as uuidv4 } from 'uuid';
import {
  AccessibilitySnapshotter,
  applySilentSinkToCurrentPage,
  BrowserManager,
  canAcceptInstructions,
  canTransition,
  clearFrameCache,
  countActiveSessions,
  createPipeWireQualificationDevice,
  type ActualViewport,
  type AudioStrategy,
  type BrowserCaptureDeviceEvidence,
  type BrowserStatus,
  type PipeWireQualificationDevice,
  DriverPageBindings,
  generateSilentSinkPatch,
  inspectSession,
  isSessionActive,
  findIdleSessions,
  injectWebVitalsObserver,
  listSessions,
  PerformanceTracer,
  PIPEWIRE_QUALIFICATION_DEVICE_NAME,
  resetPageInputState,
  resetSessionState,
  SessionInfo,
  SessionListEntry,
  SessionSummary,
  setupDiagnosticLogging,
  summarizeSessions,
  teardownSessionResources,
  transition,
  validateAppTargetCapabilities,
  validateAppTargetSpec,
  waitForAppTargetPage,
  verifyAppTargetRenderer,
  verifyBrowserCaptureDevice,
  buildContext,
} from './manager-support';
import { applySafeAreaInsets } from './context-builder';
import { ensureNavigationScopeForPage } from './navigation-scope';
import { RecordingPipelineManager, createRecordingContextInitializer } from '../recording';
import { ServiceWorkerController } from '../service-worker';
import { resolveInstrumentation, safeInvoke, type Instrumentation } from '../instrumentation';
import { observeEffectiveIdentity } from './identity-evidence';

/** Session admission and reuse decisions stay with the lifecycle owner. */
function findByExecutionId(
  sessions: Iterable<SessionState>,
  executionId: string
): SessionState | null {
  for (const session of sessions) if (session.spec.execution_id === executionId) return session;
  return null;
}

function findByLabels(
  sessions: Iterable<SessionState>,
  requested: SessionSpec
): SessionState | null {
  if (!requested.labels) return null;
  for (const session of sessions) {
    if (!session.spec.labels) continue;
    const matchingLabels = Object.entries(requested.labels).every(
      ([key, value]) => session.spec.labels?.[key] === value
    );
    if (
      matchingLabels &&
      matchesReusableContext(session, requested) &&
      isSafeForLabelReuse(session)
    )
      return session;
  }
  return null;
}

function matchesReusableContext(session: SessionState, requested: SessionSpec): boolean {
  const retained = session.spec;
  const capture = (capabilities: SessionSpec['required_capabilities']): boolean =>
    Boolean(
      capabilities?.video ||
      capabilities?.har ||
      capabilities?.tracing ||
      capabilities?.performance_trace ||
      capabilities?.accessibility
    );
  if (capture(retained.required_capabilities) || capture(requested.required_capabilities))
    return false;
  return (
    retained.session_profile_version === requested.session_profile_version &&
    isDeepStrictEqual(retained.viewport, requested.viewport) &&
    isDeepStrictEqual(retained.storage_state, requested.storage_state) &&
    isDeepStrictEqual(retained.browser_profile, requested.browser_profile) &&
    isDeepStrictEqual(retained.user_agent, requested.user_agent) &&
    isDeepStrictEqual(retained.locale, requested.locale) &&
    isDeepStrictEqual(retained.timezone, requested.timezone) &&
    isDeepStrictEqual(retained.geolocation, requested.geolocation) &&
    isDeepStrictEqual(retained.permissions, requested.permissions) &&
    isDeepStrictEqual(retained.service_worker_control, requested.service_worker_control) &&
    isDeepStrictEqual(retained.fake_media, requested.fake_media) &&
    isDeepStrictEqual(retained.app_target, requested.app_target) &&
    isDeepStrictEqual(retained.validation_context, requested.validation_context)
  );
}

function isSafeForLabelReuse(session: SessionState): boolean {
  return (
    session.phase === 'ready' &&
    !session.instructionInFlight &&
    session.leaseReleasedAt !== undefined
  );
}

function shouldAttemptReuse(reuseMode: SessionSpec['reuse_mode']): boolean {
  return reuseMode !== 'fresh';
}

function validateAppTargetAdmission(spec: SessionSpec, target: AppTargetSpec): void {
  validateAppTargetSpec(target);
  validateAppTargetCapabilities(spec.required_capabilities);
  const context = spec.validation_context;
  if (!context) throw new InvalidInstructionError('Electron validation context is required');
  if (context.context_id !== target.context_id) {
    throw new InvalidInstructionError('Electron validation context does not match target context');
  }
  if (
    context.scenario_name !== target.scenario_name ||
    context.artifact_digest !== target.artifact_digest
  ) {
    throw new InvalidInstructionError('Electron validation context does not match target identity');
  }
  if (context.target_id !== target.target_id || !context.workflow_id?.trim()) {
    throw new InvalidInstructionError(
      'Electron validation context does not match session identity'
    );
  }
  if (!context.isolation_lease_id?.trim()) {
    throw new InvalidInstructionError('Electron validation context requires an isolation lease');
  }
}

/**
 * SessionManager - Browser Session Lifecycle Management
 *
 * ┌─────────────────────────────────────────────────────────────────────────┐
 * │ SESSION LIFECYCLE:                                                      │
 * │                                                                         │
 * │   startSession() ──▶ ready ──▶ executing ──▶ ready ──▶ closeSession()  │
 * │        │                │           │                        │          │
 * │        │                │           │                        │          │
 * │        ▼                ▼           ▼                        ▼          │
 * │   Browser launch   Recording    Instruction          Context close     │
 * │   Context create   if enabled   execution            Browser cleanup   │
 * └─────────────────────────────────────────────────────────────────────────┘
 *
 * KEY RESPONSIBILITIES:
 * - Session CRUD (create, read, update, delete)
 * - Resource limits (max concurrent sessions)
 * - Idle timeout cleanup
 * - Browser process management (delegated to BrowserManager)
 *
 * IDEMPOTENCY GUARANTEES:
 * - startSession with same execution_id returns existing session (safe for retries)
 * - closeSession can be called multiple times safely
 * - Concurrent session creation with same execution_id deduplicates
 *
 * CONCURRENCY SAFETY:
 * - closeSession may be called from multiple sources (idle cleanup, explicit close)
 * - Concurrent close callers share the same pending result
 * - Browser concurrency handled by BrowserManager
 */
/** Result type for session creation */
type SessionCreationResult = {
  sessionId: string;
  leaseId: string;
  reused: boolean;
  createdAt: Date;
  actualViewport: ActualViewport;
  identityEvidence?: SessionState['identityEvidence'];
};

const getErrorMessage = (error: unknown): string =>
  error instanceof Error ? error.message : String(error);

export class SessionManager {
  private sessions: Map<string, SessionState> = new Map();
  /** New sessions that reserved capacity but are not in the session map yet. */
  private reservedSessionStarts = 0;
  private browserManager: BrowserManager;
  private config: Config;
  private qualificationDevice: Promise<PipeWireQualificationDevice> | null = null;
  /** Number of device-evidence sessions still being admitted before map insertion. */
  private qualificationDeviceStarts = 0;

  /**
   * Cross-cutting instrumentation seam (no-op by default). Session-level
   * hooks fire when a session becomes ready and when it is closed. P2
   * supplies a real implementation; P1 keeps it inert.
   */
  private instrumentation: Instrumentation;

  private resettingSessions = new Map<string, Promise<void>>();

  /** Track sessions currently being closed to prevent double-close */
  private closingSessions = new Map<
    string,
    { session: SessionState; result: Promise<SessionCloseResult> }
  >();

  /**
   * In-flight guard for session creation.
   * Prevents duplicate session creation when multiple concurrent requests
   * arrive with the same execution_id before the first completes.
   */
  private readonly sessionCreationInFlight = new Map<string, Promise<SessionCreationResult>>();

  constructor(config: Config, browserManager?: BrowserManager, instrumentation?: Instrumentation) {
    this.config = config;
    this.browserManager = browserManager ?? new BrowserManager(config);
    this.instrumentation = resolveInstrumentation(instrumentation);
  }

  /**
   * Runs an EX9 capture against a fresh browser context while reserving one
   * normal BAS session-capacity slot for the complete operation.
   */
  async withPublicCaptureBrowser<T>(capture: (browser: Browser) => Promise<T>): Promise<T> {
    const occupiedSlots = this.sessions.size + this.reservedSessionStarts;
    if (occupiedSlots >= this.config.session.maxConcurrent)
      throw new ResourceLimitError(
        `Maximum concurrent sessions reached: ${this.config.session.maxConcurrent}`,
        {
          maxSessions: this.config.session.maxConcurrent,
          currentSessions: this.sessions.size,
          pendingStarts: this.reservedSessionStarts,
        }
      );
    this.reservedSessionStarts++;
    try {
      const browser = await this.browserManager.getBrowser();
      return await capture(browser);
    } finally {
      this.browserManager.markPoolUsedNow();
      this.reservedSessionStarts--;
    }
  }

  /**
   * Returns the instrumentation seam. Exposed so the route layer can
   * thread the same instance into per-instruction execution.
   */
  getInstrumentation(): Instrumentation {
    return this.instrumentation;
  }

  /**
   * Verify that the browser can be launched.
   * Called during startup to catch Chromium issues early.
   * Returns null on success, error message on failure.
   */
  async verifyBrowserLaunch(): Promise<string | null> {
    return this.browserManager.verifyBrowserLaunch();
  }

  async warmDefaultSessionBrowser(signal: AbortSignal): Promise<void> {
    const strategy = await this.browserManager.getAudioStrategy();
    if (!signal.aborted) await this.browserManager.getBrowser(undefined, strategy);
  }

  /**
   * Get browser health status for health endpoint.
   */
  getBrowserStatus(): BrowserStatus {
    return this.browserManager.getBrowserStatus();
  }

  /** Close the shared qualification topology when no session owns it. */
  private async closeQualificationDeviceIfIdle(): Promise<void> {
    if (
      this.sessions.size !== 0 ||
      this.qualificationDeviceStarts !== 0 ||
      !this.qualificationDevice
    )
      return;
    const qualificationDevice = this.qualificationDevice;
    this.qualificationDevice = null;
    await qualificationDevice
      .then((device) => device.close())
      .catch((error: unknown) =>
        logger.warn(scopedLog(LogContext.CLEANUP, 'qualification device cleanup failed'), {
          error: getErrorMessage(error),
        })
      );
  }

  /** Register the shared session lifecycle once for every browser target. */
  private initializeSessionRegistration(session: SessionState): void {
    session.pageBindings.attachContext(session);
    setupDiagnosticLogging(session.context, session.id);
    const pipelineManager = session.pipelineManager;
    if (!pipelineManager) {
      session.pipelineReadyPromise = Promise.resolve(false);
      return;
    }
    session.pipelineReadyPromise = pipelineManager
      .initialize()
      .then(() => pipelineManager.verifyPipeline({ timeoutMs: 5000, retries: 1 }))
      .then((verification) => {
        const ready =
          verification.scriptLoaded && verification.scriptReady && verification.inMainContext;
        if (ready) {
          logger.debug(scopedLog(LogContext.SESSION, 'recording pipeline verified'), {
            sessionId: session.id,
            handlersCount: verification.handlersCount,
          });
        } else {
          logger.warn(scopedLog(LogContext.SESSION, 'recording pipeline verification incomplete'), {
            sessionId: session.id,
            verification,
            hint: 'Recording may require re-verification on first use',
          });
        }
        return ready;
      })
      .catch((error: unknown) => {
        logger.warn(
          scopedLog(
            LogContext.SESSION,
            session.externalTarget
              ? 'external target recording init failed'
              : 'recording pipeline init failed'
          ),
          {
            sessionId: session.id,
            error: getErrorMessage(error),
            hint: 'Recording will retry initialization when started',
          }
        );
        return false;
      });
  }

  private async completeSessionRegistration(session: SessionState): Promise<void> {
    await safeInvoke(this.instrumentation.onSessionStart?.bind(this.instrumentation), {
      sessionId: session.id,
      executionId: session.spec.execution_id,
    });
  }

  private recordSessionMetrics(): void {
    metrics.sessionCount.set({ state: 'active' }, this.getActiveSessionCount());
    metrics.sessionCount.set({ state: 'total' }, this.sessions.size);
  }

  /**
   * Start a new session
   *
   * Idempotency behavior:
   * - If a session with the same execution_id already exists, returns it (for reuse/clean modes)
   * - If session creation is already in-flight for this execution_id, awaits that instead of creating duplicate
   * - Joins an in-flight admission for the same execution ID
   *
   * @returns Object with session ID, whether it was reused, and the actual viewport with source attribution
   */
  async startSession(spec: SessionSpec): Promise<SessionCreationResult> {
    const existing = this.sessionCreationInFlight.get(spec.execution_id);
    if (existing) {
      logger.debug(scopedLog(LogContext.SESSION, 'session creation joined in-flight admission'), {
        executionId: spec.execution_id,
        inFlightCount: this.sessionCreationInFlight.size,
      });
      return existing;
    }
    const pending = this.startSessionInternal(spec);
    this.sessionCreationInFlight.set(spec.execution_id, pending);
    try {
      return await pending;
    } finally {
      if (this.sessionCreationInFlight.get(spec.execution_id) === pending) {
        this.sessionCreationInFlight.delete(spec.execution_id);
      }
    }
  }

  /**
   * Internal session creation logic.
   * Separated from startSession to reserve and release admission capacity.
   */
  private async startSessionInternal(spec: SessionSpec): Promise<SessionCreationResult> {
    let reserved = false;
    try {
      return await this.startSessionAttempt(spec, () => {
        this.reservedSessionStarts += 1;
        reserved = true;
      });
    } finally {
      if (reserved) this.reservedSessionStarts -= 1;
    }
  }

  /**
   * Internal session creation logic. Reservation is acquired synchronously at
   * the admission check and released by startSessionInternal on every outcome.
   */
  private async startSessionAttempt(
    spec: SessionSpec,
    reserveCapacity: () => void
  ): Promise<SessionCreationResult> {
    const browserBackend = spec.browser_backend ?? 'managed';
    if (browserBackend !== 'managed' && browserBackend !== 'installed') {
      throw new InvalidInstructionError(`unsupported browser backend: ${String(browserBackend)}`);
    }
    if (browserBackend === 'installed' && spec.reuse_mode !== 'fresh') {
      throw new InvalidInstructionError(
        'installed-binary sessions require a fresh isolated browser context'
      );
    }
    if (browserBackend === 'installed' && (spec.browser_profile || spec.app_target)) {
      throw new InvalidInstructionError(
        'installed-binary sessions do not support managed identity profiles or external app targets'
      );
    }
    if (
      browserBackend === 'installed' &&
      (spec.storage_state !== undefined ||
        (spec.permissions?.length ?? 0) > 0 ||
        spec.fake_media !== undefined ||
        spec.audio_device_evidence === true ||
        spec.audio_playback_pause_ms !== undefined ||
        spec.audio_playback_start_delay_ms !== undefined ||
        spec.audio_playback_defer_start === true)
    ) {
      throw new InvalidInstructionError(
        'installed-binary sessions do not accept restored browser state, direct permission grants, or managed audio settings'
      );
    }
    spec = { ...spec, browser_backend: browserBackend };
    if (spec.app_target) validateAppTargetAdmission(spec, spec.app_target);

    // Idempotency: Check for existing session with same execution_id
    // The session manager owns reuse eligibility and lease-safe handoff.
    const existingByExecutionId = findByExecutionId(this.sessions.values(), spec.execution_id);
    if (existingByExecutionId) {
      if (
        (existingByExecutionId.spec.app_target || spec.app_target) &&
        (!isDeepStrictEqual(existingByExecutionId.spec.app_target, spec.app_target) ||
          !isDeepStrictEqual(
            existingByExecutionId.spec.validation_context,
            spec.validation_context
          ))
      ) {
        throw new InvalidInstructionError(
          'Electron execution ID is already bound to a different target validation context'
        );
      }
      logger.info(scopedLog(LogContext.SESSION, 'idempotent return of existing session'), {
        sessionId: existingByExecutionId.id,
        executionId: spec.execution_id,
        phase: existingByExecutionId.phase,
      });

      // A repeated start observes the same lease. It cannot establish that a
      // pending action was abandoned or authorize clearing browser state.
      existingByExecutionId.lastUsedAt = new Date();

      metrics.sessionCount.set({ state: 'active' }, this.getActiveSessionCount());
      const viewportSize = existingByExecutionId.page.viewportSize() ?? {
        width: 1280,
        height: 720,
      };
      const actualViewport: ActualViewport = {
        width: viewportSize.width,
        height: viewportSize.height,
        source: 'requested', // Reused session - original source unknown
        reason: 'Reused existing session',
      };
      return {
        sessionId: existingByExecutionId.id,
        leaseId: existingByExecutionId.leaseId,
        reused: true,
        createdAt: existingByExecutionId.createdAt,
        actualViewport,
        identityEvidence: existingByExecutionId.identityEvidence,
      };
    }

    // Handle reuse mode (match by labels)
    // The session manager owns cleanup eligibility and close retry ownership.
    // Revalidate and attach to the requested renderer on every target-backed
    // admission. A released target session is never a renderer fallback.
    if (shouldAttemptReuse(spec.reuse_mode) && !spec.app_target) {
      const existingSession = findByLabels(this.sessions.values(), spec);
      if (existingSession) {
        logger.info(scopedLog(LogContext.SESSION, 'reusing existing'), {
          sessionId: existingSession.id,
          reuseMode: spec.reuse_mode,
          previousPhase: existingSession.phase,
          instructionCount: existingSession.instructionCount,
        });

        if (spec.reuse_mode === 'clean') {
          await this.resetSession(existingSession.id);
        } else {
          // A released lease may preserve browser storage, but its transient
          // interaction state belongs to the old owner. Join admitted input
          // before changing the lease, then retire receipts and cached frames
          // so the new owner cannot inherit an old operation identity.
          await resetPageInputState(existingSession.page);
          clearFrameCache(existingSession.id);
          existingSession.frameStack = [];
        }

        // The previous owner explicitly released this lease. A new execution
        // gets a new immutable ownership token; it never mutates an active
        // execution identity in place.
        existingSession.ownerExecutionId = spec.execution_id;
        existingSession.leaseId = uuidv4();
        existingSession.leaseReleasedAt = undefined;
        existingSession.instructionReceipts?.clear();
        existingSession.lastInstructionSequence = 0;
        existingSession.instructionCount = 0;
        existingSession.spec = {
          ...existingSession.spec,
          ...spec,
        };
        existingSession.lastUsedAt = new Date();
        existingSession.phase = 'ready';
        metrics.sessionCount.set({ state: 'active' }, this.getActiveSessionCount());
        const viewportSize = existingSession.page.viewportSize() ?? { width: 1280, height: 720 };
        const actualViewport: ActualViewport = {
          width: viewportSize.width,
          height: viewportSize.height,
          source: 'requested', // Reused session - original source unknown
          reason: 'Reused existing session by label match',
        };
        return {
          sessionId: existingSession.id,
          leaseId: existingSession.leaseId,
          reused: true,
          createdAt: existingSession.createdAt,
          actualViewport,
          identityEvidence: existingSession.identityEvidence,
        };
      }
    }

    // New sessions consume capacity only after idempotent and released-lease
    // reuse paths have been considered.
    const occupiedSlots = this.sessions.size + this.reservedSessionStarts;
    if (occupiedSlots >= this.config.session.maxConcurrent) {
      logger.warn(scopedLog(LogContext.SESSION, 'resource limit reached'), {
        maxSessions: this.config.session.maxConcurrent,
        currentSessions: this.sessions.size,
        pendingStarts: this.reservedSessionStarts,
        hint: 'Release or close unused sessions, or increase MAX_SESSIONS configuration',
      });
      throw new ResourceLimitError(
        `Maximum concurrent sessions reached: ${this.config.session.maxConcurrent}`,
        {
          maxSessions: this.config.session.maxConcurrent,
          currentSessions: this.sessions.size,
          pendingStarts: this.reservedSessionStarts,
        }
      );
    }
    reserveCapacity();

    if (spec.app_target) {
      return this.startAppTargetSessionInternal(spec, spec.app_target);
    }

    // Create new session
    const sessionId = uuidv4();
    const createdAt = new Date();

    logger.info(scopedLog(LogContext.SESSION, 'initializing'), {
      sessionId,
      executionId: spec.execution_id,
      reuseMode: spec.reuse_mode,
      viewport: spec.viewport,
    });

    const fakeMicrophoneWav = spec.fake_media?.microphone_wav?.trim();
    const profileAudioMode = spec.permission_profile?.audio_mode ?? '';
    const deviceEvidenceEnabled = spec.audio_device_evidence === true;
    if (spec.permission_profile) {
      const hasAudioRequest =
        Boolean(fakeMicrophoneWav) ||
        deviceEvidenceEnabled ||
        spec.audio_playback_pause_ms !== undefined ||
        spec.audio_playback_start_delay_ms !== undefined ||
        spec.audio_playback_defer_start === true;
      if (hasAudioRequest && !profileAudioMode) {
        throw new Error('managed session audio requires an Agent Manager audio_mode grant');
      }
      if (
        profileAudioMode === 'fake_microphone' &&
        (!fakeMicrophoneWav || deviceEvidenceEnabled || spec.audio_playback_defer_start === true)
      ) {
        throw new Error('fake_microphone mode requires only its approved fake-media fixture');
      }
      if (
        profileAudioMode === 'pipewire_qualification' &&
        (!fakeMicrophoneWav ||
          !deviceEvidenceEnabled ||
          spec.audio_playback_defer_start !== true ||
          !spec.base_url)
      ) {
        throw new Error(
          'pipewire_qualification mode requires a fixture, device evidence, deferred playback, and an application origin'
        );
      }
      if (
        profileAudioMode &&
        profileAudioMode !== 'fake_microphone' &&
        profileAudioMode !== 'pipewire_qualification'
      ) {
        throw new Error('unsupported managed-session audio mode');
      }
      if (
        spec.audio_playback_pause_ms !== undefined &&
        (spec.audio_playback_pause_ms < 0 || spec.audio_playback_pause_ms > 1000)
      ) {
        throw new Error('managed-session playback pause is outside the BAS limit');
      }
    }
    let audioPlaybackStop: (() => Promise<void>) | undefined;
    let audioPlaybackRestart: (() => Promise<void>) | undefined;
    let audioPlaybackFailure: string | undefined;
    let contextForCleanup: BrowserContext | undefined;
    let browserForCleanup: Browser | undefined;
    if (deviceEvidenceEnabled) this.qualificationDeviceStarts += 1;
    try {
      if (deviceEvidenceEnabled && !this.qualificationDevice) {
        this.qualificationDevice = createPipeWireQualificationDevice();
      }
      if (deviceEvidenceEnabled) {
        // A host-device qualification must use getUserMedia; fake-media launch
        // flags would prove a Chromium fixture rather than the OS device.
        const permissions = new Set(spec.permissions ?? []);
        permissions.add('microphone');
        spec = { ...spec, permissions: [...permissions] };
        await this.qualificationDevice;
      }
      if (fakeMicrophoneWav) {
        // Fake capture devices only serve pages that were granted microphone
        // access; grant it at the context level so getUserMedia never prompts.
        const permissions = new Set(spec.permissions ?? []);
        permissions.add('microphone');
        spec = { ...spec, permissions: [...permissions] };
      }
      const installedBackend = spec.browser_backend === 'installed';
      if (installedBackend && (fakeMicrophoneWav || deviceEvidenceEnabled || profileAudioMode)) {
        throw new Error('installed-binary sessions do not support managed audio qualification');
      }
      // Audio detection calls getBrowser() and would start the managed default
      // browser. Installed sessions skip that probe to preserve backend identity.
      const audioCapability = installedBackend
        ? {
            outcome: 'detection_failed' as const,
            currentTimeDelta: 0,
            durationMs: 0,
            reason: 'installed backend audio probe skipped',
          }
        : await this.browserManager.getHostAudioCapability();
      const audioStrategy: AudioStrategy = installedBackend
        ? 'host_device'
        : await this.browserManager.getAudioStrategy();
      const browser = await this.browserManager.getBrowser(
        deviceEvidenceEnabled ? undefined : fakeMicrophoneWav,
        audioStrategy,
        spec.permission_profile?.extension_install === true ||
          spec.permission_profile?.extension_load === true,
        spec.permission_profile?.extension_install === true ||
          spec.permission_profile?.extension_load === true
          ? `${spec.execution_id}:${sessionId}:${spec.session_profile_version ?? ''}`
          : '',
        spec.browser_backend ?? 'managed'
      );
      browserForCleanup = browser;

      // Build context (includes actualViewport with source attribution)
      const {
        context,
        storageOrigins,
        harPath,
        tracePath,
        videoDir,
        serviceWorkerController,
        recordingInitializer,
        actualViewport,
        identityConfiguration,
      } = await buildContext(browser, spec, this.config, audioStrategy);
      contextForCleanup = context;
      const readTransfers = monitorTransfers(context);

      const page = await context.newPage();
      await ensureNavigationScopeForPage(page);
      const identityEvidence = await observeEffectiveIdentity(page, browser, identityConfiguration);
      let audioDeviceEvidence: BrowserCaptureDeviceEvidence | undefined;
      if (deviceEvidenceEnabled) {
        if (!spec.base_url) {
          throw new Error(
            'device evidence requires base_url so mediaDevices can be verified on an application origin'
          );
        }
        // about:blank has an opaque origin and does not expose mediaDevices.
        // Verify on the caller's application origin in a short-lived page so
        // the session's normal initial page remains unchanged for the caller.
        const evidencePage = await context.newPage();
        try {
          await ensureNavigationScopeForPage(evidencePage);
          await evidencePage.goto(spec.base_url, {
            waitUntil: 'domcontentloaded',
            timeout: 30_000,
          });
          const evidence = await verifyBrowserCaptureDevice(
            evidencePage,
            PIPEWIRE_QUALIFICATION_DEVICE_NAME.replaceAll(' ', '_')
          );
          if (!evidence.enumerated) {
            throw new Error(`browser did not enumerate ${PIPEWIRE_QUALIFICATION_DEVICE_NAME}`);
          }
          audioDeviceEvidence = evidence;
          logger.info('browser: host capture device evidence recorded', evidence);
          if (fakeMicrophoneWav) {
            const qualificationDevice = this.qualificationDevice
              ? await this.qualificationDevice
              : null;
            if (!qualificationDevice)
              throw new Error('host capture qualification device is unavailable');
            const startPlayback = () =>
              qualificationDevice.startWavLoop(
                fakeMicrophoneWav,
                spec.audio_playback_pause_ms ?? 0,
                spec.audio_playback_start_delay_ms ?? 0,
                (error) => {
                  audioPlaybackFailure = error.message;
                  logger.error(
                    scopedLog(LogContext.RECORDING, 'host capture qualification playback failed'),
                    {
                      sessionId,
                      error: error.message,
                    }
                  );
                }
              );
            audioPlaybackRestart = async () => {
              await audioPlaybackStop?.();
              const restartedPlayback = startPlayback();
              await restartedPlayback.ready;
              audioPlaybackStop = restartedPlayback.stop;
            };
            if (spec.audio_playback_defer_start) {
              logger.info('browser: host capture qualification playback deferred', {
                path: fakeMicrophoneWav,
                pauseMs: spec.audio_playback_pause_ms ?? 0,
              });
            } else {
              const initialPlayback = startPlayback();
              await initialPlayback.ready;
              audioPlaybackStop = initialPlayback.stop;
              logger.info('browser: host capture qualification playback started', {
                path: fakeMicrophoneWav,
                pauseMs: spec.audio_playback_pause_ms ?? 0,
              });
            }
          }
        } finally {
          await evidencePage.close().catch(() => undefined);
        }
      }
      if (audioStrategy === 'synthetic_sink') {
        // Init scripts do not retroactively patch the initial about:blank page.
        await applySilentSinkToCurrentPage(page, generateSilentSinkPatch());
      }

      // Log page errors (warn level - these are important signals for debugging)
      page.on('pageerror', (err: unknown) => {
        logger.warn(scopedLog(LogContext.BROWSER, 'page error'), {
          sessionId,
          error: getErrorMessage(err),
          hint: 'Check the page JavaScript for errors that may affect automation',
        });
      });

      // Log console errors (warn level - only errors, not all console output)
      page.on('console', (msg) => {
        if (msg.type() === 'error') {
          logger.warn(scopedLog(LogContext.BROWSER, 'console error'), {
            sessionId,
            text: msg.text(),
          });
        }
      });

      // Network events are collected by telemetry, not logged individually
      // (reduces noise while still capturing data for debugging)

      const pageBindings = new DriverPageBindings();
      const initialPageId = crypto.randomUUID();
      pageBindings.register(page, initialPageId);

      // Create recording pipeline manager (eager instantiation)
      // This allows early verification and ensures the pipeline is ready before recording starts
      const pipelineManager = new RecordingPipelineManager(page, context, recordingInitializer, {
        sessionId,
        logger,
        getDriverPageId: (target) => pageBindings.getId(target),
      });

      // Create session state
      const session: SessionState = {
        id: sessionId,
        ownerExecutionId: spec.execution_id,
        leaseId: uuidv4(),
        browser,
        identityEvidence,
        audioCapability,
        audioStrategy,
        audioDeviceEvidence,
        // Deferred qualification playback has no handle until the first
        // turn-boundary restart. Keep a closure in the session state so the
        // later stop endpoint observes the current handle rather than the
        // undefined construction-time value.
        audioPlaybackStop: audioPlaybackRestart
          ? async () => {
              await audioPlaybackStop?.();
            }
          : undefined,
        audioPlaybackRestart,
        audioPlaybackFailure: () => audioPlaybackFailure,
        readTransfers,
        context,
        storageOrigins,
        page,
        spec,
        createdAt,
        lastUsedAt: new Date(),
        tracing: !!tracePath,
        video: !!videoDir,
        harPath,
        tracePath,
        videoDir,
        phase: 'ready',
        instructionCount: 0,
        frameStack: [],
        pageBindings,
        activeMocks: new Map(),
        // Idempotency: Track executed instructions for replay safety
        instructionReceipts: new Map(),
        lastInstructionSequence: 0,
        // Service worker control
        serviceWorkerController,
        // Recording context initializer (binding + init script)
        recordingInitializer,
        // Recording pipeline manager (single source of truth for recording state)
        pipelineManager,
      };

      this.sessions.set(sessionId, session);

      try {
        // Register shared diagnostics and recording readiness before target-specific setup.
        this.initializeSessionRegistration(session);

        // Enable service worker monitoring and handle unregisterOnStart
        await serviceWorkerController.enable(page);
        const swControl = spec.service_worker_control;
        if (swControl?.unregisterOnStart || swControl?.mode === 'unregister-all') {
          const unregisteredCount = await serviceWorkerController.unregisterAll();
          if (unregisteredCount > 0) {
            logger.debug(scopedLog(LogContext.SESSION, 'SWs unregistered on start'), {
              sessionId,
              count: unregisteredCount,
            });
          }
        }

        logger.info(scopedLog(LogContext.SESSION, 'ready'), {
          sessionId,
          executionId: spec.execution_id,
          phase: 'ready',
          totalSessions: this.sessions.size,
          viewport: spec.viewport,
          initialPageId,
        });

        this.recordSessionMetrics();

        // Performance tracing (Tier 0 CDP trace + web-vitals). Started here —
        // after the page exists but before the first navigate instruction — so
        // the web-vitals init script applies to the page under test and the CDP
        // trace spans the entire session. Best-effort: a failure leaves the
        // session fully functional, just without a perf artifact.
        if (spec.required_capabilities?.performance_trace) {
          const perfDir =
            spec.artifact_paths?.perf_dir?.trim() ||
            (spec.artifact_paths?.root?.trim()
              ? path.join(spec.artifact_paths.root.trim(), 'performance')
              : '');
          if (perfDir) {
            await injectWebVitalsObserver(context);
            const tracer = new PerformanceTracer(perfDir);
            await tracer.start(page, {
              captureId: spec.execution_id,
              sessionId,
              leaseId: session.leaseId,
              rootPid: process.pid,
              isExclusive: () => this.browserManager.canAttributeProcessTree(browser),
              isLeaseActive: () => {
                const current = this.sessions.get(sessionId);
                return Boolean(
                  current &&
                  current.ownerExecutionId === spec.execution_id &&
                  current.leaseId === session.leaseId &&
                  !current.leaseReleasedAt
                );
              },
            });
            session.perfTracer = tracer;
          } else {
            logger.warn(
              scopedLog(LogContext.TELEMETRY, 'performance trace requested without artifact path'),
              {
                sessionId,
                hint: 'set artifact_paths.perf_dir or artifact_paths.root to capture a perf trace',
              }
            );
          }
        }

        // Accessibility snapshot. Registered here (no session-spanning state to
        // start) so the output dir + capability gate are captured at start; the
        // snapshot itself fires at session close, on the final settled page —
        // after wait_for and any interaction, the same point the final screenshot
        // fires. Best-effort: a missing artifact path just skips the capability.
        if (spec.required_capabilities?.accessibility) {
          const accessibilityDir =
            spec.artifact_paths?.accessibility_dir?.trim() ||
            (spec.artifact_paths?.root?.trim()
              ? path.join(spec.artifact_paths.root.trim(), 'accessibility')
              : '');
          if (accessibilityDir) {
            session.accessibilitySnapshotter = new AccessibilitySnapshotter(accessibilityDir);
          } else {
            logger.warn(
              scopedLog(
                LogContext.TELEMETRY,
                'accessibility snapshot requested without artifact path'
              ),
              {
                sessionId,
                hint: 'set artifact_paths.accessibility_dir or artifact_paths.root to capture an AX snapshot',
              }
            );
          }
        }

        await this.completeSessionRegistration(session);
        await applySafeAreaInsets(page, actualViewport);

        // Return actualViewport from buildContext (includes source attribution)
        return {
          sessionId,
          leaseId: session.leaseId,
          reused: false,
          createdAt,
          actualViewport,
          identityEvidence,
        };
      } catch (error) {
        // The map insertion precedes several async initializers. A failed
        // initializer must release browser resources and capacity immediately.
        await this.closeSession(sessionId).catch((closeError: unknown) => {
          logger.warn(scopedLog(LogContext.CLEANUP, 'partial session cleanup failed'), {
            sessionId,
            error: getErrorMessage(closeError),
          });
        });
        throw error;
      }
    } catch (error) {
      // Device qualification is prepared before the session is inserted into
      // the manager. If browser/context setup or device verification fails at
      // that boundary, the normal session cleanup path cannot see it.
      if (!this.sessions.has(sessionId)) {
        await audioPlaybackStop?.().catch(() => undefined);
        await contextForCleanup?.close().catch(() => undefined);
        await browserForCleanup?.close().catch(() => undefined);
        await this.closeQualificationDeviceIfIdle();
      }
      throw error;
    } finally {
      if (deviceEvidenceEnabled) {
        this.qualificationDeviceStarts -= 1;
        await this.closeQualificationDeviceIfIdle();
      }
    }
  }

  /** Attach the normal workflow/session machinery to an owned desktop target. */
  private async startAppTargetSessionInternal(
    spec: SessionSpec,
    target: AppTargetSpec
  ): Promise<SessionCreationResult> {
    validateAppTargetAdmission(spec, target);
    await verifyAppTargetRenderer(target);
    const browser = await this.browserManager.connectOverCDP(
      target.cdp_endpoint,
      target.target_kind === 'android-webview'
    );
    let sessionId = '';
    try {
      const contexts = browser.contexts();
      if (contexts.length !== 1) {
        throw new Error(
          `Electron target must expose exactly one browser context; found ${contexts.length}`
        );
      }
      const context = contexts[0];
      if (!context) throw new Error('Electron target browser context is missing');
      const extraHeaders = spec.browser_profile?.extra_headers;
      if (extraHeaders && Object.keys(extraHeaders).length > 0) {
        await context.setExtraHTTPHeaders(extraHeaders);
      }
      const page = await waitForAppTargetPage(() => context.pages(), target);
      await verifyAppTargetRenderer(target);
      sessionId = uuidv4();
      const createdAt = new Date();
      const pageBindings = new DriverPageBindings();
      const pageId = crypto.randomUUID();
      pageBindings.register(page, pageId);
      const recordingInitializer = createRecordingContextInitializer({ logger });
      await recordingInitializer.initialize(context);
      const serviceWorkerController = new ServiceWorkerController(
        spec.execution_id,
        spec.service_worker_control || { mode: 'allow' }
      );
      await serviceWorkerController.enable(page);
      const pipelineManager = new RecordingPipelineManager(page, context, recordingInitializer, {
        sessionId,
        logger,
        getDriverPageId: (targetPage) => pageBindings.getId(targetPage),
      });
      const session: SessionState = {
        id: sessionId,
        ownerExecutionId: spec.execution_id,
        leaseId: uuidv4(),
        browser,
        externalTarget: true,
        readTransfers: monitorTransfers(context),
        audioStrategy: 'host_device',
        context,
        storageOrigins: new Set(),
        page,
        spec,
        createdAt,
        lastUsedAt: new Date(),
        tracing: false,
        video: false,
        phase: 'ready',
        instructionCount: 0,
        frameStack: [],
        pageBindings,
        activeMocks: new Map(),
        instructionReceipts: new Map(),
        lastInstructionSequence: 0,
        serviceWorkerController,
        recordingInitializer,
        pipelineManager,
      };
      this.sessions.set(sessionId, session);
      this.initializeSessionRegistration(session);
      await this.completeSessionRegistration(session);
      this.recordSessionMetrics();
      const viewport = page.viewportSize() || spec.viewport;
      return {
        sessionId,
        leaseId: session.leaseId,
        reused: false,
        createdAt,
        actualViewport: {
          width: viewport.width,
          height: viewport.height,
          source: 'requested',
          reason: 'Using the controlled Electron renderer viewport',
        },
      };
    } catch (error) {
      await browser.close().catch(() => undefined);
      throw error;
    }
  }

  /**
   * Get session by ID
   */
  getSession(sessionId: string): SessionState {
    const session = this.peekSession(sessionId);
    session.lastUsedAt = new Date();
    return session;
  }

  // Observation must not extend a session lease. Health and observability use
  // this side-effect-free lookup so polling cannot defeat idle cleanup.
  hasSession(sessionId: string): boolean {
    return this.sessions.has(sessionId);
  }

  isProtectedLease(executionId: string, leaseId: string): boolean {
    for (const session of this.sessions.values()) {
      if (
        session.ownerExecutionId === executionId &&
        session.leaseId === leaseId &&
        session.protectedExpiresAt
      )
        return true;
    }
    return false;
  }

  peekSession(sessionId: string): SessionState {
    const session = this.sessions.get(sessionId);
    if (!session) {
      throw new SessionNotFoundError(sessionId);
    }
    return session;
  }

  /** Admit work only for the current, unreleased execution lease. */
  getSessionForLease(sessionId: string, executionId: string, leaseId: string): SessionState {
    const session = this.peekSession(sessionId);
    if (
      !executionId ||
      !leaseId ||
      session.ownerExecutionId !== executionId ||
      session.leaseId !== leaseId ||
      session.leaseReleasedAt
    ) {
      throw new SessionNotFoundError(sessionId);
    }
    session.lastUsedAt = new Date();
    return session;
  }

  /**
   * Releases an execution's lease without transferring ownership. Only the
   * active owner and exact lease token may release it; stale cleanup from an
   * earlier execution is harmless.
   */
  releaseExecutionLease(sessionId: string, executionId: string, leaseId: string): boolean {
    const session = this.sessions.get(sessionId);
    if (!session || session.ownerExecutionId !== executionId || session.leaseId !== leaseId) {
      return false;
    }
    session.leaseReleasedAt = new Date();
    session.lastUsedAt = session.leaseReleasedAt;
    logger.info(scopedLog(LogContext.SESSION, 'execution lease released'), {
      sessionId,
      executionId,
      leaseId,
    });
    return true;
  }

  /** Restart deterministic host playback only for its active session owner. */
  async restartAudioPlayback(
    sessionId: string,
    executionId: string,
    leaseId: string
  ): Promise<boolean> {
    const session = this.sessions.get(sessionId);
    if (!session || session.ownerExecutionId !== executionId || session.leaseId !== leaseId) {
      return false;
    }
    if (!session.audioPlaybackRestart) return false;
    await session.audioPlaybackRestart();
    logger.info(scopedLog(LogContext.SESSION, 'session audio playback restarted'), {
      sessionId,
      executionId,
    });
    return true;
  }

  /** Stop deterministic host playback at the owner-defined turn boundary. */
  async stopAudioPlayback(
    sessionId: string,
    executionId: string,
    leaseId: string
  ): Promise<boolean> {
    const session = this.sessions.get(sessionId);
    if (!session || session.ownerExecutionId !== executionId || session.leaseId !== leaseId) {
      return false;
    }
    if (!session.audioPlaybackStop) return true;
    await session.audioPlaybackStop();
    logger.info(scopedLog(LogContext.SESSION, 'session audio playback stopped'), {
      sessionId,
      executionId,
    });
    return true;
  }

  /**
   * Read the Audio Tools qualification diagnostic from this exact session.
   * Only two fixed product surfaces are supported; callers cannot supply JS.
   */
  async readAudioDiagnostics(
    sessionId: string,
    executionId: string,
    leaseId: string,
    surface: 'audio-tools' | 'swarm-manager'
  ): Promise<unknown | null> {
    const session = this.sessions.get(sessionId);
    if (!session || session.ownerExecutionId !== executionId || session.leaseId !== leaseId) {
      return null;
    }
    if (surface !== 'audio-tools' && surface !== 'swarm-manager') {
      throw new InvalidInstructionError('unsupported audio diagnostic surface');
    }
    return session.page.evaluate((selectedSurface) => {
      const interimSelector =
        selectedSurface === 'swarm-manager'
          ? '[data-testid="captures-quick-composer-interim"]'
          : '[data-testid="dictation-interim-transcript"]';
      const finalSelector =
        selectedSurface === 'swarm-manager'
          ? '[data-testid="captures-quick-input-submit"]'
          : '[data-testid="dictation-final-transcript"]';
      const interim = document.querySelector(interimSelector);
      const style = interim ? window.getComputedStyle(interim) : null;
      const rendered =
        !!interim &&
        !!style &&
        style.display !== 'none' &&
        style.visibility !== 'hidden' &&
        interim.getClientRects().length > 0;
      const diag =
        (window as Window & { __VROOLI_AUDIO_STREAM_DIAGNOSTIC__?: { latest?: unknown } })
          .__VROOLI_AUDIO_STREAM_DIAGNOSTIC__?.latest ?? null;
      if (selectedSurface === 'swarm-manager') {
        return {
          diag,
          final: (document.querySelector(finalSelector) as HTMLInputElement | null)?.value ?? '',
          interim: rendered ? (interim?.textContent ?? '') : '',
          coverage_visible: false,
          export_available: false,
          diagnostic_metadata_only:
            !!diag && typeof diag === 'object' && !('audio' in diag) && !('transcript' in diag),
        };
      }
      const details = document.querySelector('[data-testid="dictation-turn-details"]');
      return {
        diag,
        final: document.querySelector(finalSelector)?.textContent ?? '',
        interim: rendered ? (interim?.textContent ?? '') : '',
        coverage_visible: !!details?.querySelector(
          '[data-testid="dictation-turn-processed-status"]'
        ),
        export_available: !!details?.querySelector('[data-testid="dictation-export-diagnostic"]'),
        diagnostic_metadata_only:
          !!diag && typeof diag === 'object' && !('audio' in diag) && !('transcript' in diag),
      };
    }, surface);
  }

  /** Close only if this exact execution still owns the active lease. */
  async closeSessionForLease(
    sessionId: string,
    executionId: string,
    leaseId: string
  ): Promise<SessionCloseResult> {
    const session = this.sessions.get(sessionId) ?? this.closingSessions.get(sessionId)?.session;
    if (!session || session.ownerExecutionId !== executionId || session.leaseId !== leaseId) {
      throw new SessionNotFoundError(sessionId);
    }
    return this.closeSession(sessionId);
  }

  // Recovery-only path; normal callers must continue to use the lease guard.
  async forceCloseSession(
    sessionId: string,
    expectedOwnerExecutionId: string,
    expectedLeaseId: string
  ): Promise<SessionCloseResult> {
    const session = this.sessions.get(sessionId) ?? this.closingSessions.get(sessionId)?.session;
    if (
      !session ||
      session.ownerExecutionId !== expectedOwnerExecutionId ||
      session.leaseId !== expectedLeaseId
    ) {
      // The observation may have gone stale while a session was released and
      // reused. Treat that as not found so a recovery pass cannot close a new
      // owner's browser context.
      throw new SessionNotFoundError(sessionId);
    }
    return this.closeSession(sessionId);
  }

  /** Export browser credentials only for the active execution lease. */
  async getStorageStateForLease(
    sessionId: string,
    executionId: string,
    leaseId: string
  ): Promise<Awaited<ReturnType<BrowserContext['storageState']>>> {
    const session = this.getSessionForLease(sessionId, executionId, leaseId);
    return session.context.storageState({ indexedDB: true });
  }

  /**
   * Wait for the recording pipeline to be ready.
   *
   * This should be called before starting operations that depend on the pipeline
   * being initialized and verified, such as frame streaming. The pipeline is
   * initialized asynchronously during session creation, so this method allows
   * consumers to wait until it's ready.
   *
   * @param sessionId - Session ID
   * @param timeoutMs - Maximum time to wait (default: 10000ms)
   * @returns true if pipeline is ready, false if verification failed or timeout
   */
  async waitForPipelineReady(sessionId: string, timeoutMs = 10000): Promise<boolean> {
    const session = this.sessions.get(sessionId);
    if (!session) return false;
    if (!session.pipelineManager || session.pipelineManager.isReady()) return true;
    if (!session.pipelineReadyPromise) return false;

    let deadline: ReturnType<typeof setTimeout> | undefined;
    try {
      return await Promise.race([
        session.pipelineReadyPromise,
        new Promise<boolean>((resolve) => {
          deadline = setTimeout(() => resolve(false), timeoutMs);
        }),
      ]);
    } catch {
      return false;
    } finally {
      if (deadline) clearTimeout(deadline);
    }
  }

  /**
   * Update session activity timestamp without retrieving full session
   * Silently ignores non-existent sessions
   */
  updateActivity(sessionId: string): void {
    const session = this.sessions.get(sessionId);
    if (session) {
      session.lastUsedAt = new Date();
    }
  }

  /**
   * Update session phase using the state machine.
   *
   * Uses the session state machine to validate transitions.
   * Invalid transitions are logged but don't crash - the phase
   * remains unchanged in that case.
   *
   * @param sessionId - Session ID
   * @param targetPhase - Desired phase to transition to
   * @returns true if transition was successful, false if invalid or session not found
   */
  setSessionPhase(sessionId: string, targetPhase: SessionPhase): boolean {
    const session = this.sessions.get(sessionId);
    if (!session) {
      return false;
    }

    const previousPhase = session.phase;
    const newPhase = transition(previousPhase, targetPhase, sessionId);

    // transition() returns the original phase if invalid
    if (newPhase === previousPhase && newPhase !== targetPhase) {
      // Invalid transition - phase wasn't changed
      return false;
    }

    session.phase = newPhase;
    return true;
  }

  /**
   * Check if a session can accept new instructions.
   *
   * @param sessionId - Session ID
   * @returns true if session exists and can accept instructions
   */
  canAcceptInstructions(sessionId: string): boolean {
    const session = this.sessions.get(sessionId);
    if (!session) {
      return false;
    }
    return !session.instructionInFlight && canAcceptInstructions(session.phase);
  }

  /**
   * Check if a session can transition to a target phase.
   *
   * @param sessionId - Session ID
   * @param targetPhase - Phase to check transition to
   * @returns true if the transition would be valid
   */
  canTransitionTo(sessionId: string, targetPhase: SessionPhase): boolean {
    const session = this.sessions.get(sessionId);
    if (!session) {
      return false;
    }
    return canTransition(session.phase, targetPhase);
  }

  /**
   * Increment instruction count for a session.
   * Called after each instruction execution for metrics tracking.
   */
  incrementInstructionCount(sessionId: string): void {
    const session = this.sessions.get(sessionId);
    if (session) {
      session.instructionCount++;
    }
  }

  /**
   * Get session info for status endpoints.
   * Returns a summary without exposing internal Playwright objects.
   *
   * Hardened assumptions:
   * - session.page is always defined per SessionState type, but we protect against
   *   edge cases where page might have been closed/detached unexpectedly
   * - page.url() can throw if page has navigated to an error state or been closed
   */
  getSessionInfo(sessionId: string): SessionInfo {
    return inspectSession(this.peekSession(sessionId));
  }

  /**
   * Reset session (navigate to about:blank, clear state)
   */
  async resetSession(sessionId: string): Promise<void> {
    const session = this.peekSession(sessionId);
    if (session.externalTarget) {
      throw new Error(
        'resetting an external target is refused; the target owner controls its browser state'
      );
    }
    if (session.phase !== 'resetting' && !canTransition(session.phase, 'resetting')) {
      throw new Error(`Cannot reset session while ${session.phase}`);
    }
    const pending = this.resettingSessions.get(sessionId);
    if (pending) return pending;
    // Reserve before recording flush or browser I/O can yield. Failed attempts
    // stay resetting and may be explicitly retried; closing remains terminal.
    session.phase = 'resetting';
    session.lastUsedAt = new Date();
    const reset = (async () => {
      if (session.instructionSettlement) await session.instructionSettlement;
      await resetSessionState(session);
      if (session.phase === 'resetting') session.phase = 'ready';
    })().finally(() => {
      this.resettingSessions.delete(sessionId);
    });
    this.resettingSessions.set(sessionId, reset);
    return reset;
  }

  /**
   * Close session and cleanup resources
   *
   * Hardened to be idempotent - safe to call concurrently from multiple sources
   * (e.g., explicit close and idle cleanup).
   */
  async closeSession(sessionId: string): Promise<SessionCloseResult> {
    const pending = this.closingSessions.get(sessionId);
    if (pending) return pending.result;
    const session = this.peekSession(sessionId);
    const previousPhase = session.phase;
    session.phase = 'closing';
    session.instructionInterrupted = session.instructionInFlight === true;

    const closing = (async (): Promise<SessionCloseResult> => {
      await safeInvoke(this.instrumentation.onSessionClose?.bind(this.instrumentation), {
        sessionId,
        executionId: session.spec.execution_id,
        leaseId: session.leaseId,
      });
      const startTime = Date.now();
      logger.info(scopedLog(LogContext.SESSION, 'closing'), { sessionId, previousPhase });
      try {
        // A reset may already own browser I/O. Join its settlement before disposal;
        // close can still recover a reset that failed partway through clearing.
        await this.resettingSessions.get(sessionId)?.catch(() => undefined);
        // Teardown interrupts an admitted browser operation at the active page
        // (or detaches an external target), then joins its uncertain receipt
        // before releasing the session lease.
        const videoPaths = await teardownSessionResources(session);
        this.sessions.delete(sessionId);
        this.browserManager.markPoolUsedNow();
        metrics.sessionDuration.observe(Date.now() - startTime);
        logger.info(scopedLog(LogContext.SESSION, 'closed'), {
          sessionId,
          cleanupDurationMs: Date.now() - startTime,
        });
        return { videoPaths, tracePath: session.tracePath, harPath: session.harPath };
      } catch (error) {
        logger.error(scopedLog(LogContext.SESSION, 'close failed; recovery ownership retained'), {
          sessionId,
          error: error instanceof Error ? error.message : String(error),
        });
        throw error;
      } finally {
        metrics.sessionCount.set({ state: 'active' }, this.getActiveSessionCount());
        metrics.sessionCount.set({ state: 'total' }, this.sessions.size);
        await this.closeQualificationDeviceIfIdle();
      }
    })().finally(() => {
      this.closingSessions.delete(sessionId);
    });
    this.closingSessions.set(sessionId, { session, result: closing });
    return closing;
  }

  /**
   * Get count of active sessions
   */
  private getActiveSessionCount(): number {
    return countActiveSessions(
      this.sessions.values(),
      this.config.session.idleTimeoutMs,
      Date.now(),
      isSessionActive
    );
  }

  /**
   * Cleanup idle sessions
   * The session manager owns idle classification and close retry ownership.
   */
  async cleanupIdleSessions(): Promise<void> {
    this.browserManager.updatePoolMetrics();
    const idleSessions = findIdleSessions(this.sessions, this.config.session.idleTimeoutMs);

    if (idleSessions.length > 0) {
      logger.info('session: cleaning up idle', {
        count: idleSessions.length,
        idleTimeoutMs: this.config.session.idleTimeoutMs,
      });

      const failures = await this.closeSessions(idleSessions);
      metrics.sessionCount.set({ state: 'idle' }, 0);
      if (failures.length) throw new AggregateError(failures, 'Idle session cleanup incomplete');
    }
    // A start may have borrowed a pooled browser but not created its context
    // yet. Keep the pool while a session or reserved operation owns that
    // startup window; contexts alone cannot represent this transient lease.
    if (this.sessions.size > 0 || this.reservedSessionStarts > 0) return;
    // Session cleanup owns the idle boundary. BrowserPool closes a process
    // only after every Playwright context is gone and the browser itself has
    // remained unused for the same interval; it never interrupts live work.
    await this.browserManager.recycleIdleBrowsers(this.config.session.idleTimeoutMs);
  }

  /**
   * Get all session IDs
   */
  getAllSessionIds(): string[] {
    return Array.from(this.sessions.keys());
  }

  /**
   * Get session count
   */
  getSessionCount(): number {
    return this.sessions.size;
  }

  /**
   * Get a summary of session statistics for observability.
   * Used by the /observability endpoint.
   */
  getSessionSummary(): SessionSummary {
    return summarizeSessions(this.sessions.values(), this.config, Date.now(), isSessionActive);
  }

  /**
   * Get detailed list of all sessions for observability/diagnostics.
   * Returns non-sensitive session metadata.
   */
  getSessionList(): SessionListEntry[] {
    return listSessions(this.sessions.values(), this.config, Date.now(), isSessionActive);
  }

  /** Attempt every selected close, keeping failed sessions owned. */
  private async closeSessions(sessionIds: string[]): Promise<unknown[]> {
    const results = await Promise.allSettled(sessionIds.map((id) => this.closeSession(id)));
    return results.flatMap((result) => (result.status === 'rejected' ? [result.reason] : []));
  }

  async shutdown(): Promise<void> {
    logger.info('session-manager: shutting down', { sessionCount: this.sessions.size });
    const failures = await this.closeSessions([...this.sessions.keys()]);
    try {
      await this.browserManager.shutdown();
      await this.closeQualificationDeviceIfIdle();
    } catch (error) {
      failures.push(error);
    }
    if (failures.length) throw new AggregateError(failures, 'Session manager shutdown incomplete');
    logger.info('session-manager: shutdown complete');
  }
}
