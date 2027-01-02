/**
 * Heartbeat Service - API wrapper for heartbeat operations.
 *
 * Provides:
 * - Heartbeat configuration CRUD
 * - Manual triggering
 * - Execution logs access
 * - Member document (RESPONSIBILITIES.md, HEARTBEAT.md) operations
 */

import { Code, ConnectError } from '@connectrpc/connect'
import { UnverifiedConversation } from './conversationAccess'
import { buildApiUrl } from '@vrooli/api-base'
import { z } from 'zod'
import { connectHeartbeatRequestPath } from '@/lib/api/heartbeat'
import { API_BASE } from '@/lib/api/core'
import { operatorDirectAttributionHeaders } from './attribution'
import { decodeRunEvents, type RunEvent } from '@/lib/schemas/runEvent.schema'
export type { RunEvent } from '@/lib/schemas/runEvent.schema'

// ============================================================================
// Types
// ============================================================================

export interface HeartbeatConfig {
  teamId: string
  agentId: string
  enabled: boolean
  teamEnabled?: boolean
  effectiveState?: HeartbeatEffectiveState
  effectiveReason?: string
  controlState?: HeartbeatControlStatusValue
  scheduled?: boolean
  schedule: string
  profileKey?: string
  lifecycleState?: HeartbeatLifecycleState
  wakeAdmission?: WakeAdmission
  finiteLeader?: {
    effortRef?: string
    acceptedRevision?: string
    retired?: boolean
    keepAlive?: boolean
    checkin?: FiniteLeaderCheckin
  }
  lastExecution?: HeartbeatExecResult
  nextExecution?: string
  nextExecutions?: string[]
  createdAt: string
  updatedAt: string
}

/** Orchestrator check-in policy; unset mode means parked. Durations use Go syntax (e.g. "2m", "6h"). */
export interface FiniteLeaderCheckin {
  mode?: 'parked' | 'event'
  pollInterval?: string
  backstop?: string
}

export interface WakeAdmission {
  mode: 'always' | 'on-change'
  changeSources?: Array<'team' | 'member' | 'inbox' | 'corpus'>
}

export interface HeartbeatExecResult {
  startedAt: string
  endedAt?: string
  /** Open string: the API also returns persisted owner states such as needs_review. */
  status: HeartbeatExecutionStatus
  runId?: string
  logPath?: string
  error?: string
}

export type HeartbeatEffectiveState =
  | 'scheduled' | 'team-disabled' | 'paused' | 'disabled' | 'not-scheduled'
  | 'unavailable' | 'scheduler-failed' | 'scheduler-stopped' | (string & {})

export type HeartbeatLifecycleState =
  | 'disabled' | 'never_fired' | 'healthy' | 'degraded' | 'broken'
  | 'approval_pending' | 'needs_review' | 'observer_unavailable' | (string & {})

export type HeartbeatExecutionStatus =
  | 'running' | 'completed' | 'failed' | 'cancelled'
  | 'approval_pending' | 'needs_review' | 'observer_unavailable'
  | 'dispatch_uncertain' | 'owner_unreachable' | 'paused' | 'preparation_interrupted' | (string & {})

/** Existing team execution-status owner read. Arrays may be null in JSON when empty. */
export interface TeamExecutionStatus {
  teamId: string
  state: string
  runningAgentIds?: string[] | null
  queue?: string[] | null
  queuePolicy?: string
  maxConcurrentRuns?: number
  uncertainAgentIds?: string[] | null
  unreachableAgentIds?: string[] | null
  pausedAgentIds?: string[] | null
  approvalPendingAgentIds?: string[] | null
  needsReviewAgentIds?: string[] | null
  watcherUnavailableAgentIds?: string[] | null
  preparationInterruptedAgentIds?: string[] | null
  admissionDeferredAgentIds?: string[] | null
}

export type HeartbeatOwnerProjection =
  | 'approval_pending'
  | 'needs_review'
  | 'observer_unavailable'
  | 'preparation_interrupted'
  | 'admission_deferred'
  | 'uncertain'
  | 'unreachable'
  | 'degraded'
  | 'broken'
  | 'paused'
  | 'running'
  | 'failed'
  | 'completed'
  | 'cancelled'
  | 'unavailable'
  | 'disabled'
  | 'team-disabled'
  | 'not-scheduled'
  | 'idle'
  | 'unknown'

/**
 * Project the existing owner reads without inferring current health from an old
 * successful execution. Retained queue obligations are newer than the config
 * summary and therefore take precedence.
 */
export function projectHeartbeatOwnerStatus(
  config: HeartbeatConfig | undefined,
  teamStatus?: TeamExecutionStatus | null,
  options: { queueReadAvailable?: boolean; configReadAvailable?: boolean; agentId?: string } = {},
): HeartbeatOwnerProjection {
  const agentId = config?.agentId ?? options.agentId
  if (agentId) {
    if (teamStatus?.admissionDeferredAgentIds?.includes(agentId)) return 'admission_deferred'
    if (teamStatus?.preparationInterruptedAgentIds?.includes(agentId)) return 'preparation_interrupted'
    if (teamStatus?.watcherUnavailableAgentIds?.includes(agentId)) return 'observer_unavailable'
    if (teamStatus?.needsReviewAgentIds?.includes(agentId)) return 'needs_review'
    if (teamStatus?.approvalPendingAgentIds?.includes(agentId)) return 'approval_pending'
    if (teamStatus?.uncertainAgentIds?.includes(agentId)) return 'uncertain'
    if (teamStatus?.unreachableAgentIds?.includes(agentId)) return 'unreachable'
    if (teamStatus?.pausedAgentIds?.includes(agentId)) return 'paused'
    if (teamStatus?.runningAgentIds?.includes(agentId)) return 'running'
  }

  if (!config) return 'unknown'
  if (options.configReadAvailable === false) return 'unknown'
  if (config.lifecycleState === 'approval_pending') return 'approval_pending'
  if (config.lifecycleState === 'needs_review') return 'needs_review'
  if (config.lifecycleState === 'observer_unavailable') return 'observer_unavailable'
  if (config.lifecycleState === 'broken') return 'broken'
  if (config.lifecycleState === 'degraded') return 'degraded'
  if (config.lifecycleState === 'disabled') return 'disabled'
  if (config.lifecycleState === 'never_fired') return 'idle'
  if (config.effectiveState === 'unavailable' || config.effectiveState === 'scheduler-stopped') return 'unavailable'
  if (config.effectiveState === 'scheduler-failed') return 'failed'
  if (options.queueReadAvailable === false) return 'unknown'
  if (config.effectiveState === 'team-disabled') return 'team-disabled'
  if (config.effectiveState === 'paused') return 'paused'
  if (config.effectiveState === 'disabled') return 'disabled'
  if (config.effectiveState === 'not-scheduled') return 'not-scheduled'
  if (config.lifecycleState && config.lifecycleState !== 'healthy') return 'unknown'

  const status = config.lastExecution?.status
  if (status === 'approval_pending') return 'approval_pending'
  if (status === 'needs_review') return 'needs_review'
  if (status === 'observer_unavailable' || status === 'watcher_unavailable') return 'observer_unavailable'
  if (status === 'dispatch_uncertain' || status === 'uncertain') return 'uncertain'
  if (status === 'owner_unreachable' || status === 'unreachable') return 'unreachable'
  if (status === 'paused') return 'paused'
  if (status === 'running') return 'running'
  if (status === 'failed') return 'failed'
  if (status === 'completed') return 'completed'
  if (status === 'cancelled') return 'cancelled'
  if (status) return 'unknown'
  if (config.effectiveState === 'scheduled' || config.enabled) return 'idle'
  return 'not-scheduled'
}

