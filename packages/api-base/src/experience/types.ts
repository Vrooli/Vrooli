/**
 * Experience telemetry contract.
 *
 * Local-only interaction telemetry for scenario UIs. The event vocabulary is
 * deliberately close to Browser Automation Studio's recorded actions so a
 * session can be read by the same reasoning that reads a BAS recording, and so
 * a frequently observed flow can later be promoted into a workflow.
 *
 * Nothing here records input values, clipboard contents, IP addresses, or user
 * agents. Identity is the semantic element (test id / role / accessible name),
 * not the person.
 */

/** Wire version for the browser -> server batch envelope. */
export const EXPERIENCE_PROTOCOL_VERSION = 1

/** Attribute that marks the injected agent script and makes injection idempotent. */
export const EXPERIENCE_AGENT_ATTRIBUTE = 'data-vrooli-experience'

/** Default paths. Kept in one place so the injector, router, and docs agree. */
export const EXPERIENCE_DEFAULTS = {
  assetPath: '/__vrooli/experience/agent.js',
  ingestPath: '/__vrooli/experience/events',
  statusPath: '/__vrooli/experience/status',
  maxBodyBytes: 256 * 1024,
  maxEventsPerBatch: 250,
  maxEventsPerSession: 5000,
  /** Long idle gaps are not credited as time spent using the interface. */
  maxIdleGapMs: 5 * 60 * 1000,
  maxAgeDays: 30,
  maxSessions: 500,
  sample: 1,
  flushIntervalMs: 2500,
  batchSize: 20,
} as const

/** A stable reference to the element a user acted on. */
export interface ExperienceElementRef {
  /** Value of the nearest `data-testid`, when present. */
  testId?: string
  /** Explicit or implicit ARIA role. */
  role?: string
  /** Accessible-name approximation, capped in length. Never an input value. */
  name?: string
  /** Lower-case tag name. */
  tag: string
  /** Structural fallback selector, capped in length. */
  path: string
  /** Short grouping fingerprint over role/name/testId/path. */
  fp: string
  /** Nearest declared experience region, when annotated. */
  region?: string
  /** Nearest declared experience surface, when annotated. */
  surface?: string
  /** Whether the element was disabled at interaction time. */
  disabled?: boolean
  /** Viewport-relative bounding box, rounded to whole pixels. */
  rect?: { x: number; y: number; width: number; height: number }
  /** Whether any part of the element was inside the viewport. */
  inViewport?: boolean
}

export interface ExperiencePointerRef {
  x: number
  y: number
}

/** Pointer-derived hesitation features. Raw movement is never stored. */
export interface ExperiencePointerFeatures {
  /** Distance travelled in the second before the action. */
  travelPx: number
  /** Direction reversals over 90 degrees with a meaningful segment. */
  reversals: number
  /** Pixels per millisecond over the sampled window. */
  speedPxPerMs: number
}

interface ExperienceEventBase {
  /** Event type discriminator. */
  type: string
  /** Epoch milliseconds at capture time. */
  ts: number
  /** Monotonic per-session sequence number. */
  seq: number
}

export interface ExperienceSessionStartEvent extends ExperienceEventBase {
  type: 'session_start'
  route: string
  viewport: { width: number; height: number; dpr: number }
  reducedMotion: boolean
  theme: 'light' | 'dark' | 'unknown'
  /** Frame position. Same-origin frames share sessionStorage and therefore the session id. */
  frame: { depth: number; top: boolean }
  /** `navigator.webdriver`; true for a browser an automation driver owns. */
  automation?: boolean
}

export interface ExperienceSessionEndEvent extends ExperienceEventBase {
  type: 'session_end'
  activeMs: number
  reason: 'hidden' | 'unload' | 'disabled' | 'manual'
}

export interface ExperienceRouteEvent extends ExperienceEventBase {
  type: 'route'
  route: string
  from?: string
  via: 'load' | 'push' | 'replace' | 'pop' | 'hash'
  /** Deepest scroll position reached on the route being left, 0..1. */
  scrollDepth?: number
}

export interface ExperienceActionEvent extends ExperienceEventBase {
  type: 'action'
  action: 'click' | 'keyboard' | 'submit' | 'change'
  element: ExperienceElementRef
  cursor?: ExperiencePointerRef
  /** Milliseconds the pointer rested on the element before activating it. */
  hoverMs?: number
  pointer?: ExperiencePointerFeatures
  /** Milliseconds since the previous event; filled in by analysis, not capture. */
  gapMs?: number
}

