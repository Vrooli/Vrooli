import type { InstructionReceipts } from '../session/instruction-receipts';
import type { Page, BrowserContext, Browser, Frame } from 'playwright-core';
import type { RecordingPipelineManager } from '../recording';
import type { BrowserProfile } from './browser-profile';
import type { ServiceWorkerControl } from './service-worker';
import type { ServiceWorkerController } from '../service-worker';
import type { PerformanceTracer, AccessibilitySnapshotter } from '../tracing';
import type { AudioStrategy, HostAudioCapability } from '../session/audio';
import type { BrowserCaptureDeviceEvidence } from '../session/audio/device-evidence';
import type { DriverPageBindings } from '../session/page-bindings';
import type { EffectiveIdentityEvidence } from '../session/identity-evidence';
import type { AppMonitorTraceCapture } from '../tracing/app-monitor-capture';

export type ReuseMode = 'fresh' | 'clean' | 'reuse';
export type BrowserBackend = 'managed' | 'installed' | 'browserbase';

/** API-resolved browser permission subset enforced again inside the driver. */
export interface BrowserPermissionProfile {
  /** Persisted Agent Manager profile identity copied by the browser session owner. */
  profile_id?: string;
  profile_mode?: 'fresh' | 'isolated' | 'reuse' | 'user_attached' | 'remote';
  effect: 'observe' | 'act' | 'unrestricted';
  approval: 'none' | 'safety_pass' | 'every_action';
  require_approval_for?: 'control'[];
  url_allow?: string[];
  url_deny?: string[];
  control?: boolean;
  view?: boolean;
  /** Explicit authority for reading browser history. */
  history_read?: boolean;
  /** True only for a managed session admitted to install scenario-built extensions. */
  extension_install?: boolean;
  /** True only for a managed session admitted to load an allowlisted extension. */
  extension_load?: boolean;
  /** True only for a managed session admitted to inspect extension metadata. */
  extension_access?: boolean;
  /** Explicit, narrow permission for App Monitor's fixed scalar metrics. */
  app_monitor_metrics?: boolean;
  /** Explicit, bounded permission for App Monitor's fixed sanitized trace. */
  app_monitor_trace?: boolean;
  app_monitor_trace_max_duration_ms?: number;
  app_monitor_trace_max_bytes?: number;
  /** Explicit extension IDs and permission/host match patterns approved for this lease. */
  extension_permissions?: Record<string, string[]>;
  /** Explicit Agent Manager run grant for microphone qualification. */
  audio_mode?: 'fake_microphone' | 'pipewire_qualification';
  /** Go time.Duration is encoded as integer nanoseconds. */
  max_duration?: number;
  max_actions?: number;
}