export interface CreateHeartbeatRequest {
  schedule: string
  profileKey?: string
  enabled?: boolean
  wakeAdmission?: WakeAdmission
}

export interface UpdateHeartbeatRequest {
  schedule?: string
  profileKey?: string
  enabled?: boolean
  wakeAdmission?: WakeAdmission
}

export interface TriggerResponse {
  teamId: string
  agentId: string
  runId: string
  status: string
  logPath?: string
}

export interface LogEntry {
  filename: string
  timestamp: string
  status?: string
}

export interface LogListResponse {
  teamId: string
  agentId: string
  logs: LogEntry[]
}

export interface LogContentResponse {
  teamId: string
  agentId: string
  filename: string
  content: string
}

export interface TeamLogEntry {
  agentId: string
  agentDisplayName: string
  filename: string
  timestamp: string
  status?: string
}

export interface TeamLogListResponse {
  teamId: string
  logs: TeamLogEntry[]
  total: number
  hasMore: boolean
}

export interface MemberDocResponse {
  teamId: string
  agentId: string
  content: string
}

export interface MemberDocRequest {
  content: string
}

export type HeartbeatControlStatusValue =
  | 'active'
  | 'warning-idle-soon'
  | 'paused-auto-idle'
  | 'paused-manual'

export interface HeartbeatControlPolicy {
  enabled: boolean
  pauseAfterDaysWithoutHumanEngagement: number
  warningAfterDaysWithoutHumanEngagement: number
  resumeMode: 'manual'
}

export interface HeartbeatControlTeamOverride {
  mode: 'inherit' | 'disabled' | 'custom'
  pauseAfterDaysWithoutHumanEngagement?: number | null
  warningAfterDaysWithoutHumanEngagement?: number | null
  resumeMode?: 'manual'
}

export interface HeartbeatControlStatus {
  scope: 'global' | 'team'
  teamId?: string
  status: HeartbeatControlStatusValue
  effectivePolicy: HeartbeatControlPolicy
  globalPolicy?: HeartbeatControlPolicy
  teamOverride?: HeartbeatControlTeamOverride | null
  lastHumanEngagementAt?: string | null
  lastHumanEngagementReason?: string
  lastHumanEngagementTeamId?: string
  pausedAt?: string | null
  pausedReason?: string
  warningAt?: string | null
  autoPauseAt?: string | null
  resumeHint?: string
  teams?: HeartbeatControlStatus[]
}

export interface HeartbeatControlPolicyRequest {
  enabled?: boolean
  pauseAfterDaysWithoutHumanEngagement?: number
  warningAfterDaysWithoutHumanEngagement?: number
  resumeMode?: 'manual'
}

export interface HeartbeatControlTeamPolicyRequest {
  mode?: 'inherit' | 'disabled' | 'custom'
  pauseAfterDaysWithoutHumanEngagement?: number
  warningAfterDaysWithoutHumanEngagement?: number
  resumeMode?: 'manual'
}

export interface HeartbeatControlPauseRequest {
  reason?: string
}

// --- Team State Types ---

export interface HandoffResponse {
  teamId: string
  agentId: string
  content: string
}

export interface HandoffHistoryEntry {
  agentId: string
  runId: string
  timestamp: string
  content: string
}

export interface HandoffHistoryResponse {
  teamId: string
  entries: HandoffHistoryEntry[]
}

export interface TaskNote {
  at: string
  by: string
  text: string
}

export interface TeamTask {
  id: string
  title: string
  status: 'todo' | 'in-progress' | 'blocked' | 'done'
  assignee: string
  priority: string
  createdBy: string
  createdAt: string
  updatedAt: string
  notes?: TaskNote[]
}

export interface TaskBoardResponse {
  total?: number
  teamId: string
  tasks: TeamTask[]
}

export interface AddTaskRequest {
  title: string
  assignee?: string
  priority?: string
  from: string
}

export interface UpdateTaskRequest {
  title?: string
  status?: string
  assignee?: string
  priority?: string
  note?: string
}

// --- Knowledge types ---

// AttributionInfo mirrors the API-side store.AttributionInfo. The canonical
// contract lives in scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md (the API Go
// struct in scenarios/prompt-manager/api/store/models.go is the source of
// truth). Optional pointer fields marshal as null over the wire; in
// TypeScript we represent them as `string | null`.
export interface AttributionInfo {
  kind: string
  member_id: string | null
  team_id: string | null
  run_id: string | null
  spawn_origin: string
  source_skill_id: string | null
}

export interface KnowledgeEntry {
  id: string
  at: string
  topic: string
  content: string
  source?: string
  supersedes?: string
  // caller is the API-derived display string ("team/member", "skill:<id>",
  // "operator", "legacy:<original-by>") — render this instead of parsing
  // attribution. Always present on post-cutoff and migrated entries.
  caller: string
  // caller_note is optional freeform context the writer attached; never
  // an identity claim. P3.2 migration preserves the legacy `by` value
  // here on every pre-cutoff entry.
  caller_note?: string
  // attribution is the structured truth. Always present; UI consumers
  // typically render `caller` and only inspect attribution for filtering
  // (e.g., "show writes by writer-skills last week").
  attribution: AttributionInfo
}

export interface KnowledgeListResponse {
  teamId: string
  entries: KnowledgeEntry[]
}

export interface AddKnowledgeRequest {
  topic: string
  content: string
  // Identity is carried out-of-band on the X-Vrooli-Attribution header,
  // not on the request body. caller_note is freeform context only — see
  // scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md.
  caller_note?: string
  source?: string
  supersedes?: string
}

export interface UpdateKnowledgeRequest {
  topic?: string
  content?: string
  source?: string
  supersedes?: string
}

const HEARTBEAT_LIST_CACHE_TTL_MS = 1200
const heartbeatListInFlight = new Map<string, Promise<HeartbeatConfig[]>>()
const heartbeatListCache = new Map<string, { data: HeartbeatConfig[]; fetchedAt: number }>()

function invalidateHeartbeatListCache(teamId?: string) {
  if (teamId === undefined) {
    heartbeatListInFlight.clear()
    heartbeatListCache.clear()
    return
  }
  heartbeatListInFlight.delete(teamId)
  heartbeatListCache.delete(teamId)
}