export interface ExperienceKeyEvent extends ExperienceEventBase {
  type: 'key'
  /** Navigation/shortcut category only. Printable characters are never sent. */
  key: string
  element?: ExperienceElementRef
}

export interface ExperienceFieldEvent extends ExperienceEventBase {
  type: 'field'
  phase: 'focus' | 'blur'
  field: {
    type: string
    name: string
    sensitive: boolean
    /** Present on blur. */
    durationMs?: number
    /** Whether the field's value changed. Values are never captured. */
    edited?: boolean
  }
}

export type ExperienceFrictionKind =
  | 'dead_click'
  | 'rage_click'
  | 'repeated_action'
  | 'message_flag'
  | 'leave_and_return'
  | 'pointer_agitation'
  | 'text_selection'
  | 'error_frustration'
  | 'dismiss'
  | 'undo'
  | 'backtrack'
  | 'truncated'

export interface ExperienceFrictionEvent extends ExperienceEventBase {
  type: 'friction'
  kind: ExperienceFrictionKind
  element?: ExperienceElementRef
  route?: string
  detail?: Record<string, unknown>
}

export interface ExperienceErrorEvent extends ExperienceEventBase {
  type: 'error'
  kind: 'error' | 'unhandledrejection'
  /** Allowlisted exception class. Free-form exception text is never retained. */
  message: string
  source?: string
  line?: number
}

export interface ExperiencePerformanceEvent extends ExperienceEventBase {
  type: 'performance'
  route: string
  metrics: {
    ttfbMs?: number
    domContentLoadedMs?: number
    loadMs?: number
    lcpMs?: number
    cls?: number
    longTasks?: number
    longTaskMs?: number
  }
}

export interface ExperienceVisibilityEvent extends ExperienceEventBase {
  type: 'visibility'
  state: 'visible' | 'hidden'
}

/**
 * A text highlight. Only the length is stored: the selected text itself can
 * contain anything the operator was reading, so it never leaves the page.
 */
export interface ExperienceSelectEvent extends ExperienceEventBase {
  type: 'select'
  /** Trimmed character count, not the text. */
  length: number
  /** The selection sits inside an alert/live region. */
  inAlert: boolean
  /**
   * The selection sits inside a warning/error message surface. The operator
   * uses this deliberately to point at a message that is wrong or inadequate.
   */
  inMessage?: boolean
  element?: ExperienceElementRef
}

/** A scrollable region movement. Text is never stored. */
export interface ExperienceScrollEvent extends ExperienceEventBase {
  type: 'scroll'
  container?: ExperienceElementRef
  scrollTop: number
  scrollHeight: number
  clientHeight: number
  /** scrollTop / (scrollHeight - clientHeight), 0..1. */
  ratio: number
}

/**
 * Explicit UI state the DOM cannot express, such as a scroll restore outcome or
 * a persisted view mode. Values are scalars; never send input text.
 */
export interface ExperienceSignalEvent extends ExperienceEventBase {
  type: 'signal'
  name: string
  detail?: Record<string, string | number | boolean>
}

/** An alert or live region appearing or disappearing. Text is never stored. */
export interface ExperienceAlertEvent extends ExperienceEventBase {
  type: 'alert'
  state: 'shown' | 'hidden'
  /** Character count of the alert text, not the text. */
  textLength: number
  /** Present on `hidden`. */
  visibleMs?: number
  element?: ExperienceElementRef
}

export type ExperienceEvent =
  | ExperienceSessionStartEvent
  | ExperienceSessionEndEvent
  | ExperienceRouteEvent
  | ExperienceActionEvent
  | ExperienceKeyEvent
  | ExperienceFieldEvent
  | ExperienceFrictionEvent
  | ExperienceErrorEvent
  | ExperiencePerformanceEvent
  | ExperienceVisibilityEvent
  | ExperienceSelectEvent
  | ExperienceAlertEvent
  | ExperienceScrollEvent
  | ExperienceSignalEvent

/**
 * One append-only line in a session file. The server stamps `scenario` and
 * `receivedAt`; the browser cannot spoof either.
 */
export interface ExperienceBatch {
  v: typeof EXPERIENCE_PROTOCOL_VERSION
  sessionId: string
  scenario: string
  receivedAt: number
  build?: string
  /** Hash of the capture agent that produced this batch, server-stamped. */
  agent?: string
  /** The browser reported that an automation driver owns it. */
  automation?: boolean
  events: ExperienceEvent[]
}