export interface SessionSpec {
  journey?: import('../session/journey').JourneyCapture;
  execution_id: string;
  workflow_id: string;
  viewport: {
    width: number;
    height: number;
  };
  reuse_mode: ReuseMode;
  /** Trusted BAS-selected launch backend; installed requires configured executable path. */
  browser_backend?: BrowserBackend;
  hosted_endpoint?: string;
  /** Stable BAS session-profile identity/revision; prevents cross-profile pooling. */
  session_profile_version?: string;
  /** Immutable permission contract admitted for this session lease. */
  permission_profile?: BrowserPermissionProfile;
  /** First-party release digests for the private managed workspace only. */
  workspace_extensions?: Record<string, string>;
  /** Preview bitmap scale, retained for this admitted lease. Defaults to CSS pixels. */
  frame_scale?: 'css' | 'device';
  /** Resolved preview stream configuration admitted with the current lease. */
  frame_streaming?: {
    stream_kind?: 'execution' | 'recording';
    url: string;
    quality?: number;
    fps?: number;
  };
  base_url?: string;
  labels?: Record<string, string>;
  required_capabilities?: {
    tabs?: boolean;
    iframes?: boolean;
    uploads?: boolean;
    downloads?: boolean;
    har?: boolean;
    video?: boolean;
    tracing?: boolean;
    /** CDP performance trace + web-vitals capture (Tier 0). */
    performance_trace?: boolean;
    /** CDP accessibility-tree snapshot capture. */
    accessibility?: boolean;
    viewport_width?: number;
    viewport_height?: number;
  };
  artifact_paths?: {
    root?: string;
    video_dir?: string;
    har_path?: string;
    trace_path?: string;
    /** Directory the perf trace + web-vitals JSON are written to. */
    perf_dir?: string;
    /** Directory the accessibility.json snapshot is written to. */
    accessibility_dir?: string;
  };
  // Browser context configuration
  user_agent?: string;
  locale?: string;
  timezone?: string;
  geolocation?: {
    latitude: number;
    longitude: number;
    accuracy?: number;
  };
  permissions?: string[];
  /**
   * Deterministic fake media devices for this session.
   * Chromium serves fake capture devices process-wide, so the driver pools a
   * dedicated browser instance per distinct microphone WAV path.
   */
  fake_media?: {
    /** Absolute WAV path used as the fake microphone capture source. */
    microphone_wav?: string;
  };
  /** Optional inter-clip pause for host-device qualification playback. */
  audio_playback_pause_ms?: number;
  /** Optional delay before host-device qualification playback begins. */
  audio_playback_start_delay_ms?: number;
  /** Create host playback control without emitting audio until restart is called. */
  audio_playback_defer_start?: boolean;
  /** Opt this session into the user-owned PipeWire capture qualification device. */
  audio_device_evidence?: boolean;
  storage_state?: Awaited<ReturnType<BrowserContext['storageState']>>;
  /**
   * Service worker control configuration.
   * Controls how service workers are managed during the session.
   * Defaults to 'allow' mode if not specified.
   */
  service_worker_control?: ServiceWorkerControl;
  // Legacy signal-adjustment and interaction-timing configuration. No
  // site-specific detection or access outcome is implied.
  browser_profile?: BrowserProfile;
  /**
   * Optional controlled Electron target supplied by scenario-to-desktop.
   * Target-backed sessions attach to the existing renderer and never launch
   * or terminate the desktop application.
   */
  app_target?: AppTargetSpec;
  /** Run-bound identity used to prove the Electron session belongs to one cell. */
  validation_context?: ValidationContextSpec;
}

export interface ValidationContextSpec {
  context_id: string;
  scenario_name: string;
  artifact_digest: string;
  target_id: string;
  workflow_id: string;
  profile_id: string;
  isolation_lease_id: string;
}

export type AppTargetKind = 'electron' | 'android-webview';

export interface AppTargetSpec {
  target_kind?: AppTargetKind;
  target_id: string;
  cdp_endpoint: string;
  renderer_id: string;
  renderer_url: string;
  renderer_title?: string;
  scenario_name: string;
  artifact_digest: string;
  context_id: string;
  cdp_transport: 'loopback-authenticated' | 'bridge-authenticated';
  download_path?: string;
  test_database_root?: string;
}