export function resetHeartbeatServiceCachesForTests() {
  invalidateHeartbeatListCache()
}

// ============================================================================
// API Client
// ============================================================================

async function apiRequest<T>(
  endpoint: string,
  options?: RequestInit
): Promise<T> {
  const url = buildApiUrl(endpoint, { baseUrl: API_BASE })

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    // Every UI-originated request carries operator-direct attribution.
    // The API ignores this header on read-only endpoints and validates
    // it on mutating ones (POST /teams/{id}/knowledge etc.). Sending it
    // unconditionally keeps the request shape uniform. Canon:
    // scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md § HTTP header.
    ...operatorDirectAttributionHeaders(),
  }
  // Merge additional headers if provided
  if (options?.headers) {
    const extraHeaders = options.headers as Record<string, string>
    Object.assign(headers, extraHeaders)
  }

  const migrated = await connectHeartbeatRequestPath(endpoint, { ...options, headers })
  if (migrated.handled) {
    return migrated.data as T
  }

  const response = await fetch(url, {
    ...options,
    headers,
  })

  if (!response.ok) {
    const errorText = await response.text().catch(() => 'Unknown error')
    throw Object.assign(new Error(formatApiError(response, errorText)), { status: response.status })
  }

  if (response.status === 204) {
    return {} as T
  }

  return response.json() as Promise<T>
}

function formatApiError(response: Response, rawBody: string): string {
  const status = response.status
  const statusText = response.statusText || 'Error'
  const body = (rawBody || '').trim()
  const contentType = response.headers.get('content-type') || ''
  const hop = response.headers.get('x-vrooli-error-hop') || response.headers.get('x-vrooli-proxy-hop')
  const hopSuffix = hop ? ` (hop: ${hop})` : ''

  // Handle gateway/proxy HTML pages (e.g., Cloudflare/nginx) with a concise message.
  if (status >= 500 && looksLikeHtml(body, contentType)) {
    if (hop) {
      return `API error: ${status} ${statusText} - Upstream gateway error at ${hop}.`
    }
    return `API error: ${status} ${statusText} - Upstream gateway error before prompt-manager API (edge/tunnel or host).`
  }

  // Prefer structured JSON errors when available.
  const jsonMessage = extractJsonErrorMessage(body, contentType)
  if (jsonMessage) {
    return `API error: ${status} ${statusText}${hopSuffix} - ${jsonMessage}`
  }

  const sanitized = sanitizeBody(body)
  return `API error: ${status} ${statusText}${hopSuffix} - ${sanitized || 'Unknown error'}`
}

function looksLikeHtml(body: string, contentType: string): boolean {
  if (contentType.toLowerCase().includes('text/html')) return true
  const lower = body.toLowerCase()
  return lower.includes('<!doctype html') || lower.includes('<html')
}

function extractJsonErrorMessage(body: string, contentType: string): string | null {
  if (!body) return null
  const mayBeJson = contentType.toLowerCase().includes('application/json') || body.startsWith('{')
  if (!mayBeJson) return null

  try {
    const parsed = JSON.parse(body) as Record<string, unknown>
    const message = parsed.message
    if (typeof message === 'string' && message.trim()) return message.trim()
    const error = parsed.error
    if (typeof error === 'string' && error.trim()) return error.trim()
  } catch {
    return null
  }
  return null
}

function sanitizeBody(body: string): string {
  if (!body) return ''
  const normalized = body.replace(/\s+/g, ' ').trim()
  const limit = 220
  if (normalized.length <= limit) return normalized
  return `${normalized.slice(0, limit)}...`
}

// ============================================================================
// Heartbeat Config Operations
// ============================================================================

/**
 * List all heartbeat configs for a team.
 */
export async function listHeartbeats(teamId: string): Promise<HeartbeatConfig[]> {
  const now = Date.now()
  const cached = heartbeatListCache.get(teamId)
  if (cached && now - cached.fetchedAt < HEARTBEAT_LIST_CACHE_TTL_MS) {
    return cached.data
  }

  const inFlight = heartbeatListInFlight.get(teamId)
  if (inFlight) {
    return inFlight
  }

  const request = apiRequest<HeartbeatConfig[]>(`/teams/${encodeURIComponent(teamId)}/heartbeats`)
    .then((data) => {
      heartbeatListCache.set(teamId, { data, fetchedAt: Date.now() })
      return data
    })
    .finally(() => {
      heartbeatListInFlight.delete(teamId)
    })

  heartbeatListInFlight.set(teamId, request)
  return request
}

/** Read current queue ownership and retained obligations for the team. */
export async function getTeamExecutionStatus(teamId: string): Promise<TeamExecutionStatus> {
  return apiRequest<TeamExecutionStatus>(`/teams/${encodeURIComponent(teamId)}/execution-status`)
}

/**
 * Get a single heartbeat config.
 */
export async function getHeartbeat(teamId: string, agentId: string): Promise<HeartbeatConfig | null> {
  try {
    return await apiRequest<HeartbeatConfig>(
      `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}`
    )
  } catch (error) {
    // A missing team or membership also yields NotFound. Only an absent
    // configuration is a valid empty schedule for a verified member.
    if (error instanceof ConnectError) {
      if (error.code === Code.NotFound && error.rawMessage === 'Heartbeat config not found') return null
    } else if (error instanceof Error && 'status' in error && error.status === 404) return null
    throw error
  }
}

/**
 * Create a heartbeat config.
 */
export async function createHeartbeat(
  teamId: string,
  agentId: string,
  request: CreateHeartbeatRequest
): Promise<HeartbeatConfig> {
  const response = await apiRequest<HeartbeatConfig>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}`,
    {
      method: 'POST',
      body: JSON.stringify(request),
    }
  )
  invalidateHeartbeatListCache(teamId)
  return response
}

/**
 * Update a heartbeat config.
 */
export async function updateHeartbeat(
  teamId: string,
  agentId: string,
  request: UpdateHeartbeatRequest
): Promise<HeartbeatConfig> {
  const response = await apiRequest<HeartbeatConfig>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}`,
    {
      method: 'PUT',
      body: JSON.stringify(request),
    }
  )
  invalidateHeartbeatListCache(teamId)
  return response
}

/**
 * Delete a heartbeat config.
 */
export async function deleteHeartbeat(teamId: string, agentId: string): Promise<void> {
  await apiRequest<Record<string, never>>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}`,
    {
      method: 'DELETE',
    }
  )
  invalidateHeartbeatListCache(teamId)
}

/**
 * Manually trigger a heartbeat.
 */
export async function triggerHeartbeat(teamId: string, agentId: string): Promise<TriggerResponse> {
  const response = await apiRequest<TriggerResponse>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}/trigger`,
    {
      method: 'POST',
    }
  )
  invalidateHeartbeatListCache(teamId)
  return response
}