/** Operator-facing configuration for local experience telemetry. */
export interface ExperienceTelemetryOptions {
  /** Force on/off. Defaults to the environment rule in `resolveExperienceTelemetry`. */
  enabled?: boolean
  /** Exact served build identity. Defaults to VROOLI_BUILD_IDENTITY. */
  build?: string
  /** Session directory. Defaults to ~/.vrooli/experience/sessions/<scenario>. */
  dataDir?: string
  /** Agent bundle to serve. Defaults to this package's dist copy; tests override it. */
  assetFile?: string
  /** URL path for the browser agent module. */
  assetPath?: string
  /** URL path for batched event ingestion. */
  ingestPath?: string
  /** URL path for a local status probe. */
  statusPath?: string
  /** Fraction of sessions to record, 0..1. */
  sample?: number
  /** Include accessible control names in captured events. */
  captureLabels?: boolean
  /** Collect navigation/timing/long-task metrics. */
  performance?: boolean
  /** Maximum accepted request body for ingestion. */
  maxBodyBytes?: number
  /** Per-session event cap enforced by the browser. */
  maxEventsPerSession?: number
  /** Delete session files older than this. */
  maxAgeDays?: number
  /** Keep at most this many session files per scenario. */
  maxSessions?: number
  /** Record requests whose Host is not loopback (for phone/tunnel testing). */
  allowRemoteHosts?: boolean
  /** Extra hostnames treated as local, e.g. `*.mydevdomain.com` behind a local tunnel. */
  localHosts?: string[]
  /** Query keys and exact values safe to retain in route labels. */
  routeParams?: Record<string, string[]>
  /** Log injection and ingestion decisions. */
  verbose?: boolean
  /** Programmatic policy override; wins over the policy file. */
  policy?: ExperiencePolicy
  /** Policy file path; `false` disables policy-file lookup. */
  policyFile?: string | false
}

/**
 * Per-scenario policy, read from `.vrooli/experience.json` (or
 * `VROOLI_EXPERIENCE_POLICY`). Use it to opt a scenario out or tune sampling
 * without changing every start command.
 */
export interface ExperiencePolicy {
  enabled?: boolean
  sample?: number
  captureLabels?: boolean
  performance?: boolean
  allowRemoteHosts?: boolean
  localHosts?: string[]
  /** Query keys and exact values safe to retain in route labels. */
  routeParams?: Record<string, string[]>
  /** Finite semantic operation labels the scenario allows in task reports. */
  taskOperations?: string[]
  maxAgeDays?: number
  maxSessions?: number
  /**
   * Capabilities the scenario expects an operator to use. The analyzer reports
   * one that is never exercised, so an alternative path that exists but is not
   * discovered becomes visible instead of silently unused.
   */
  capabilities?: ExperienceCapabilityDeclaration[]
}

export interface ExperienceCapabilityDeclaration {
  id: string
  label?: string
  /** Match by the control's `data-testid`. */
  testId?: string
  /** Match by the accessible name. */
  name?: string
}

export interface ExperienceCapabilityMetric {
  id: string
  label?: string
  testId?: string
  name?: string
  /** Number of observed clicks on the matching control. */
  exercised: number
  state: 'exercised' | 'unobserved' | 'insufficient-evidence'
}

/** Fully resolved telemetry settings for a running server. */
export interface ResolvedExperienceTelemetry {
  enabled: boolean
  source: string
  scenario: string
  build?: string
  dataDir: string
  assetFile?: string
  /** Hash identity of the exact browser capture agent served by this server. */
  captureAgent?: string
  assetPath: string
  ingestPath: string
  statusPath: string
  sample: number
  captureLabels: boolean
  performance: boolean
  maxBodyBytes: number
  maxEventsPerBatch: number
  maxEventsPerSession: number
  maxAgeDays: number
  maxSessions: number
  allowRemoteHosts: boolean
  /**
   * Extra hostnames treated as the operator's own surface. Supports an exact
   * host or a `*.suffix` pattern. Only honoured when the TCP peer is loopback,
   * so a proxy or tunnel on this machine still counts as local.
   */
  localHosts: string[]
  /** Query keys and exact values safe to retain in route labels. */
  routeParams: Record<string, string[]>
  verbose: boolean
}