/**
 * Session lifecycle phases.
 * These phases represent the high-level state of a session and are exposed
 * in API responses and logs for observability.
 *
 * ## STATE MACHINE
 *
 * ```
 *                          ┌─────────────────────────────────────┐
 *                          │                                     │
 *    startSession()        │       NORMAL OPERATION              │
 *         │                │                                     │
 *         ▼                │   ┌────────────────────────────┐    │
 *  ┌──────────────┐        │   │                            │    │
 *  │ initializing │────────┼──▶│           ready            │◀───┼────┐
 *  └──────────────┘        │   │                            │    │    │
 *                          │   └─────────┬──────────────────┘    │    │
 *                          │             │                       │    │
 *                          │   runInstruction()    startRecording()   │
 *                          │             │                       │    │
 *                          │             ▼                       │    │
 *                          │   ┌────────────────┐               │    │
 *                          │   │   executing    │───────────────┼────┘
 *                          │   │                │  instruction  │ (completes)
 *                          │   │ (one at a time │    done       │
 *                          │   │  per session)  │               │
 *                          │   └────────────────┘               │
 *                          │                                     │
 *                          │   ┌────────────────┐               │
 *              ┌───────────┼──▶│   recording    │───────────────┼────┐
 *              │           │   │                │  stopRecording()   │
 *  startRecording()        │   │ (captures user │               │    │
 *              │           │   │    actions)    │               │    │
 *              │           │   └────────────────┘               │    │
 *              │           │                                     │    │
 *              │           └─────────────────────────────────────┘    │
 *              │                                                      │
 *              └──────────────────────────────────────────────────────┘
 *
 *    resetSession()               closeSession()
 *         │                            │
 *         ▼                            ▼
 *  ┌──────────────┐            ┌──────────────┐
 *  │  resetting   │            │   closing    │
 *  │              │            │              │
 *  │ (clears      │            │ (frees       │
 *  │  state)      │────────▶   │  resources)  │
 *  └──────────────┘  done      └──────────────┘
 *                       │
 *                       ▼
 *                     ready
 * ```
 *
 * ## TRANSITION RULES
 *
 * | From         | To          | Trigger                    | Concurrency      |
 * |--------------|-------------|----------------------------|------------------|
 * | initializing | ready       | Browser context created    | N/A              |
 * | ready        | executing   | POST /session/:id/run      | One at a time    |
 * | executing    | ready       | Instruction completes      | Automatic        |
 * | ready        | recording   | POST /record/start         | -                |
 * | recording    | ready       | POST /record/stop          | -                |
 * | executing    | recording   | If recording was active    | Restores state   |
 * | any          | resetting   | POST /session/:id/reset    | -                |
 * | resetting    | ready       | Reset completes            | Automatic        |
 * | any          | closing     | POST /session/:id/close    | Terminal         |
 *
 * ## CONCURRENCY RULES
 *
 * - Only ONE instruction can execute at a time per session
 * - Concurrent instruction attempts return 409 Conflict
 * - Recording mode allows streaming but blocks instruction execution
 *
 * ## RELATIONSHIP TO RECORDING PIPELINE STATE
 *
 * The `recording` phase here is an **API-level** indicator that the session is in record mode.
 * Internally, recording uses a separate state machine (`RecordingPipelinePhase`) with 8 phases
 * for tracking infrastructure health (initializing, verifying, ready, starting, capturing, etc.).
 *
 * **Why two state machines?**
 * - SessionPhase is for external consumers (UI, API clients) - simplified 6-phase view
 * - RecordingPipelinePhase is for internal infrastructure - detailed 8-phase view
 * - This separation allows recording infrastructure to fail/recover without affecting API state
 *
 * **Synchronization pattern** (query at boundaries):
 * When determining session phase, code queries the pipeline manager:
 * ```typescript
 * const phase = session.pipelineManager?.isRecording() ? 'recording' : 'ready';
 * ```
 *
 * @see RecordingPipelinePhase in recording/state-machine.ts for infrastructure-level phases
 * @see RecordingPipelineManager in recording/pipeline-manager.ts for recording orchestration
 *
 * Phase meanings:
 * - 'initializing': Session is being created, browser context not yet ready
 * - 'ready': Session is ready to accept instructions
 * - 'executing': An instruction is currently running
 * - 'recording': Record mode is active, capturing user actions
 * - 'resetting': Session state is being reset (clearing cookies, storage, etc.)
 * - 'closing': Session is being torn down, resources being freed
 */
export type SessionPhase =
  | 'initializing'
  | 'ready'
  | 'executing'
  | 'recording'
  | 'resetting'
  | 'closing';

export interface SessionState {
  journey?: import('../session/journey').JourneyObserver;
  beforeSimulatedStep?: import('../session/simulation').RunSimulation;
  protectedConfirmedDocument?: import('../routes/record-mode/recording-navigation').BrowserDocumentBinding;
  protectedDocumentBinding?: import('../routes/record-mode/recording-navigation').BrowserDocumentBinding;
  protectedSubmission?: {
    in_flight: boolean;
    consumed: boolean;
    pre_submit_document_id: string;
    pre_submit_origin: string;
    outcome?: 'submitted' | 'uncertain' | 'refused';
  };
  protectedExpiresAt?: number;
  id: string;
  /** An admitted instruction remains reserved until its promise settles, even
   * if reset/close changes the lifecycle phase in the meantime. */
  instructionInFlight?: boolean;
  /** Serializes extension lifecycle operations with browser instructions. */
  extensionOperationInFlight?: boolean;
  /** Lifecycle teardown joins this before mutating or disposing browser state. */
  instructionSettlement?: Promise<void>;
  /** True when close interrupted an admitted operation; its effect is uncertain. */
  instructionInterrupted?: boolean;
  /** Successful teardown stages survive a failed close for explicit retry. */
  closeProgress?: { completed: Set<string>; videoPaths: Map<number, string> };
  /** Immutable execution that acquired the current lease. Never rewrite this
   * while the lease is active; a later execution receives a new lease. */
  ownerExecutionId: string;
  leaseId: string;
  leaseReleasedAt?: Date;
  browser: Browser;
  /** Identity facts captured by the owner before target navigation. */
  identityEvidence?: EffectiveIdentityEvidence;
  /** True only for a session attached to a controlled external target. */
  externalTarget?: boolean;
  /** Audio delivery evidence selected for this session. */
  audioStrategy?: AudioStrategy;
  audioCapability?: HostAudioCapability;
  /** Metadata-only host-device qualification returned at session start. */
  audioDeviceEvidence?: BrowserCaptureDeviceEvidence;
  /** Stops the session-owned host-device corpus playback loop. */
  audioPlaybackStop?: () => Promise<void>;
  /** Restarts the session-owned host-device corpus playback loop. */
  audioPlaybackRestart?: () => Promise<void>;
  /** Returns a playback failure observed after session creation, if any. */
  audioPlaybackFailure?: () => string | undefined;
  context: BrowserContext;
  readTransfers?: ReturnType<typeof import('../session/transfer-meter').monitorTransfers>;
  /** Imported and visited origins whose browser state an explicit reset must clear. */
  storageOrigins: Set<string>;
  page: Page;
  spec: SessionSpec;
  createdAt: Date;
  lastUsedAt: Date;
  tracing: boolean;
  video: boolean;
  harPath?: string;
  tracePath?: string;
  videoDir?: string;

