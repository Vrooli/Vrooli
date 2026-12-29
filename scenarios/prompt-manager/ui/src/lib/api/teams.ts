import { create, fromJson, toJson, type JsonValue } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import {
  AddKnowledgeRequestSchema,
  AddMemberRequestSchema,
  CloseKnowledgeRequestSchema,
  CreateTeamRequestSchema,
  DeleteKnowledgeRequestSchema,
  DeleteOrgChartEdgeRequestSchema,
  GetOrgChartRequestSchema,
  GetRolesRequestSchema,
  GetTeamRequestSchema,
  ListKnowledgeRequestSchema,
  ListTeamsRequestSchema,
  MemberSchema as MemberProtoSchema,
  OrgChartSchema as OrgChartProtoSchema,
  RemoveMemberRequestSchema,
  RoleSchema as RoleProtoSchema,
  SetOrgChartRequestSchema,
  SetRolesRequestSchema,
  TeamSchema as TeamProtoSchema,
  TeamDetailsSchema as TeamDetailsProtoSchema,
  TeamsService,
  UpdateMemberRequestSchema as UpdateMemberRequestProtoSchema,
  UpdateKnowledgeRequestSchema,
  UpdateOrgChartEdgeRequestSchema,
  UpdateTeamRequestSchema as UpdateTeamRequestProtoSchema,
} from '@vrooli/proto-types/prompt-manager/v1/teams/teams_pb'
import {
  OrgChartSchema,
  TeamArraySchema,
  TeamDetailsSchema,
  TeamMemberSchema,
  TeamRoleSchema,
  type AddMemberRequest,
  type CreateTeamRequest,
  type ManagedTeamEdge,
  type OrgChart,
  type OrgEdge,
  type Team,
  type TeamDetails,
  type TeamMember,
  type TeamRole,
  type UpdateMemberRequest,
  type UpdateTeamRequest,
} from '@/lib/schemas/team.schema'
import { parseOrThrow } from '@/lib/schemas/safeParse'
import { resolvePromptManagerConnectBase, toProtoJson } from './core'

const teamsClient = createClient(
  TeamsService,
  createConnectTransport({ baseUrl: resolvePromptManagerConnectBase() }),
)

export async function listTeams(includeRoster: boolean): Promise<{
  teams: Team[]
  rosters: Record<string, { agentIds?: string[] }>
}> {
  const response = await teamsClient.listTeams(create(ListTeamsRequestSchema, { includeRoster }))
  const teams = parseOrThrow(
    TeamArraySchema,
    response.teams.map(team => toJson(TeamProtoSchema, team)),
    'TeamsService.ListTeams',
  )
  const rosters: Record<string, { agentIds?: string[] }> = {}
  for (const [id, roster] of Object.entries(response.rosters)) {
    rosters[id] = { agentIds: roster.agentIds }
  }
  return { teams, rosters }
}

export const listWorldTeams = () => listTeams(true)

export async function getTeam(id: string): Promise<TeamDetails> {
  const response = await teamsClient.getTeam(create(GetTeamRequestSchema, { id }))
  return parseOrThrow(
    TeamDetailsSchema,
    toJson(TeamDetailsProtoSchema, response),
    'TeamsService.GetTeam',
  )
}

export async function updateTeam(id: string, updates: UpdateTeamRequest): Promise<TeamDetails> {
  const response = await teamsClient.updateTeam(fromJson(UpdateTeamRequestProtoSchema, toProtoJson({
    id,
    team: updates,
    updateMask: Object.keys(updates).join(','),
  })))
  return parseOrThrow(
    TeamDetailsSchema,
    toJson(TeamDetailsProtoSchema, response),
    'TeamsService.UpdateTeam',
  )
}

export async function createTeam(team: CreateTeamRequest): Promise<TeamDetails> {
  const response = await teamsClient.createTeam(fromJson(CreateTeamRequestSchema, toProtoJson({ team })))
  return parseOrThrow(
    TeamDetailsSchema,
    toJson(TeamDetailsProtoSchema, response),
    'TeamsService.CreateTeam',
  )
}