/** Shape the browser posts. Scenario identity is server-owned. */
export interface ExperienceBatchRequest {
  v: number
  sessionId: string
  build?: string
  automation?: boolean
  events: ExperienceEvent[]
}

export interface ExperienceSession {
  id: string
  scenario: string
  build?: string
  /** Distinct capture agents that produced batches in this session. */
  agents?: string[]
  /** At least one batch predates capture-agent stamping. */
  agentUntracked?: boolean
  /** The browser reported an automation driver. */
  automation?: boolean
  startedAt: number
  endedAt: number
  events: ExperienceEvent[]
}

export interface ExperienceTotals {
  sessions: number
  events: number
  actions: number
  /** Estimated engaged time; visible idle gaps are capped at maxIdleGapMs. */
  activeMs: number
  /** Time the tab spent hidden. */
  awayMs: number
  /** Number of hidden -> visible transitions. */
  returns: number
  /** Sessions excluded from the metrics because an automation driver owned the browser. */
  automationSessions: number
  medianSessionMs: number
  /** Median estimated engaged time per session after idle-gap caps. */
  medianActiveMs?: number
  routes: number
}

export interface ExperienceRouteMetric {
  route: string
  visits: number
  /** Estimated engaged time on the route; long idle gaps are capped. */
  dwellMs: number
  medianDwellMs: number
  firstActionMs: number | null
  actionsPerVisit: number
  scrollDepth: number | null
  /** Times the operator hid the tab and came back while this route was current. */
  returns: number
  /** Total hidden time attributed to this route. */
  awayMs: number
  /** Median hidden time per return, or null when the route had no returns. */
  medianAwayMs: number | null
}

export interface ExperienceControlMetric {
  fp: string
  testId?: string
  name?: string
  role?: string
  count: number
  medianHoverMs: number | null
  medianGapMs: number | null
  friction: number
}

export interface ExperienceFlowMetric {
  id: string
  steps: string[]
  count: number
  medianDurationMs: number
  totalDurationMs: number
}

export interface ExperienceTaskMetric {
  /** Scenario-owned, finite operation label. */
  operation: string
  starts: number
  linkedJobs: number
  finished: number
  medianDurationMs: number | null
  totalDurationMs: number
  backendMeasured: number
  medianBackendDurationMs: number | null
  medianUiOverheadMs: number | null
  outcomes: Array<{ status: string; count: number }>
}

export interface ExperienceFrictionMetric {
  kind: string
  count: number
  routes: Array<{ route: string; count: number }>
  elements: Array<{ fp: string; testId?: string; name?: string; role?: string; tag?: string; count: number; interactive?: boolean }>
}

export interface ExperienceFieldMetric {
  name: string
  type: string
  focuses: number
  medianDurationMs: number
  editRate: number
  abandonmentRate: number
}

export interface ExperienceAlertMetric {
  route: string
  /** Alert/live-region appearances on this route. */
  count: number
  /** Median time the alert stayed visible. */
  medianVisibleMs: number | null
  /** Friction signals recorded while an alert was visible. */
  friction: number
  /** Text selections recorded while an alert was visible. */
  selections: number
}

export interface ExperienceJourneyDiff {
  journeyId: string
  title: string
  declaredPages: string[]
  sessionsMatched: number
  coverage: number
  medianDurationMs: number | null
  friction: number
}

export interface ExperienceRecommendation {
  id: string
  severity: 'high' | 'medium' | 'low'
  title: string
  evidence: string
  suggestion: string
}

export interface ExperienceFrictionReport {
  schemaVersion: 'experience-friction-report/v1'
  scenario: string
  generatedAt: string
  window: { from: string | null; to: string | null; sessions: number }
  /** Distinct served build identities observed in the window. */
  builds: string[]
  /** Distinct capture-agent identities observed in the window. */
  agents?: string[]
  /** Whether every batch can be tied to one capture agent. */
  captureAgent?: 'uniform' | 'mixed' | 'untracked'
  /** True when automation sessions were included in every metric. */
  automationIncluded?: boolean
  /** Per-session provenance only; never includes raw interaction events. */
  sessionRefs?: Array<{
    id: string
    build: string | null
    startedAt: string
    endedAt: string
    /** Observed actions in this session. */
    actions?: number
    /** Hidden -> visible cycles in this session. */
    returns?: number
    /** Foreground time, excluding hidden time. */
    activeMs?: number
    /** How the session was attributed when the report was generated. */
    attribution?: 'human' | 'non-automated' | 'automation' | 'unknown'
    /** Capture agent hash, or null when the session predates agent tracking. */
    agent?: string | null
  }>
  /** sha256 over the canonical report body (this field excluded). */
  reportDigest?: string
  totals: ExperienceTotals
  routes: ExperienceRouteMetric[]
  controls: ExperienceControlMetric[]
  flows: ExperienceFlowMetric[]
  /** Durable task spans observed by the local UI, grouped without exposing job ids. */
  tasks?: ExperienceTaskMetric[]
  friction: ExperienceFrictionMetric[]
  fields: ExperienceFieldMetric[]
  journeys: ExperienceJourneyDiff[]
  alerts: ExperienceAlertMetric[]
  undeclaredFlows: ExperienceFlowMetric[]
  capabilities: ExperienceCapabilityMetric[]
  errors: Array<{ message: string; count: number; routes: string[]; sources?: string[] }>
  recommendations: ExperienceRecommendation[]
  notes: string[]
}

