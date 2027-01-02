/**
 * Heartbeat Connect client and the narrow request bridge used by the runtime
 * views. This module imports only heartbeat wire types, not the full Prompt
 * Manager API facade.
 */
import { create, fromJson, toJson, type JsonValue } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import { ValueSchema, type Value } from '@bufbuild/protobuf/wkt'
import {
  HeartbeatService,
  EmptyRequestSchema as HeartbeatEmptyRequestSchema,
  QueryRequestSchema as HeartbeatQueryRequestSchema,
  TeamRequestSchema as HeartbeatTeamRequestSchema,
  TeamQueryRequestSchema as HeartbeatTeamQueryRequestSchema,
  TeamMutationRequestSchema as HeartbeatTeamMutationRequestSchema,
  MemberRequestSchema as HeartbeatMemberRequestSchema,
  MemberQueryRequestSchema as HeartbeatMemberQueryRequestSchema,
  MemberMutationRequestSchema as HeartbeatMemberMutationRequestSchema,
  TaskMutationRequestSchema as HeartbeatTaskMutationRequestSchema,
  LogRequestSchema as HeartbeatLogRequestSchema,
  RunRequestSchema as HeartbeatRunRequestSchema,
  RunQueryRequestSchema as HeartbeatRunQueryRequestSchema,
  RunMutationRequestSchema as HeartbeatRunMutationRequestSchema,
  JsonMutationRequestSchema as HeartbeatJsonMutationRequestSchema,
} from '@vrooli/proto-types/prompt-manager/v1/heartbeat/heartbeat_pb'
import {
  StructuredPromptPreviewResponseSchema,
  TeamPromptMatrixResponseSchema,
} from '@/lib/schemas/agent.schema'
import type { StructuredPromptPreviewResponse, TeamPromptMatrixResponse } from '@/lib/schemas/agent.schema'
import { parseOrThrow } from '@/lib/schemas/safeParse'
import { resolvePromptManagerConnectBase } from './core'
import { routeKnowledgeRequest } from './teams'

const heartbeatClient = createClient(
  HeartbeatService,
  createConnectTransport({ baseUrl: resolvePromptManagerConnectBase() }),
)

export const getRunTask = (runId: string, signal: AbortSignal) =>
  heartbeatClient.getRunTask({ runId }, { signal, timeoutMs: 10000 })

export async function previewConversation(agentId: string, teamId: string | undefined, signal: AbortSignal) {
  const request = { agentId, teamId: teamId ?? '' }
  const result = await heartbeatClient.previewConversation(request, { signal, timeoutMs: 10000 })
  if (result.agentId !== agentId || result.teamId !== request.teamId ||
      !result.profileKey.trim() || !result.profileRevision.trim() || result.maxTurns < 0) {
    throw new Error('Conversation profile unavailable')
  }
  return result
}

export const listConversationThreads = (agentId: string, teamId: string | undefined, signal: AbortSignal) =>
  heartbeatClient.listConversationThreads({ agentId, teamId: teamId ?? '' }, { signal, timeoutMs: 10000 })

export type HeartbeatRequestResult = { handled: true; data: unknown } | { handled: false }

function plainValue(value: Value | undefined): JsonValue | undefined {
  return value === undefined ? undefined : toJson(ValueSchema, value)
}