  /**
   * Current session lifecycle phase.
   * Used for observability and debugging - exposed in status endpoints and logs.
   */
  phase: SessionPhase;

  /**
   * Count of instructions executed in this session.
   * Useful for tracking session activity and debugging.
   */
  instructionCount: number;

  // Frame navigation stack (for frame-switch)
  frameStack: Frame[];

  /** SessionManager-owned runtime page stack and driver identity bindings. */
  pageBindings: DriverPageBindings;
  /** Short-lived, current-page targets emitted only by the Broker accessibility observer. */
  accessibilityReferenceTargets?: Map<
    string,
    {
      selector: string;
      pageId: string;
      url: string;
      expiresAt: number;
      role?: string;
      name?: string;
    }
  >;

  /** Installed only for leases that use the typed network action. */
  networkMocks?: import('../session/network-mocks').NetworkMocks;

  /**
   * Recording pipeline manager for this session.
   * Manages recording state via unified state machine.
   * Single source of truth for all recording operations.
   */
  pipelineManager?: RecordingPipelineManager;

  /**
   * Cleanup function for page lifecycle listeners.
   * Called when recording stops to remove event handlers.
   */
  pageLifecycleCleanup?: () => void;

  /**
   * Lifecycle owner for background AI navigation. Reset and close must invoke
   * and await this hook before mutating or disposing any session page.
   */
  aiNavigationCleanup?: () => Promise<void>;

  /** Bounded receipts and monotonic highwater owned by this lease. */
  instructionReceipts?: InstructionReceipts;
  lastInstructionSequence: number;

  /**
   * Service worker controller for this session.
   * Manages CDP-based service worker monitoring and control.
   */
  serviceWorkerController?: ServiceWorkerController;

  /**
   * Performance tracer for this session, present only when the session was
   * started with required_capabilities.performance_trace. Started after the
   * page is created (before navigation) and stopped at session close, where
   * it writes the CDP trace + web-vitals JSON into the perf artifact dir.
   */
  perfTracer?: PerformanceTracer;
  /** One-shot, caller-authorized App Monitor trace capture. */
  appMonitorTraceCapture?: {
    id: string;
    pageId: string;
    phase: 'starting' | 'ready' | 'finishing';
    owner: Promise<AppMonitorTraceCapture>;
  };

  /**
   * Accessibility snapshotter for this session, present only when the session
   * was started with required_capabilities.accessibility. Unlike the perf
   * tracer it holds no session-spanning state — it is stored at start so its
   * output dir + the capability gate are available at close, where it captures
   * the AX tree from the final settled page (the same point the final
   * screenshot fires) and writes accessibility.json.
   */
  accessibilitySnapshotter?: AccessibilitySnapshotter;
}

export interface SessionCloseResult {
  journey?: import('../session/journey').Observation;
  videoPaths: string[];
  tracePath?: string;
  harPath?: string;
}

export interface SessionMetrics {
  totalSessions: number;
  activeSessions: number;
  idleSessions: number;
  avgSessionDuration: number;
  peakSessions: number;
}

/** API-resolved session configuration bound to the lease admitted for a start. */
export type SessionOptions = Omit<
  SessionSpec,
  'execution_id' | 'workflow_id' | 'frame_scale' | 'frame_streaming'
> & {
  frame_scale: 'css' | 'device';
  frame_streaming?: {
    stream_kind?: 'execution' | 'recording';
    url: string;
    quality?: number;
    fps?: number;
  };
};

