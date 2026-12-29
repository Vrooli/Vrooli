/**
 * Agent Service - Agent state machine, animations, and API functions.
 *
 * This is the new service for agents, which replaces the legacy member service.
 * For 3D animation and state machine, use memberService.ts which provides
 * shared animation utilities that work for both agents and members.
 *
 * Provides:
 * - Agent API wrapper with caching
 * - Conversion utilities between agent and member formats
 * - Graceful handling of validation errors
 */

import { Code, ConnectError } from '@connectrpc/connect'
import * as agentsApi from '@/lib/api/agents'
import { createCacheManager } from '@/lib/cache'
import { ValidationError } from '@/lib/schemas/safeParse'
import type {
  Agent,
  CreateAgentRequest,
  UpdateAgentRequest,
  AgentFileEntry,
  AgentFileCreateRequest,
  AgentFileRenameRequest,
  PromptPreviewResponse,
  StructuredPromptPreviewResponse,
  AgentTeamMembership,
  TeamPromptMatrixResponse,
} from '@/lib/schemas/agent.schema'
import type { AgentFileTemplate } from '@/lib/schemas/template.schema'

// Create cache for agents list
const agentsCache = createCacheManager<Agent[]>()

/**
 * Invalidate all caches. Call after mutations.
 */
export function invalidateCache(): void {
  agentsCache.invalidate()
}

/**
 * Get all agents with caching.
 *
 * @param forceRefresh - Skip cache and fetch fresh data
 * @returns Array of all agents (empty array on validation errors)
 */
export async function getAgents(forceRefresh = false): Promise<Agent[]> {
  const cached = agentsCache.getIfValid(forceRefresh)
  if (cached) {
    return cached
  }

  try {
    const data = await agentsApi.getAgents()
    agentsCache.set(data)
    return data
  } catch (error) {
    if (error instanceof ValidationError) {
      console.warn('[agentService] Invalid API response for getAgents:', error.message)
      return []
    }
    throw error
  }
}

/**
 * Get a single agent by ID.
 * Uses cached data if available, otherwise fetches.
 *
 * @param id - Agent ID
 * @returns The agent, or undefined if not found or invalid
 */
export async function getAgent(id: string): Promise<Agent | undefined> {
  // Try cache first
  const cached = agentsCache.getIfValid()
  if (cached) {
    const cachedAgent = cached.find((a) => a.id === id)
    if (cachedAgent) return cachedAgent
  }

  // Fetch from API
  try {
    return await agentsApi.getAgent(id)
  } catch (error) {
    if (error instanceof ValidationError) {
      console.warn(`[agentService] Invalid API response for agent ${id}:`, error.message)
      return undefined
    }
    console.error(`[agentService] Failed to get agent ${id}:`, error)
    return undefined
  }
}

/**
 * Create a new agent.
 *
 * @param request - Create request data
 * @returns The created agent
 * @throws ValidationError if API response is invalid
 */
export async function createAgent(request: CreateAgentRequest): Promise<Agent> {
  const agent = await agentsApi.createAgent(request)
  invalidateCache()
  return agent
}

/**
 * Update an agent.
 *
 * @param id - Agent ID to update
 * @param updates - Fields to update
 * @returns The updated agent
 * @throws ValidationError if API response is invalid
 */
export async function updateAgent(id: string, updates: UpdateAgentRequest): Promise<Agent> {
  const agent = await agentsApi.updateAgent(id, updates)
  invalidateCache()
  return agent
}

/**
 * Get AGENT.md content for an agent.
 */
export async function getAgentSoul(agentId: string): Promise<string> {
  const response = await agentsApi.getAgentSoul(agentId)
  return response.content
}

/**
 * Update AGENT.md content for an agent.
 */
export async function setAgentSoul(agentId: string, content: string): Promise<void> {
  await agentsApi.setAgentSoul(agentId, content)
}

/**
 * Distinct failure reasons the Files tab can present for a file request.
 * `empty` is a successful response with zero entries and is not an error.
 */
export type AgentFilesErrorKind = 'missing' | 'denied' | 'unavailable'

export interface AgentFilesError {
  kind: AgentFilesErrorKind
  /** Short heading shown in the Files sidebar. */
  title: string
  /** Human-readable, non-technical explanation. */
  description: string
}