// ============================================================================
// Heartbeat Control Operations
// ============================================================================

export async function getHeartbeatControlStatus(): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>('/heartbeats/control')
}

export async function getTeamHeartbeatControlStatus(teamId: string): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>(`/teams/${encodeURIComponent(teamId)}/heartbeats/control`)
}

export async function pauseHeartbeatControl(request?: HeartbeatControlPauseRequest): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>('/heartbeats/control/pause', {
    method: 'POST',
    body: JSON.stringify(request ?? {}),
  })
}

export async function resumeHeartbeatControl(): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>('/heartbeats/control/resume', {
    method: 'POST',
  })
}

export async function updateHeartbeatControlPolicy(request: HeartbeatControlPolicyRequest): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>('/heartbeats/control/policy', {
    method: 'PUT',
    body: JSON.stringify(request),
  })
}

export async function pauseTeamHeartbeatControl(teamId: string, request?: HeartbeatControlPauseRequest): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>(`/teams/${encodeURIComponent(teamId)}/heartbeats/control/pause`, {
    method: 'POST',
    body: JSON.stringify(request ?? {}),
  })
}

export async function resumeTeamHeartbeatControl(teamId: string): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>(`/teams/${encodeURIComponent(teamId)}/heartbeats/control/resume`, {
    method: 'POST',
  })
}

export async function updateTeamHeartbeatControlPolicy(
  teamId: string,
  request: HeartbeatControlTeamPolicyRequest
): Promise<HeartbeatControlStatus> {
  return apiRequest<HeartbeatControlStatus>(`/teams/${encodeURIComponent(teamId)}/heartbeats/control/policy`, {
    method: 'PUT',
    body: JSON.stringify(request),
  })
}

// ============================================================================
// Heartbeat Logs
// ============================================================================

/**
 * List execution logs for a member.
 */
export async function listLogs(teamId: string, agentId: string): Promise<LogEntry[]> {
  const response = await apiRequest<LogListResponse>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}/logs`
  )
  return response.logs
}

/**
 * Get log content.
 */
export async function getLog(teamId: string, agentId: string, logId: string): Promise<string> {
  const response = await apiRequest<LogContentResponse>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/${encodeURIComponent(agentId)}/logs/${encodeURIComponent(logId)}`
  )
  return response.content
}

/**
 * List execution logs across all team members.
 */
export async function listTeamLogs(teamId: string, opts?: {
  limit?: number
  offset?: number
  agentId?: string
}): Promise<TeamLogListResponse> {
  const params = new URLSearchParams()
  if (opts?.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts?.offset !== undefined) params.set('offset', String(opts.offset))
  if (opts?.agentId) params.set('agentId', opts.agentId)
  const qs = params.toString()
  const response = await apiRequest<Omit<TeamLogListResponse, 'logs'> & { logs?: TeamLogEntry[] | null }>(
    `/teams/${encodeURIComponent(teamId)}/heartbeats/logs${qs ? `?${qs}` : ''}`
  )
  // The JSON Value transport preserves Go nil slices on empty log pages.
  return { ...response, logs: response.logs ?? [] }
}

// ============================================================================
// Member Documents
// ============================================================================

/**
 * Get RESPONSIBILITIES.md content for a team member.
 */
export async function getResponsibilities(teamId: string, agentId: string): Promise<string> {
  const response = await apiRequest<MemberDocResponse>(
    `/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/responsibilities`
  )
  return response.content
}

/**
 * Set RESPONSIBILITIES.md content for a team member.
 */
export async function setResponsibilities(teamId: string, agentId: string, content: string): Promise<void> {
  await apiRequest<MemberDocResponse>(
    `/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/responsibilities`,
    {
      method: 'PUT',
      body: JSON.stringify({ content } as MemberDocRequest),
    }
  )
}

/**
 * Get HEARTBEAT.md content for a team member.
 */
export async function getHeartbeatInstructions(teamId: string, agentId: string): Promise<string> {
  const response = await apiRequest<MemberDocResponse>(
    `/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/heartbeat-instructions`
  )
  return response.content
}

/**
 * Set HEARTBEAT.md content for a team member.
 */
export async function setHeartbeatInstructions(teamId: string, agentId: string, content: string): Promise<void> {
  await apiRequest<MemberDocResponse>(
    `/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/heartbeat-instructions`,
    {
      method: 'PUT',
      body: JSON.stringify({ content } as MemberDocRequest),
    }
  )
}

// ============================================================================
// Convenience Functions
// ============================================================================

/**
 * Enable heartbeat with schedule.
 */
export async function enableHeartbeat(
  teamId: string,
  agentId: string,
  schedule: string,
  profileKey?: string
): Promise<HeartbeatConfig> {
  // Check if config exists
  const existing = await getHeartbeat(teamId, agentId)

  if (existing) {
    return updateHeartbeat(teamId, agentId, {
      schedule,
      profileKey,
      enabled: true,
    })
  } else {
    return createHeartbeat(teamId, agentId, {
      schedule,
      profileKey,
      enabled: true,
    })
  }
}

/**
 * Disable heartbeat.
 */
export async function disableHeartbeat(teamId: string, agentId: string): Promise<HeartbeatConfig | null> {
  const existing = await getHeartbeat(teamId, agentId)
  if (!existing) {
    return null
  }
  return updateHeartbeat(teamId, agentId, { enabled: false })
}

// ============================================================================
// Running Agents
// ============================================================================

export interface RunningAgentEntry {
  teamId: string
  agentId: string
  agentName: string
  teamName: string
  runId: string
  startedAt?: string
  duration?: string
  state?: string
}

export interface RunningAgentsResponse {
  count: number
  agents: RunningAgentEntry[]
}

export interface StopAgentResponse {
  teamId: string
  agentId: string
  runId: string
  status: string
}

/**
 * List all currently running heartbeat agents.
 */
export async function listRunningAgents(): Promise<RunningAgentsResponse> {
  return apiRequest<RunningAgentsResponse>('/heartbeats/running')
}

/**
 * Stop a running heartbeat agent.
 */
export async function stopRunningAgent(teamId: string, agentId: string): Promise<StopAgentResponse> {
  return apiRequest<StopAgentResponse>(
    `/heartbeats/running/${encodeURIComponent(teamId)}/${encodeURIComponent(agentId)}/stop`,
    { method: 'POST' }
  )
}

// ============================================================================
// Run Details
// ============================================================================

export interface RunActions {
  canInvestigate: boolean
  canApplyInvestigation: boolean
  canDelete: boolean
  canStop: boolean
  canRetry: boolean
  canContinue: boolean
}