export async function addTeamMember(teamId: string, request: AddMemberRequest): Promise<TeamMember> {
  const response = await teamsClient.addMember(create(AddMemberRequestSchema, {
    teamId,
    agentId: request.agentId,
    roles: request.roles ?? [],
  }))
  return parseOrThrow(
    TeamMemberSchema,
    toJson(MemberProtoSchema, response),
    'TeamsService.AddMember',
  )
}

export async function updateTeamMember(
  teamId: string,
  agentId: string,
  request: UpdateMemberRequest,
): Promise<TeamMember> {
  const response = await teamsClient.updateMember(create(UpdateMemberRequestProtoSchema, {
    teamId,
    agentId,
    roles: request.roles ?? [],
    ...(request.status !== undefined ? { status: request.status } : {}),
  }))
  return parseOrThrow(
    TeamMemberSchema,
    toJson(MemberProtoSchema, response),
    'TeamsService.UpdateMember',
  )
}

export async function removeTeamMember(teamId: string, agentId: string): Promise<void> {
  await teamsClient.removeMember(create(RemoveMemberRequestSchema, { teamId, agentId }))
}

export async function getTeamRoles(teamId: string): Promise<TeamRole[]> {
  const response = await teamsClient.getRoles(create(GetRolesRequestSchema, { teamId }))
  return parseOrThrow(
    TeamRoleSchema.array(),
    response.roles.map(role => toJson(RoleProtoSchema, role)),
    'TeamsService.GetRoles',
  )
}

export async function setTeamRoles(teamId: string, roles: TeamRole[]): Promise<TeamRole[]> {
  const response = await teamsClient.setRoles(fromJson(SetRolesRequestSchema, toProtoJson({ teamId, roles })))
  return parseOrThrow(
    TeamRoleSchema.array(),
    response.roles.map(role => toJson(RoleProtoSchema, role)),
    'TeamsService.SetRoles',
  )
}

export async function getTeamOrgChart(teamId: string): Promise<OrgChart> {
  const response = await teamsClient.getOrgChart(create(GetOrgChartRequestSchema, { teamId }))
  return parseOrThrow(OrgChartSchema, toJson(OrgChartProtoSchema, response), 'TeamsService.GetOrgChart')
}

export async function setTeamOrgChart(
  teamId: string,
  edges: OrgEdge[],
  managedTeamEdges: ManagedTeamEdge[],
): Promise<OrgChart> {
  const response = await teamsClient.setOrgChart(fromJson(SetOrgChartRequestSchema, toProtoJson({
    teamId,
    edges,
    managedTeamEdges,
  })))
  return parseOrThrow(OrgChartSchema, toJson(OrgChartProtoSchema, response), 'TeamsService.SetOrgChart')
}

export async function updateTeamOrgChartEdge(
  teamId: string,
  reportAgentId: string,
  managerAgentId: string,
): Promise<OrgChart> {
  const response = await teamsClient.updateOrgChartEdge(create(UpdateOrgChartEdgeRequestSchema, {
    teamId,
    reportAgentId,
    managerAgentId,
  }))
  return parseOrThrow(OrgChartSchema, toJson(OrgChartProtoSchema, response), 'TeamsService.UpdateOrgChartEdge')
}

export async function deleteTeamOrgChartEdge(teamId: string, reportAgentId: string): Promise<OrgChart> {
  const response = await teamsClient.deleteOrgChartEdge(create(DeleteOrgChartEdgeRequestSchema, {
    teamId,
    reportAgentId,
  }))
  return parseOrThrow(OrgChartSchema, toJson(OrgChartProtoSchema, response), 'TeamsService.DeleteOrgChartEdge')
}

export interface TeamKnowledgeEntry {
  id: string
  at: string
  topic: string
  content: string
  source?: string
  supersedes?: string
  caller: string
  caller_note?: string
  attribution: JsonValue
  closure?: JsonValue
}

export interface TeamKnowledgeList {
  teamId: string
  entries: TeamKnowledgeEntry[]
  total?: number
}

type KnowledgeCallOptions = { headers?: HeadersInit; signal?: AbortSignal }
type KnowledgeRouteResult = { handled: true; data: unknown } | { handled: false }