/**
 * Classify a file-request failure at the transport boundary so the UI can show
 * an accurate state (missing / denied / unavailable) instead of one generic
 * "Unable to load files" message for every cause.
 */
export function classifyAgentFilesError(error: unknown): AgentFilesError {
  if (error instanceof ConnectError) {
    switch (error.code) {
      case Code.NotFound:
        return {
          kind: 'missing',
          title: 'Agent not found',
          description: 'This agent is missing or was removed, so its files cannot be shown.',
        }
      case Code.PermissionDenied:
      case Code.Unauthenticated:
        return {
          kind: 'denied',
          title: 'Files access denied',
          description: 'You do not have permission to view this agent\u2019s files.',
        }
      case Code.Unavailable:
      case Code.DeadlineExceeded:
        return {
          kind: 'unavailable',
          title: 'Files unavailable',
          description: 'The server is unreachable. Check that the API is running and try again.',
        }
    }
  }
  if (error instanceof ValidationError) {
    return {
      kind: 'unavailable',
      title: 'Files unavailable',
      description: 'The server returned an unexpected files response. Retry or check the API version.',
    }
  }
  return {
    kind: 'unavailable',
    title: 'Unable to load files',
    description: 'Check the API server and try again.',
  }
}

/**
 * List files in an agent folder.
 */
export async function listAgentFiles(agentId: string): Promise<AgentFileEntry[]> {
  const response = await agentsApi.listAgentFiles(agentId)
  return response.files
}

/**
 * List available agent file templates.
 */
export async function listAgentFileTemplates(): Promise<AgentFileTemplate[]> {
  const response = await agentsApi.getAgentFileTemplates()
  return response.templates
}

/**
 * Get file content for an agent file.
 */
export async function getAgentFileContent(agentId: string, path: string): Promise<string> {
  const response = await agentsApi.getAgentFileContent(agentId, path)
  return response.content
}

/**
 * Update file content for an agent file.
 */
export async function setAgentFileContent(agentId: string, path: string, content: string): Promise<void> {
  await agentsApi.setAgentFileContent(agentId, path, content)
}

/**
 * Create a new file for an agent.
 */
export async function createAgentFile(agentId: string, request: AgentFileCreateRequest): Promise<void> {
  await agentsApi.createAgentFile(agentId, request)
}

/**
 * Rename an agent file.
 */
export async function renameAgentFile(agentId: string, request: AgentFileRenameRequest): Promise<void> {
  await agentsApi.renameAgentFile(agentId, request)
}

/**
 * Delete an agent file.
 */
export async function deleteAgentFile(agentId: string, path: string): Promise<void> {
  await agentsApi.deleteAgentFile(agentId, path)
}

/**
 * Preview the constructed prompt for an agent.
 */
export async function previewAgentPrompt(agentId: string, teamId?: string): Promise<PromptPreviewResponse> {
  return agentsApi.previewPrompt(agentId, teamId)
}

/**
 * Preview the constructed prompt for an agent as structured sections.
 */
export async function previewAgentPromptStructured(agentId: string, teamId?: string): Promise<StructuredPromptPreviewResponse> {
  return agentsApi.previewPromptStructured(agentId, teamId)
}

/**
 * Get the prompt matrix for all agents in a team.
 */
export async function getTeamPromptMatrix(teamId: string): Promise<TeamPromptMatrixResponse> {
  return agentsApi.getTeamPromptMatrix(teamId)
}

/**
 * Get team memberships for an agent.
 *
 * @param agentId - Agent ID
 * @returns Array of team memberships (empty array on errors)
 */
export async function getAgentTeams(agentId: string): Promise<AgentTeamMembership[]> {
  try {
    const response = await agentsApi.getAgentTeams(agentId)
    return response.memberships
  } catch (error) {
    if (error instanceof ValidationError) {
      console.warn(`[agentService] Invalid API response for agent teams ${agentId}:`, error.message)
      return []
    }
    console.error(`[agentService] Failed to get agent teams ${agentId}:`, error)
    return []
  }
}

/**
 * Delete an agent.
 *
 * @param id - Agent ID to delete
 */
export async function deleteAgent(id: string): Promise<void> {
  await agentsApi.deleteAgent(id)
  invalidateCache()
}

// Re-export animation utilities from agentAnimationService for convenience