export interface RunDetails {
  id: string
  taskId: string
  profileId?: string
  status: string
  startedAt?: string
  endedAt?: string
  error?: string
  tag?: string
  sessionId?: string
  teamId?: string
  agentId?: string
  source?: 'agent-manager' | 'heartbeat-attempt'
  phase?: string
  recovery?: string
  errorCategory?: string
  actions?: RunActions
  requestedModel?: string | null
  actualModel?: string | null
  harnessKind?: string | null
  importSourceHarness?: string | null
  importSourceSessionId?: string | null
  createdAt?: string | null
  updatedAt?: string | null
  terminalClass?: string | null
  stopReason?: string | null
  reportedSummary?: { tokensUsed: number | null; costEstimate: number | null } | null
  workReferences?: Record<string, unknown>[]
}

const accountingEvidenceSchema = z.object({
  requestedModel: z.string().nullish(), actualModel: z.string().nullish(),
  harnessKind: z.string().nullish(), importSourceHarness: z.string().nullish(),
  importSourceSessionId: z.string().nullish(), createdAt: z.string().nullish(), updatedAt: z.string().nullish(),
  terminalClass: z.string().nullish(), stopReason: z.string().nullish(),
  reportedSummary: z.object({
    tokensUsed: z.union([z.number(), z.string().regex(/^\d+$/).transform(Number)])
      .pipe(z.number().int().nonnegative()).nullable(),
    costEstimate: z.number().nonnegative().nullable(),
  }).nullable(),
  workReferences: z.array(z.record(z.string(), z.unknown())),
})

// The Connect Value envelope does not validate embedded AM JSON. Decode once
// here, retaining absent metrics and both protobuf JSON name spellings.
function runAccountingEvidence(value: unknown): z.infer<typeof accountingEvidenceSchema> {
  const raw = z.record(z.string(), z.unknown()).parse(value)
  const summary = raw.summary == null ? null : z.record(z.string(), z.unknown()).parse(raw.summary)
  return accountingEvidenceSchema.parse({
    requestedModel: raw.requested_model ?? raw.requestedModel ?? null,
    actualModel: raw.actual_model ?? raw.actualModel ?? null,
    harnessKind: raw.harness_kind ?? raw.harnessKind ?? null,
    importSourceHarness: raw.import_source_harness ?? raw.importSourceHarness ?? null,
    importSourceSessionId: raw.import_source_session_id ?? raw.importSourceSessionId ?? null,
    createdAt: raw.created_at ?? raw.createdAt ?? null,
    updatedAt: raw.updated_at ?? raw.updatedAt ?? null,
    terminalClass: raw.terminal_class ?? raw.terminalClass ?? null,
    stopReason: raw.stop_reason ?? raw.stopReason ?? null,
    reportedSummary: summary ? {
      tokensUsed: summary.tokens_used ?? summary.tokensUsed ?? null,
      costEstimate: summary.cost_estimate ?? summary.costEstimate ?? null,
    } : null,
    workReferences: raw.work_references ?? raw.workReferences ?? [],
  })
}

export interface ListRunsResponse {
  runs: RunDetails[]
  total: number
  hasMore: boolean
}

const accountingCount = z.number().int().nonnegative()
const teamRunAccountingSchema = z.object({
  estimatedCostUSD: z.number().nonnegative().nullish(),
  teamId: z.string().min(1), agentId: z.string().optional(),
  windowStart: z.iso.datetime({offset:true}), windowEnd: z.iso.datetime({offset:true}), observedAt: z.string(),
  knownRuns: accountingCount, observedRuns: accountingCount,
  unavailableRuns: accountingCount, unqueriedRuns: accountingCount,
  observedExecutions: accountingCount, duplicateExecutions: accountingCount,
  actualModels: z.record(z.string(), accountingCount), unknownModelExecutions: accountingCount,
  runtimeStates: z.record(z.string(), accountingCount), terminalReasons: z.record(z.string(), accountingCount),
  usage: z.object({
    tokens: accountingCount.nullable(), costUSD: z.number().nonnegative().nullable(),
    qualifiedRuns: accountingCount, reportedTokenRuns: accountingCount, reportedCostRuns: accountingCount, partial: z.boolean(),
  }),
  coverage: z.object({
    partial: z.boolean(), declarationsRead: accountingCount, declarationLimit: accountingCount,
    ownerReadLimit: accountingCount, invalidTimestamps: accountingCount, limitations: z.array(z.string()),
  }),
  runs: z.array(z.object({
    runId: z.string().min(1), agentIds: z.array(z.string()), declaredAt: z.string(),
    availability: z.enum(['available', 'unavailable', 'not_queried']),
    executionIdentity: z.string().optional(), runtimeState: z.string().optional(),
    actualModel: z.string().optional(), terminalClass: z.string().optional(), stopReason: z.string().optional(),
  })),
}).refine((value) => Date.parse(value.windowStart) < Date.parse(value.windowEnd)
  && value.knownRuns === value.observedRuns + value.unavailableRuns + value.unqueriedRuns
  && value.observedRuns === value.observedExecutions + value.duplicateExecutions,
{ message: 'Owner run coverage counts do not reconcile' })

export type TeamRunAccounting = z.infer<typeof teamRunAccountingSchema>

/** Join PM's recorded assignments to their exact AM owner runs. */
export async function getTeamRunAccounting(teamId: string, agentId?: string): Promise<TeamRunAccounting> {
  const params = new URLSearchParams({ accounting: 'true', team_id: teamId })
  if (agentId) params.set('agent_id', agentId)
  const result = teamRunAccountingSchema.parse(await apiRequest<unknown>(`/runs?${params}`))
  if (result.teamId !== teamId || (result.agentId ?? '') !== (agentId ?? '')) {
    throw new Error('Owner run accounting attribution mismatch')
  }
  return result
}

export interface TypedInvestigation {
  investigationId: string
  operationStatus: string
  request?: {
    subject?: {
      kind?: string
      ref?: string
      runIds?: string[]
    }
    question?: string
  }
  result?: {
    diagnosis?: {
      condition?: string
      disposition?: string
      summary?: string
      rootCause?: string
      confidence?: string
      unprovenPredicates?: string[]
    }
    coverage?: Array<{ plane?: string; state?: string; reason?: string }>
    applicability?: { state?: string; checkedRevision?: string; checkedAt?: string }
    findings?: Array<{ id?: string; subjectRunIds?: string[]; relation?: string; summary?: string }>
    recommendations?: Array<{ id?: string; kind?: string; subjectRunIds?: string[]; text?: string }>
  }
  workflowRef?: string
  createdAt?: string
  updatedAt?: string
}

export interface HeartbeatAttempt {
  id: string
  teamId: string
  agentId: string
  profileKey?: string
  taskId?: string
  runId?: string
  tag?: string
  status: string
  phase: string
  startedAt: string
  endedAt?: string
  errorCategory?: string
  error?: string
  recovery?: string
}

export interface HeartbeatAttemptListResponse {
  attempts: HeartbeatAttempt[]
  total: number
  totalExact?: boolean
  hasMore: boolean
  scannedEvents?: number
}