function knowledgeEntryFromProto(entry: {
  id: string
  at: string
  topic: string
  content: string
  source: string
  supersedes: string
  caller: string
  callerNote: string
  attribution?: JsonValue
  closure?: unknown
}): TeamKnowledgeEntry {
  return {
    id: entry.id,
    at: entry.at,
    topic: entry.topic,
    content: entry.content,
    ...(entry.source ? { source: entry.source } : {}),
    ...(entry.supersedes ? { supersedes: entry.supersedes } : {}),
    caller: entry.caller,
    ...(entry.callerNote ? { caller_note: entry.callerNote } : {}),
    attribution: entry.attribution ?? {},
    ...(entry.closure ? { closure: entry.closure as JsonValue } : {}),
  }
}

/**
 * Route the legacy-shaped team knowledge endpoints to the generated Teams
 * Connect client. The UI models still use the snake_case REST field names;
 * this is the one compatibility boundary that converts them to protobuf.
 */
export async function routeKnowledgeRequest(
  segments: string[],
  method: string,
  body: JsonValue | undefined,
  query: Record<string, string>,
  callOptions?: KnowledgeCallOptions,
): Promise<KnowledgeRouteResult> {
  if (segments[0] !== 'teams' || !segments[1] || segments[2] !== 'knowledge') {
    return { handled: false }
  }
  const teamId = segments[1]
  const knowledgeId = segments[3]
  const record = body && typeof body === 'object' && !Array.isArray(body)
    ? body as Record<string, JsonValue>
    : {}
  if (!knowledgeId) {
    if (method === 'GET') {
      const request = create(ListKnowledgeRequestSchema, {
        teamId,
        topic: query.topic ?? '',
        topicPrefix: query.topic_prefix ?? '',
        last: query.last ? Number(query.last) || 0 : 0,
        includeClosed: query.include_closed === 'true',
      })
      const response = await teamsClient.listKnowledge(request, callOptions)
      return {
        handled: true,
        data: {
          teamId: response.teamId || teamId,
          entries: response.entries.map(knowledgeEntryFromProto),
          total: response.total,
        } satisfies TeamKnowledgeList,
      }
    }
    if (method === 'POST') {
      const response = await teamsClient.addKnowledge(create(AddKnowledgeRequestSchema, {
        teamId,
        topic: typeof record.topic === 'string' ? record.topic : '',
        content: typeof record.content === 'string' ? record.content : '',
        callerNote: typeof record.caller_note === 'string' ? record.caller_note : '',
        source: typeof record.source === 'string' ? record.source : '',
        supersedes: typeof record.supersedes === 'string' ? record.supersedes : '',
      }), callOptions)
      return { handled: true, data: knowledgeEntryFromProto(response) }
    }
    return { handled: false }
  }
  if (segments[4] === 'close' && method === 'POST') {
    const response = await teamsClient.closeKnowledge(create(CloseKnowledgeRequestSchema, {
      teamId,
      knowledgeId,
      reason: typeof record.reason === 'string' ? record.reason : '',
      ref: typeof record.ref === 'string' ? record.ref : '',
      note: typeof record.note === 'string' ? record.note : '',
    }), callOptions)
    return { handled: true, data: knowledgeEntryFromProto(response) }
  }
  if (method === 'DELETE') {
    await teamsClient.deleteKnowledge(create(DeleteKnowledgeRequestSchema, { teamId, knowledgeId }), callOptions)
    return { handled: true, data: undefined }
  }
  if (method === 'PUT' || method === 'PATCH') {
    const request = create(UpdateKnowledgeRequestSchema, {
      teamId,
      knowledgeId,
      ...(typeof record.topic === 'string' ? { topic: record.topic } : {}),
      ...(typeof record.content === 'string' ? { content: record.content } : {}),
      ...(typeof record.source === 'string' ? { source: record.source } : {}),
      ...(typeof record.supersedes === 'string' ? { supersedes: record.supersedes } : {}),
    })
    const response = await teamsClient.updateKnowledge(request, callOptions)
    return { handled: true, data: knowledgeEntryFromProto(response) }
  }
  return { handled: false }
}
