import { create, fromJson, toJson } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import {
  AgentsService,
  AgentSchema as AgentProtoSchema,
  CreateAgentRequestSchema as CreateAgentRequestProtoSchema,
  CreateFileRequestSchema as CreateAgentFileRequestProtoSchema,
  DeleteAgentRequestSchema as DeleteAgentRequestProtoSchema,
  DeleteFileRequestSchema as DeleteAgentFileRequestProtoSchema,
  FileContentSchema as AgentFileContentProtoSchema,
  GetAgentRequestSchema as GetAgentRequestProtoSchema,
  GetFileRequestSchema as GetAgentFileRequestProtoSchema,
  GetSoulRequestSchema as GetSoulRequestProtoSchema,
  ListAgentsRequestSchema as ListAgentsRequestProtoSchema,
  ListAgentTeamsRequestSchema as ListAgentTeamsRequestProtoSchema,
  ListAgentTeamsResponseSchema as ListAgentTeamsResponseProtoSchema,
  ListFilesRequestSchema as ListAgentFilesRequestProtoSchema,
  ListFilesResponseSchema as ListAgentFilesResponseProtoSchema,
  RenameFileRequestSchema as RenameAgentFileRequestProtoSchema,
  SetFileRequestSchema as SetAgentFileRequestProtoSchema,
  SetSoulRequestSchema as SetSoulRequestProtoSchema,
  SoulSchema as SoulProtoSchema,
  UpdateAgentRequestSchema as UpdateAgentRequestProtoSchema,
} from '@vrooli/proto-types/prompt-manager/v1/agents/agents_pb'
import {
  TemplatesService,
  ListAgentFileTemplatesRequestSchema as ListAgentFileTemplatesRequestProtoSchema,
  ListAgentFileTemplatesResponseSchema as ListAgentFileTemplatesResponseProtoSchema,
} from '@vrooli/proto-types/prompt-manager/v1/templates/templates_pb'
import {
  AgentArraySchema,
  AgentSchema,
  AgentTeamsResponseSchema,
  AgentFileContentResponseSchema,
  AgentFileListResponseSchema,
  SoulResponseSchema,
  type Agent,
  type AgentFileContentResponse,
  type AgentFileCreateRequest,
  type AgentFileListResponse,
  type AgentFileRenameRequest,
  type AgentTeamsResponse,
  type CreateAgentRequest,
  type UpdateAgentRequest,
  type SoulResponse,
} from '@/lib/schemas/agent.schema'
import { AgentFileTemplateListResponseSchema, type AgentFileTemplateListResponse } from '@/lib/schemas/template.schema'
import { parseOrThrow } from '@/lib/schemas/safeParse'
import { resolvePromptManagerConnectBase, toProtoJson } from './core'
export {
  getTeamPromptMatrix,
  previewPrompt,
  previewPromptStructured,
} from './heartbeat'

const transport = createConnectTransport({ baseUrl: resolvePromptManagerConnectBase() })
const agentsClient = createClient(AgentsService, transport)
const templatesClient = createClient(TemplatesService, transport)

export async function getAgents(): Promise<Agent[]> {
  const response = await agentsClient.listAgents(create(ListAgentsRequestProtoSchema))
  return parseOrThrow(AgentArraySchema, response.agents.map(agent => toJson(AgentProtoSchema, agent)), 'AgentsService.ListAgents')
}

export async function getAgent(id: string): Promise<Agent> {
  const response = await agentsClient.getAgent(create(GetAgentRequestProtoSchema, { id }))
  return parseOrThrow(AgentSchema, toJson(AgentProtoSchema, response), 'AgentsService.GetAgent')
}

export async function createAgent(agent: CreateAgentRequest): Promise<Agent> {
  const response = await agentsClient.createAgent(fromJson(CreateAgentRequestProtoSchema, toProtoJson({ agent })))
  return parseOrThrow(AgentSchema, toJson(AgentProtoSchema, response), 'AgentsService.CreateAgent')
}

export async function updateAgent(id: string, updates: UpdateAgentRequest): Promise<Agent> {
  const response = await agentsClient.updateAgent(fromJson(UpdateAgentRequestProtoSchema, toProtoJson({
    id,
    agent: updates,
    updateMask: Object.keys(updates).join(','),
  })))
  return parseOrThrow(AgentSchema, toJson(AgentProtoSchema, response), 'AgentsService.UpdateAgent')
}

export async function deleteAgent(id: string): Promise<void> {
  await agentsClient.deleteAgent(create(DeleteAgentRequestProtoSchema, { id }))
}

export async function getAgentSoul(id: string): Promise<SoulResponse> {
  const response = await agentsClient.getSoul(create(GetSoulRequestProtoSchema, { id }))
  return parseOrThrow(SoulResponseSchema, toJson(SoulProtoSchema, response), 'AgentsService.GetSoul')
}

export async function setAgentSoul(id: string, content: string): Promise<SoulResponse> {
  const response = await agentsClient.setSoul(create(SetSoulRequestProtoSchema, { id, content }))
  return parseOrThrow(SoulResponseSchema, toJson(SoulProtoSchema, response), 'AgentsService.SetSoul')
}

export async function listAgentFiles(id: string): Promise<AgentFileListResponse> {
  const response = await agentsClient.listFiles(create(ListAgentFilesRequestProtoSchema, { id }))
  return parseOrThrow(AgentFileListResponseSchema, toJson(ListAgentFilesResponseProtoSchema, response), 'AgentsService.ListFiles')
}

export async function getAgentFileTemplates(): Promise<AgentFileTemplateListResponse> {
  const response = await templatesClient.listAgentFileTemplates(create(ListAgentFileTemplatesRequestProtoSchema))
  return parseOrThrow(AgentFileTemplateListResponseSchema, toJson(ListAgentFileTemplatesResponseProtoSchema, response), 'TemplatesService.ListAgentFileTemplates')
}

export async function getAgentFileContent(id: string, path: string): Promise<AgentFileContentResponse> {
  const response = await agentsClient.getFile(create(GetAgentFileRequestProtoSchema, { id, path }))
  return parseOrThrow(AgentFileContentResponseSchema, toJson(AgentFileContentProtoSchema, response), 'AgentsService.GetFile')
}

export async function setAgentFileContent(id: string, path: string, content: string): Promise<void> {
  await agentsClient.setFile(create(SetAgentFileRequestProtoSchema, { id, path, content }))
}

export async function createAgentFile(id: string, request: AgentFileCreateRequest): Promise<void> {
  await agentsClient.createFile(fromJson(CreateAgentFileRequestProtoSchema, toProtoJson({ id, ...request })))
}

export async function renameAgentFile(id: string, request: AgentFileRenameRequest): Promise<void> {
  await agentsClient.renameFile(create(RenameAgentFileRequestProtoSchema, { id, ...request }))
}

export async function deleteAgentFile(id: string, path: string): Promise<void> {
  await agentsClient.deleteFile(create(DeleteAgentFileRequestProtoSchema, { id, path }))
}

export async function getAgentTeams(id: string): Promise<AgentTeamsResponse> {
  const response = await agentsClient.listAgentTeams(create(ListAgentTeamsRequestProtoSchema, { id }))
  return parseOrThrow(AgentTeamsResponseSchema, toJson(ListAgentTeamsResponseProtoSchema, response), 'AgentsService.ListAgentTeams')
}