function normalizeRunStatus(status: string): string {
  // Match complete values. A status such as "incomplete" is not success.
  const value = status.trim().toLowerCase().replace(/^run_status_/, '')
  switch (value) {
    case 'complete': case 'succeeded': case 'success': return 'completed'
    case 'in_progress': case 'in progress': return 'running'
    case 'failure': case 'error': return 'failed'
    case 'canceled': return 'cancelled'
    case 'queued': case 'waiting': return 'pending'
    default: return value || 'unknown'
  }
}

const resultEvidence = z.object({
  selection: z.object({ status: z.string().optional(), selected_candidate_id: z.string().optional() }).optional(),
  final_output: z.string().optional(),
})

function readReport(value: unknown) {
  const raw = z.record(z.string(), z.unknown()).parse(value)
  const result = resultEvidence.nullish().parse(raw.result)
  const status = result?.selection?.status?.toLowerCase().replace(/^final_output_selection_status_/, '')
  const summary = z.record(z.string(), z.unknown()).nullish().parse(raw.summary)
  const paths = z.array(z.string().min(1)).optional()
  return {
    output: status === 'selected' && result?.final_output?.trim() ? {
      text: result.final_output, candidate: result.selection?.selected_candidate_id,
    } : null,
    ambiguous: status === 'ambiguous',
    files: [
      { label: 'Created', paths: paths.parse(summary?.files_created ?? summary?.filesCreated) },
      { label: 'Modified', paths: paths.parse(summary?.files_modified ?? summary?.filesModified) },
      { label: 'Deleted', paths: paths.parse(summary?.files_deleted ?? summary?.filesDeleted) },
    ].filter(group => group.paths?.length),
  }
}

/**
 * Fetch details for a single run by ID.
 */
async function loadRun(runId: string) {
  const raw = await apiRequest<{ run?: { id: string; task_id: string; agent_profile_id?: string; status: string; started_at?: string; ended_at?: string; error_msg?: string; tag?: string; session_id?: string; actions?: { can_investigate?: boolean; can_apply_investigation?: boolean; can_delete?: boolean; can_stop?: boolean; can_retry?: boolean; can_continue?: boolean } }; team_id?: string; agent_id?: string }>(
    `/runs/${encodeURIComponent(runId)}`
  )
  if (!raw.run || raw.run.id !== runId) throw new UnverifiedConversation('Unexpected run identity')
  return { ...raw, run: raw.run }
}

function runDetails(raw: Awaited<ReturnType<typeof loadRun>>): RunDetails {
  const r = raw.run
  return {
    ...runAccountingEvidence(r),
    id: r.id,
    taskId: r.task_id,
    profileId: r.agent_profile_id,
    status: normalizeRunStatus(r.status),
    startedAt: r.started_at,
    endedAt: r.ended_at,
    error: r.error_msg,
    tag: r.tag,
    sessionId: r.session_id,
    teamId: raw.team_id,
    agentId: raw.agent_id,
    actions: r.actions ? {
      canInvestigate: r.actions.can_investigate ?? false,
      canApplyInvestigation: r.actions.can_apply_investigation ?? false,
      canDelete: r.actions.can_delete ?? false,
      canStop: r.actions.can_stop ?? false,
      canRetry: r.actions.can_retry ?? false,
      canContinue: r.actions.can_continue ?? false,
    } : undefined,
  }
}

export async function getRunDetails(runId: string): Promise<RunDetails> {
  return runDetails(await loadRun(runId))
}

// Keep result text and file paths out of list and chat state.
export async function getRunReport(runId: string) {
  const raw = await loadRun(runId)
  return { run: runDetails(raw), ...readReport(raw.run) }
}

/**
 * List runs with optional filtering.
 */
export async function listRuns(opts?: {
  status?: string
  tagPrefix?: string
  profileKey?: string
  agentId?: string
  taskId?: string
  investigatesRunId?: string
  appliesInvestigationRunId?: string
  limit?: number
  offset?: number
}): Promise<ListRunsResponse> {
  const params = new URLSearchParams()
  if (opts?.status) params.set('status', opts.status)
  if (opts?.tagPrefix) params.set('tag_prefix', opts.tagPrefix)
  if (opts?.profileKey) params.set('profile_key', opts.profileKey)
  if (opts?.agentId) params.set('agent_id', opts.agentId)
  if (opts?.taskId) params.set('task_id', opts.taskId)
  if (opts?.investigatesRunId) params.set('investigates_run_id', opts.investigatesRunId)
  if (opts?.appliesInvestigationRunId) params.set('applies_investigation_run_id', opts.appliesInvestigationRunId)
  if (opts?.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts?.offset !== undefined) params.set('offset', String(opts.offset))
  const qs = params.toString()
  const endpoint = `/runs${qs ? `?${qs}` : ''}`

  const raw = await apiRequest<{ runs?: Array<{ id: string; task_id: string; agent_profile_id?: string; status: string; started_at?: string; ended_at?: string; error_msg?: string; tag?: string; session_id?: string }>; total?: number; has_more?: boolean }>(endpoint)
  const runs = (raw.runs ?? []).map((r) => ({
    ...runAccountingEvidence(r),
    id: r.id,
    taskId: r.task_id,
    profileId: r.agent_profile_id,
    status: normalizeRunStatus(r.status),
    startedAt: r.started_at,
    endedAt: r.ended_at,
    error: r.error_msg,
    tag: r.tag,
    sessionId: r.session_id,
  }))
  return {
    runs,
    total: raw.total ?? runs.length,
    hasMore: raw.has_more ?? false,
  }
}

/**
 * List local heartbeat dispatch attempts, including attempts that failed
 * before agent-manager could create a run.
 */
export async function listHeartbeatAttempts(opts?: {
  status?: string
  profileKey?: string
  teamId?: string
  agentId?: string
  limit?: number
  offset?: number
}): Promise<HeartbeatAttemptListResponse> {
  const params = new URLSearchParams()
  if (opts?.status) params.set('status', opts.status)
  if (opts?.profileKey) params.set('profile_key', opts.profileKey)
  if (opts?.teamId) params.set('team_id', opts.teamId)
  if (opts?.agentId) params.set('agent_id', opts.agentId)
  if (opts?.limit !== undefined) params.set('limit', String(opts.limit))
  if (opts?.offset !== undefined) params.set('offset', String(opts.offset))
  const qs = params.toString()
  return apiRequest<HeartbeatAttemptListResponse>(
    `/heartbeat-attempts${qs ? `?${qs}` : ''}`
  )
}

/**
 * Continue a run with an additional message.
 *
 * Pass a stable `requestId` for conversation turns. The server derives the
 * owner-visible idempotency key from it, so a retried send or a reload that
 * replays the same turn cannot advance the conversation twice. Generate one id
 * per logical turn with {@link newConversationRequestId} and reuse it across
 * retries of that turn only.
 */