async function connectHeartbeatRequest(
  s: string[],
  method: string,
  rawBody: JsonValue | undefined,
  query: Record<string, string>,
  callOptions: Parameters<typeof heartbeatClient.getHeartbeat>[1],
): Promise<HeartbeatRequestResult> {
  const body: Value | undefined = rawBody === undefined ? undefined : fromJson(ValueSchema, rawBody)
  const json = (response: { data?: Value }) => ({ handled: true, data: plainValue(response.data) } as const)
  if (s[0] === 'tasks' && method === 'POST') return json(await heartbeatClient.createTask(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
  if (s[0] === 'runs') {
    if (s.length === 1 && method === 'GET') return json(await heartbeatClient.listRuns(create(HeartbeatQueryRequestSchema, { query }), callOptions))
    if (s.length === 1 && method === 'POST') return json(await heartbeatClient.createRun(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
    if (s[1] === 'investigate') return json(await heartbeatClient.createInvestigationRun(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
    if (s[1] === 'investigation-apply') return json(await heartbeatClient.createInvestigationApplyRun(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
    if (s.length === 2) return json(await heartbeatClient.getRun(create(HeartbeatRunRequestSchema, { runId: s[1] }), callOptions))
    if (s[2] === 'retry') return json(await heartbeatClient.retryRun(create(HeartbeatRunMutationRequestSchema, { runId: s[1], body }), callOptions))
    if (s[2] === 'continue') return json(await heartbeatClient.continueRun(create(HeartbeatRunMutationRequestSchema, { runId: s[1], body }), callOptions))
    if (s[2] === 'events') return json(await heartbeatClient.getRunEvents(create(HeartbeatRunQueryRequestSchema, { runId: s[1], query }), callOptions))
  }
  if (s[0] === 'heartbeat-attempts') return json(await heartbeatClient.listHeartbeatAttempts(create(HeartbeatQueryRequestSchema, { query }), callOptions))
  if (s[0] === 'prompt-preview') return json(await heartbeatClient.previewPrompt(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
  if (s[0] === 'prompt-preview-structured') return json(await heartbeatClient.previewPromptStructured(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
  if (s[0] === 'heartbeats') {
    if (s[1] === 'control') {
      if (s.length === 2) return json(await heartbeatClient.getHeartbeatControl(create(HeartbeatEmptyRequestSchema), callOptions))
      if (s[2] === 'policy') return json(await heartbeatClient.updateHeartbeatControlPolicy(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
      if (s[2] === 'pause') return json(await heartbeatClient.pauseHeartbeatControl(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
      if (s[2] === 'resume') return json(await heartbeatClient.resumeHeartbeatControl(create(HeartbeatJsonMutationRequestSchema, { body }), callOptions))
    }
    if (s[1] === 'running' && s.length === 2) return json(await heartbeatClient.listRunning(create(HeartbeatEmptyRequestSchema), callOptions))
    if (s[1] === 'running' && s[4] === 'stop') return json(await heartbeatClient.stopRunning(create(HeartbeatMemberMutationRequestSchema, { teamId: s[2], agentId: s[3], body, query }), callOptions))
  }
  if (s[0] !== 'teams' || !s[1]) return { handled: false }
  if (s[2] === 'knowledge') return routeKnowledgeRequest(s, method, rawBody, query, callOptions)
  const teamId = s[1]
  if (s[2] === 'heartbeats') {
    if (s.length === 3) return json(await heartbeatClient.listHeartbeats(create(HeartbeatTeamRequestSchema, { teamId }), callOptions))
    if (s[3] === 'control') {
      if (s.length === 4) return json(await heartbeatClient.getTeamHeartbeatControl(create(HeartbeatTeamRequestSchema, { teamId }), callOptions))
      const request = create(HeartbeatTeamMutationRequestSchema, { teamId, body, query })
      if (s[4] === 'policy') return json(await heartbeatClient.updateTeamHeartbeatControlPolicy(request, callOptions))
      if (s[4] === 'pause') return json(await heartbeatClient.pauseTeamHeartbeatControl(request, callOptions))
      if (s[4] === 'resume') return json(await heartbeatClient.resumeTeamHeartbeatControl(request, callOptions))
    }
    if (s[3] === 'logs') return json(await heartbeatClient.listTeamLogs(create(HeartbeatTeamQueryRequestSchema, { teamId, query }), callOptions))
    const agentId = s[3]
    if (!agentId) return { handled: false }
    if (s.length === 4) {
      if (method === 'GET') return json(await heartbeatClient.getHeartbeat(create(HeartbeatMemberRequestSchema, { teamId, agentId }), callOptions))
      if (method === 'DELETE') return json(await heartbeatClient.deleteHeartbeat(create(HeartbeatMemberRequestSchema, { teamId, agentId }), callOptions))
      const request = create(HeartbeatMemberMutationRequestSchema, { teamId, agentId, body, query })
      return method === 'POST' ? json(await heartbeatClient.createHeartbeat(request, callOptions)) : json(await heartbeatClient.updateHeartbeat(request, callOptions))
    }
    if (s[4] === 'trigger') return json(await heartbeatClient.triggerHeartbeat(create(HeartbeatMemberMutationRequestSchema, { teamId, agentId, body, query }), callOptions))
    if (s[4] === 'logs' && s.length === 5) return json(await heartbeatClient.listLogs(create(HeartbeatMemberQueryRequestSchema, { teamId, agentId, query }), callOptions))
    if (s[4] === 'logs' && s[5]) return json(await heartbeatClient.getLog(create(HeartbeatLogRequestSchema, { teamId, agentId, logId: s[5] }), callOptions))
  }
  if (s[2] === 'trigger') return json(await heartbeatClient.triggerTeam(create(HeartbeatTeamMutationRequestSchema, { teamId, body, query }), callOptions))
  if (s[2] === 'execution-status') return json(await heartbeatClient.getTeamExecutionStatus(create(HeartbeatTeamRequestSchema, { teamId }), callOptions))
  if (s[2] === 'queue' && s[3] === 'running') return json(await heartbeatClient.clearTeamQueueRunning(create(HeartbeatMemberMutationRequestSchema, { teamId, agentId: s[4], body, query }), callOptions))
  if (s[2] === 'members' && s[3] && s[4]) {
    const member = create(HeartbeatMemberRequestSchema, { teamId, agentId: s[3] })
    const mutation = create(HeartbeatMemberMutationRequestSchema, { teamId, agentId: s[3], body, query })
    if (s[4] === 'responsibilities') return method === 'GET' ? json(await heartbeatClient.getResponsibilities(member, callOptions)) : json(await heartbeatClient.setResponsibilities(mutation, callOptions))
    if (s[4] === 'heartbeat-instructions') return method === 'GET' ? json(await heartbeatClient.getHeartbeatInstructions(member, callOptions)) : json(await heartbeatClient.setHeartbeatInstructions(mutation, callOptions))
    if (s[4] === 'context') return json(await heartbeatClient.getMemberContext(member, callOptions))
    if (s[4] === 'handoff') return method === 'GET' ? json(await heartbeatClient.getLastHandoff(member, callOptions)) : json(await heartbeatClient.clearLastHandoff(mutation, callOptions))
  }
  if (s[2] === 'handoff-history') return method === 'GET' ? json(await heartbeatClient.getHandoffHistory(create(HeartbeatTeamQueryRequestSchema, { teamId, query }), callOptions)) : json(await heartbeatClient.clearHandoffHistory(create(HeartbeatTeamMutationRequestSchema, { teamId, body, query }), callOptions))
  if (s[2] === 'tasks' && s.length === 3) return method === 'GET' ? json(await heartbeatClient.getTaskBoard(create(HeartbeatTeamQueryRequestSchema, { teamId, query }), callOptions)) : json(await heartbeatClient.addTask(create(HeartbeatTeamMutationRequestSchema, { teamId, body, query }), callOptions))
  if (s[2] === 'tasks' && s[3]) { const request = create(HeartbeatTaskMutationRequestSchema, { teamId, taskId: s[3], body }); return method === 'DELETE' ? json(await heartbeatClient.deleteTask(request, callOptions)) : json(await heartbeatClient.updateTask(request, callOptions)) }
  if (s[2] === 'retention') return json(await heartbeatClient.getRetention(create(HeartbeatTeamRequestSchema, { teamId }), callOptions))
  if (s[2] === 'prune') return json(await heartbeatClient.pruneSharedState(create(HeartbeatTeamMutationRequestSchema, { teamId, body, query }), callOptions))
  if (s[2] === 'prompt-matrix') return json(await heartbeatClient.previewPromptMatrix(create(HeartbeatTeamQueryRequestSchema, { teamId, query }), callOptions))
  return { handled: false }
}

/**
 * Route a legacy endpoint-shaped request to the generated heartbeat client.
 * Callers fall back to REST only for the endpoints that have not migrated yet.
 */
export async function connectHeartbeatRequestPath(endpoint: string, options?: RequestInit): Promise<HeartbeatRequestResult> {
  const parsed = new URL(endpoint, 'http://prompt-manager.local')
  const s = parsed.pathname.split('/').filter(Boolean).map(decodeURIComponent)
  const method = (options?.method ?? 'GET').toUpperCase()
  const body = typeof options?.body === 'string' && options.body ? JSON.parse(options.body) as JsonValue : undefined
  const query = Object.fromEntries(parsed.searchParams.entries())
  const callOptions = options?.headers
    ? { headers: options.headers, ...(options.signal ? { signal: options.signal } : {}) }
    : options?.signal ? { signal: options.signal } : undefined
  return connectHeartbeatRequest(s, method, body, query, callOptions)
}

export async function previewPrompt(agentId: string, teamId?: string) {
  const result = await connectHeartbeatRequestPath('/prompt-preview', {
    method: 'POST',
    body: JSON.stringify({ agentId, teamId }),
  })
  if (!result.handled) throw new Error('Prompt preview route unavailable')
  return result.data as { agentId: string; teamId?: string; prompt: string }
}

export async function previewPromptStructured(agentId: string, teamId?: string): Promise<StructuredPromptPreviewResponse> {
  const result = await connectHeartbeatRequestPath('/prompt-preview-structured', {
    method: 'POST',
    body: JSON.stringify({ agentId, teamId }),
  })
  if (!result.handled) throw new Error('Structured prompt preview route unavailable')
  const parsed = parseOrThrow(StructuredPromptPreviewResponseSchema, result.data, '/prompt-preview-structured')
  if (parsed.agentId !== agentId || (parsed.teamId || undefined) !== teamId) {
    throw new Error('Prompt preview identity mismatch')
  }
  return parsed
}

export async function getTeamPromptMatrix(teamId: string): Promise<TeamPromptMatrixResponse> {
  const result = await connectHeartbeatRequestPath(`/teams/${encodeURIComponent(teamId)}/prompt-matrix`, { method: 'GET' })
  if (!result.handled) throw new Error('Prompt matrix route unavailable')
  return parseOrThrow(TeamPromptMatrixResponseSchema, result.data, `/teams/${teamId}/prompt-matrix`)
}