export interface StartSessionRequest {
  execution_id: string;
  workflow_id: string;
  session_options: SessionOptions;
}

/**
 * Describes what determined the actual viewport dimensions.
 * This attribution helps users understand why dimensions may differ from requested.
 */
export type ViewportSource =
  | 'requested' // Used the UI-requested dimensions
  | 'fingerprint' // Browser profile fingerprint override
  | 'fingerprint_partial' // Fingerprint set one dimension, requested used for other
  | 'default'; // Fallback defaults used

/**
 * Actual viewport with source attribution.
 * Includes the dimensions and explanation of what determined them.
 */
export interface ActualViewportResponse {
  width: number;
  height: number;
  /** What determined these dimensions */
  source: ViewportSource;
  /** Human-readable explanation of why this source was used */
  reason: string;
}

export interface StartSessionResponse {
  journey?: import('../session/journey').JourneyCapture;
  /** Confirmed only once Chromium has applied the requested conditions. */
  simulation?: BrowserProfile['simulation'];
  /** Registered browser page selected at session admission. */
  active_page_id: string;
  last_instruction_sequence: number;
  session_id: string;
  /** Opaque token required to release or close this execution's lease. */
  lease_id: string;
  /** Session phase after creation (always 'ready' for new sessions) */
  phase: SessionPhase;
  /** ISO 8601 timestamp when session was created */
  created_at: string;
  /** Whether this was a reused session (only true if reuse_mode != 'fresh' and match found) */
  reused?: boolean;
  /**
   * Actual viewport dimensions applied by Playwright with source attribution.
   * May differ from requested dimensions due to browser profile fingerprint overrides.
   */
  actual_viewport?: ActualViewportResponse;
  /** Owner-observed identity properties from the fresh, pre-navigation context. */
  identity_evidence?: EffectiveIdentityEvidence;
  /** Present only for the opt-in PipeWire host-device qualification lane. */
  audio_device_evidence?: BrowserCaptureDeviceEvidence;
}

export interface CloseSessionRequest {
  execution_id: string;
  lease_id: string;
}

/**
 * Response from updating session viewport dimensions.
 */
export interface UpdateViewportResponse {
  /** Success status */
  success: boolean;
  /**
   * Actual viewport dimensions after update with source attribution.
   * This is what Playwright is actually using, which may differ from requested
   * dimensions due to constraints or browser profile settings.
   */
  actual_viewport: ActualViewportResponse;
}

/**
 * Health check component status
 */
export interface HealthCheck {
  /** pass: healthy, fail: unhealthy */
  status: 'pass' | 'fail';
  /** Human-readable status message */
  message: string;
  /** Actionable hint for operators when status is 'fail' */
  hint?: string;
}

/**
 * Health endpoint response
 *
 * Semantic meaning:
 * - status='ok' + ready=true: Accept traffic, fully operational
 * - status='degraded' + ready=false: Functional but with issues
 * - status='error': Critical failure, do not route traffic
 */
export interface HealthResponse {
  /** Overall health: ok (healthy), degraded (issues), error (critical) */
  status: 'ok' | 'degraded' | 'error';
  /** True when driver is ready to accept new sessions */
  ready: boolean;
  /** ISO 8601 timestamp of health check */
  timestamp: string;
  /** Number of active sessions */
  sessions: number;
  /** Number of sessions with active recording */
  active_recordings?: number;
  /** Playwright driver release, distinct from the Chromium version. */
  driver_version?: string;
  /** Immutable lifecycle runtime artifact identity when selected. */
  runtime_release_id?: string;
  runtime_release_operation_id?: string;
  /** Lifecycle start operation whose selected runtime this process serves. */
  start_operation_id?: string;
  /** Lifecycle build identity injected into this process. */
  build_identity?: string;
  /** Browser subsystem health */
  browser?: {
    healthy: boolean;
    /** `reported` means version/family came from a currently connected browser. */
    runtime_identity_status?: 'reported' | 'unavailable';
    family?: 'chromium';
    version?: string;
    /** Where the pooled managed browser's executable came from. */
    executable_source?: 'configured' | 'system_chrome' | 'bundled';
    /** Absolute launch path for the pooled managed browser; absent for the bundled browser. */
    executable?: string;
    error?: string;
  };
  /** Server uptime in milliseconds */
  uptime_ms?: number;
  /** Individual component checks for debugging */
  checks?: {
    browser: HealthCheck;
    sessions: HealthCheck;
    recordings: HealthCheck;
  };
}