export async function continueRun(
  runId: string,
  message: string,
  opts?: { requestId?: string; conversation?: ConversationTarget }
): Promise<void> {
  await apiRequest<Record<string, never>>(
    `/runs/${encodeURIComponent(runId)}/continue`,
    {
      method: 'POST',
      body: JSON.stringify({ message, request_id: opts?.requestId, conversation: opts?.conversation && conversationFields(opts.conversation) }),
    }
  )
}

/**
 * Generate a stable request identity for one conversation turn. Reuse the
 * returned value when retrying that same turn; do not reuse it for a new turn.
 */
export function newConversationRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  // Conservative fallback for environments without Web Crypto.
  return '10000000-1000-4000-8000-100000000000'.replace(/[018]/g, (c) =>
    (Number(c) ^ (Math.random() * 16 >> (Number(c) / 4))).toString(16)
  )
}

/**
 * Retry a heartbeat run by re-triggering the mapped team/member heartbeat.
 */
export async function retryRun(runId: string): Promise<TriggerResponse> {
  return apiRequest<TriggerResponse>(
    `/runs/${encodeURIComponent(runId)}/retry`,
    {
      method: 'POST',
    }
  )
}

/**
 * Start a diagnosis-only finite investigation. The legacy run endpoint remains
 * readable for retained approval/apply records, but new Prompt Manager UI
 * admissions use the Agent Manager typed lifecycle.
 */
export async function createTypedInvestigationRun(runIds: string[], opts?: {
  depth?: string
  customContext?: string
}): Promise<TypedInvestigation> {
  const raw = await apiRequest<{ investigation?: TypedInvestigation }>(
    '/runs/investigate',
    {
      method: 'POST',
      body: JSON.stringify({
        run_ids: runIds,
        depth: opts?.depth,
        custom_context: opts?.customContext,
        typed: true,
      }),
    }
  )
  if (!raw.investigation?.investigationId) {
    throw new Error('typed investigation response did not contain a durable identity')
  }
  return raw.investigation
}

/**
 * Read typed investigations linked to one subject run. Filtering stays here so
 * the Agent Manager owner remains the sole authority for the durable list.
 */
export async function listTypedInvestigations(runId: string): Promise<TypedInvestigation[]> {
  const raw = await apiRequest<{ investigations?: TypedInvestigation[] }>(
    '/runs?typed_investigations=true&limit=200'
  )
  return (raw.investigations ?? []).filter((item) => item.request?.subject?.runIds?.includes(runId))
}

/**
 * Create an investigation-apply run from an investigation run.
 */
export async function createInvestigationApplyRun(
  investigationRunId: string,
  customContext?: string
): Promise<RunDetails> {
  const raw = await apiRequest<{ run: { id: string; task_id: string; agent_profile_id?: string; status: string; started_at?: string; ended_at?: string; error_msg?: string; tag?: string; session_id?: string } }>(
    '/runs/investigation-apply',
    {
      method: 'POST',
      body: JSON.stringify({
        investigation_run_id: investigationRunId,
        custom_context: customContext,
      }),
    }
  )
  const r = raw.run
  return {
    id: r.id,
    taskId: r.task_id,
    profileId: r.agent_profile_id,
    status: normalizeRunStatus(r.status),
    startedAt: r.started_at,
    endedAt: r.ended_at,
    error: r.error_msg,
    tag: r.tag,
    sessionId: r.session_id,
  }
}

// ============================================================================
// Run Events
// ============================================================================

/**
 * Fetch events for a run, optionally starting after a given sequence number.
 */
export async function getRunEvents(runId: string, opts?: RunEventOptions): Promise<RunEvent[]> {
  return (await getRunEventPage(runId, opts)).events
}

interface ConversationTarget {
  agentId: string
  teamId?: string
  firstRequestId: string
}

function conversationFields(target: ConversationTarget) {
  return { first_request_id: target.firstRequestId, agent_id: target.agentId, team_id: target.teamId ?? '' }
}

function requireVerifiedTarget(raw: unknown, target: ConversationTarget) {
  const verified = raw && typeof raw === 'object' && 'verified_conversation' in raw ? raw.verified_conversation : null
  if (!verified || typeof verified !== 'object' ||
    Object.entries(conversationFields(target)).some(([key, value]) => Reflect.get(verified, key) !== value)) {
    throw new UnverifiedConversation('The server did not confirm the saved conversation.')
  }
}

export async function verifySavedTarget(runId: string, target: ConversationTarget, signal: AbortSignal) {
  if (!runId.trim() || runId === '.' || runId === '..') throw new UnverifiedConversation('Invalid run')
  const params = new URLSearchParams({ ...conversationFields(target), verify_only: 'true' })
  const raw = await apiRequest<unknown>(`/runs/${encodeURIComponent(runId)}/events?${params}`, { signal, cache: 'no-store' })
  if (!raw || typeof raw !== 'object' || !('run_id' in raw) || raw.run_id !== runId) {
    throw new UnverifiedConversation('The server did not confirm the saved run.')
  }
  requireVerifiedTarget(raw, target)
}

interface RunEventOptions {
  conversation?: ConversationTarget
  afterSequence?: number
  limit?: number
}

export async function getRunEventPage(runId: string, opts?: RunEventOptions) {
  const params = new URLSearchParams(opts?.conversation && conversationFields(opts.conversation))
  if (opts?.afterSequence !== undefined) {
    params.set('after_sequence', String(opts.afterSequence))
  }
  if (opts?.limit !== undefined) {
    params.set('limit', String(opts.limit))
  }
  const qs = params.toString()
  const endpoint = `/runs/${encodeURIComponent(runId)}/events${qs ? `?${qs}` : ''}`

  // Agent-manager wraps events in {"events": [...]}
  const raw = await apiRequest<unknown>(endpoint)
  if (opts?.conversation) {
    requireVerifiedTarget(raw, opts.conversation)
  }
  const events = decodeRunEvents(raw)
  const hasMore = raw !== null && typeof raw === 'object' && (
    ('has_more' in raw && raw.has_more === true) || ('hasMore' in raw && raw.hasMore === true)
  )
  return { events, hasMore }
}

// ============================================================================
// Task & Run Creation (Chat)
// ============================================================================

export interface TaskDetails {
  id: string
  title: string
  description: string
  scopePath: string
  projectRoot?: string
}

/**
 * Create a task for agent execution.
 */
export async function createTask(opts: {
  title: string
  description: string
  scopePath: string
  projectRoot?: string
}): Promise<TaskDetails> {
  const raw = await apiRequest<{ task: { id: string; title: string; description: string; scope_path: string; project_root?: string } }>(
    '/tasks',
    {
      method: 'POST',
      body: JSON.stringify({
        task: {
          title: opts.title,
          description: opts.description,
          scope_path: opts.scopePath,
          project_root: opts.projectRoot,
        },
      }),
    }
  )
  const t = raw.task
  return {
    id: t.id,
    title: t.title,
    description: t.description,
    scopePath: t.scope_path,
    projectRoot: t.project_root,
  }
}

/**
 * Create a run for a task.
 */