export type ExperienceAdvisoryKind =
  | 'dead_click'
  | 'rage_click'
  | 'repeated_action'
  | 'message_flag'
  | 'leave_and_return'
  | 'pointer_agitation'
  | 'text_selection'
  | 'error_frustration'
  | 'dwell_without_action'
  | 'field_abandonment'
  | 'undeclared_flow'
  | 'declared_unobserved'
  | 'repeated_flow'
  | 'capability_unobserved'
  | 'runtime_error'

export interface ExperienceAdvisoryFinding {
  schemaVersion: 'experience-advisory-finding/v1'
  id: string
  severity: 'high' | 'medium' | 'low'
  kind: ExperienceAdvisoryKind
  title: string
  evidence: string
  suggestion: string
  route?: string
  element?: { fp?: string; testId?: string; name?: string; role?: string }
  reportDigest: string
  /** Always true; consumers must never treat this as a gate. */
  advisory: true
}

export interface ExperienceCorrectionCandidate {
  schemaVersion: 'experience-correction-candidate/v1'
  id: string
  kind: ExperienceAdvisoryKind
  severity: 'high' | 'medium' | 'low'
  route?: string
  element?: { fp?: string; testId?: string; name?: string; role?: string }
  evidence: string
  reportDigest: string
  status: 'candidate'
  source: 'observed'
  advisory: true
}

export interface ExperienceObservedBehavior {
  kind: 'experience-observed-behavior'
  schemaVersion: 'experience-observed-behavior/v1'
  /**
   * `absent` = no sessions; `stale` = the expected build was not observed;
   * `fresh` = all bound sessions share one non-empty build and it matches the
   * expected build. Mixed or missing session builds are stale.
   */
  state: 'fresh' | 'stale' | 'absent'
  scenario: string
  build: string | null
  builds: string[]
  agents: string[]
  captureAgent: 'uniform' | 'mixed' | 'untracked'
  /** Session ids and build identities supporting this aggregate. */
  sessions: Array<{ id: string; build: string | null; startedAt: string; endedAt: string; attribution?: 'human' | 'non-automated' | 'automation' | 'unknown' }>
  expectedBuild?: string
  window: { from: string | null; to: string | null; sessions: number }
  reportDigest: string
  totals: ExperienceTotals
  flows: ExperienceFlowMetric[]
  routes: ExperienceRouteMetric[]
  friction: ExperienceFrictionMetric[]
  journeys: ExperienceJourneyDiff[]
  recommendations: ExperienceRecommendation[]
}

export interface ExperiencePacketObservedBlock {
  schemaVersion: 'experience-packet-observed/v1'
  scenario: string
  generatedAt: string
  build: string | null
  agents: string[]
  captureAgent: 'uniform' | 'mixed' | 'untracked'
  sessions: Array<{ id: string; build: string | null; agent?: string | null }>
  window: { from: string | null; to: string | null; sessions: number }
  headline: string
  topFlow: ExperienceFlowMetric | null
  topFriction: ExperienceFrictionMetric | null
  timeCostMs: number
  reportDigest: string
  caveat: string
}

/** A candidate flow, deliberately not a valid experience-journey document. */
export interface ExperienceObservedFlow {
  kind: 'experience-observed-flow'
  schemaVersion: 'experience-observed-flow/v1'
  scenario: string
  generatedAt: string
  flow: {
    id: string
    steps: Array<{ route: string; element?: string; testId?: string }>
    count: number
    medianDurationMs: number
  }
}