export async function createRun(opts: {
  taskId: string
  profileKey?: string
}): Promise<RunDetails> {
  const body: Record<string, unknown> = { task_id: opts.taskId }
  if (opts.profileKey) {
    body.profile_ref = { profile_key: opts.profileKey }
  }
  return createChatRun(body)
}

/** Start a selected persona conversation; context and profile are server-owned. */
export async function createMemberConversation(opts: { teamId?: string; agentId: string; message: string; requestId: string; reviewedProfileSnapshot?: string }): Promise<RunDetails> {
  return createChatRun({ conversation: {
    team_id: opts.teamId, agent_id: opts.agentId, message: opts.message, request_id: opts.requestId,
    // Pending starts saved by older clients contain only a key.
    ...(typeof opts.reviewedProfileSnapshot === 'string' && opts.reviewedProfileSnapshot.startsWith('{')
      ? { reviewed_profile_snapshot: opts.reviewedProfileSnapshot }
      : { reviewed_profile_key: typeof opts.reviewedProfileSnapshot === 'string' ? opts.reviewedProfileSnapshot : undefined }),
  } })
}

async function createChatRun(body: Record<string, unknown>): Promise<RunDetails> {
  const raw = await apiRequest<{ run: { id: string; task_id: string; agent_profile_id?: string; status: string; started_at?: string; ended_at?: string; error_msg?: string; tag?: string; session_id?: string; actions?: { can_investigate?: boolean; can_apply_investigation?: boolean; can_delete?: boolean; can_stop?: boolean; can_retry?: boolean; can_continue?: boolean } } }>(
    '/runs',
    {
      method: 'POST',
      body: JSON.stringify(body),
    }
  )
  const r = raw.run
  return {
    id: r.id,
    taskId: r.task_id,
    profileId: r.agent_profile_id,
    status: normalizeRunStatus(r.status),
    startedAt: r.started_at,
    endedAt: r.ended_at,
    error: r.error_msg,
    tag: r.tag,
    sessionId: r.session_id,
    actions: r.actions ? {
      canInvestigate: r.actions.can_investigate ?? false,
      canApplyInvestigation: r.actions.can_apply_investigation ?? false,
      canDelete: r.actions.can_delete ?? false,
      canStop: r.actions.can_stop ?? false,
      canRetry: r.actions.can_retry ?? false,
      canContinue: r.actions.can_continue ?? false,
    } : undefined,
  }
}

// ============================================================================
// Team State Operations (Handoff, Task Board, Work)
// ============================================================================

export async function getLastHandoff(teamId: string, agentId: string): Promise<HandoffResponse> {
  return apiRequest<HandoffResponse>(`/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/handoff`)
}

export async function getHandoffHistory(
  teamId: string,
  opts?: { agent?: string; last?: number }
): Promise<HandoffHistoryResponse> {
  const params = new URLSearchParams()
  if (opts?.agent) params.set('agent', opts.agent)
  if (opts?.last) params.set('last', String(opts.last))
  const qs = params.toString()
  return apiRequest<HandoffHistoryResponse>(`/teams/${encodeURIComponent(teamId)}/handoff-history${qs ? `?${qs}` : ''}`)
}

export async function clearHandoffHistory(teamId: string, agentId?: string): Promise<void> {
  const params = agentId ? `?agent=${encodeURIComponent(agentId)}` : ''
  await apiRequest<undefined>(`/teams/${encodeURIComponent(teamId)}/handoff-history${params}`, {
    method: 'DELETE',
  })
}

export async function clearLastHandoff(teamId: string, agentId: string): Promise<void> {
  await apiRequest<undefined>(`/teams/${encodeURIComponent(teamId)}/members/${encodeURIComponent(agentId)}/handoff`, {
    method: 'DELETE',
  })
}

export async function getTaskBoard(teamId: string): Promise<TaskBoardResponse> {
  return apiRequest<TaskBoardResponse>(`/teams/${encodeURIComponent(teamId)}/tasks`)
}

export async function addTask(teamId: string, request: AddTaskRequest): Promise<TeamTask> {
  return apiRequest<TeamTask>(`/teams/${encodeURIComponent(teamId)}/tasks`, {
    method: 'POST',
    body: JSON.stringify(request),
  })
}

export async function updateTask(
  teamId: string,
  taskId: string,
  request: UpdateTaskRequest
): Promise<TeamTask> {
  return apiRequest<TeamTask>(`/teams/${encodeURIComponent(teamId)}/tasks/${encodeURIComponent(taskId)}`, {
    method: 'PATCH',
    body: JSON.stringify(request),
  })
}

export async function deleteTask(teamId: string, taskId: string): Promise<void> {
  await apiRequest<undefined>(`/teams/${encodeURIComponent(teamId)}/tasks/${encodeURIComponent(taskId)}`, {
    method: 'DELETE',
  })
}

// ============================================================================
// Knowledge Log
// ============================================================================

export async function getTeamCorpus(
  teamId: string,
  opts?: { topic?: string; last?: number }
): Promise<KnowledgeListResponse> {
  const params = new URLSearchParams()
  if (opts?.topic) params.set('topic', opts.topic)
  if (opts?.last) params.set('last', String(opts.last))
  const qs = params.toString()
  return apiRequest<KnowledgeListResponse>(`/teams/${encodeURIComponent(teamId)}/knowledge${qs ? `?${qs}` : ''}`)
}

export async function addKnowledge(
  teamId: string,
  request: AddKnowledgeRequest
): Promise<KnowledgeEntry> {
  return apiRequest<KnowledgeEntry>(`/teams/${encodeURIComponent(teamId)}/knowledge`, {
    method: 'POST',
    body: JSON.stringify(request),
  })
}

export async function updateKnowledge(
  teamId: string,
  knowledgeId: string,
  request: UpdateKnowledgeRequest
): Promise<KnowledgeEntry> {
  return apiRequest<KnowledgeEntry>(`/teams/${encodeURIComponent(teamId)}/knowledge/${encodeURIComponent(knowledgeId)}`, {
    method: 'PATCH',
    body: JSON.stringify(request),
  })
}

export async function deleteKnowledge(teamId: string, knowledgeId: string): Promise<void> {
  await apiRequest<undefined>(`/teams/${encodeURIComponent(teamId)}/knowledge/${encodeURIComponent(knowledgeId)}`, {
    method: 'DELETE',
  })
}

// ============================================================================
// Schedule Presets
// ============================================================================

/**
 * Common cron schedule presets.
 */
export const SCHEDULE_PRESETS = [
  { label: 'Every hour', value: '0 * * * *' },
  { label: 'Every 6 hours', value: '0 */6 * * *' },
  { label: 'Every 12 hours', value: '0 */12 * * *' },
  { label: 'Daily at midnight', value: '0 0 * * *' },
  { label: 'Daily at 9am', value: '0 9 * * *' },
  { label: 'Weekly on Monday', value: '0 0 * * 1' },
]
