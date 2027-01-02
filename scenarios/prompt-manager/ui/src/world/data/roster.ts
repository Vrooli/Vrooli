/**
 * The team graph as the sim wants it: teams with member ids and agents with
 * colours and skill counts. Sourced from the existing team and agent hooks.
 */
import { useQuery } from '@tanstack/react-query'
import { useWorldGraph } from './useWorldGraph'
import { useMemo } from 'react'
import { useAgentData } from '@/hooks/useAgentData'
import { useLocalProfile } from '@/components/account/localProfile'
import { listWorldTeams } from '@/lib/api/teams'
import type { Agent, GraphResponse } from '@/lib/schemas'
import type { AgentInput, TeamInput } from './types'
import { contractorMembersFromObservations, useEffortObservations } from '@/services/effortService'

export interface WorldRoster {
  teams: TeamInput[]
  agents: AgentInput[]
  ready: boolean
  chatReady: boolean
}

/** Skills per agent from the graph: edges from an agent node to skill nodes. */
export function skillCounts(graph: GraphResponse | undefined): Record<string, number> {
  const counts: Record<string, number> = {}
  if (!graph) return counts
  const { nodes, edges } = graph.graph
  const skills = new Set(nodes.filter((n) => n.type === 'skill').map((n) => n.id))
  const agents = new Map(nodes.filter((n) => n.type === 'agent').map((n) => [n.id, n]))
  for (const edge of edges) {
    if (agents.has(edge.from) && skills.has(edge.to)) counts[edge.from] = (counts[edge.from] ?? 0) + 1
  }
  return counts
}

export function agentToInput(agent: Agent, skillCount = 0): AgentInput {
  return {
    id: agent.id,
    name: agent.displayName,
    colors: agent.appearance ? { body: agent.appearance.body, head: agent.appearance.head, accent: agent.appearance.accent } : undefined,
    skillCount,
  }
}

const empty: Awaited<ReturnType<typeof listWorldTeams>> = { teams: [], rosters: {} }

export function completeRoster(count: number, ids?: string[]) {
  return !!ids && ids.length === count && new Set(ids).size === count && ids.every(id => id.trim() !== '')
}

export function useWorldRoster(options: { includeGraph?: boolean; includeEffort?: boolean } = {}): WorldRoster {
  const includeGraph = options.includeGraph ?? true
  const includeEffort = options.includeEffort ?? true
  const { profile, error } = useLocalProfile()
  const { data = empty, isPending: teamsLoading, isError: teamsError } = useQuery({
    queryKey: ['teams', { roster: true, scope: profile?.scope }],
    queryFn: () => listWorldTeams(),
    staleTime: 60_000,
    enabled: Boolean(profile || error),
    gcTime: 10 * 60_000,
    retry: false,
  })
  const { teams, rosters } = data
  const { agents, isLoading: agentsLoading, isError: agentsError } = useAgentData()
  // The full graph is 800 KB+ and is only needed for the world and profile
  // skill counts. Directory, chats, tasks and activity never fetch it.
  const graph = useWorldGraph(includeGraph)
  const effortRefs = useMemo(() => includeEffort ? teams.flatMap((team) => team.effortRefs ?? []) : [], [teams, includeEffort])
  const effort = useEffortObservations('', effortRefs)
  const chatReady = !teamsLoading && !agentsLoading && !teamsError && !agentsError &&
    teams.every(team => completeRoster(team.memberCount, rosters[team.id]?.agentIds))
  return useMemo(() => {
    const counts = includeGraph ? skillCounts(graph.data) : {}
    const teamInputs: TeamInput[] = teams.map((team) => ({
      id: team.id,
      name: team.displayName,
      memberIds: rosters[team.id]?.agentIds ?? [],
      managedTeamIds: team.managedTeamIds ?? [],
    }))
    const contractors = contractorMembersFromObservations(effort.data ?? { boards: [], unavailable: [] }, effortRefs)
    const contractorTeamByEffort = new Map<string, string>()
    teams.forEach((team) => (team.effortRefs ?? []).forEach((ref) => contractorTeamByEffort.set(ref, team.id)))
    const contractorTeams = new Map<string, string[]>()
    contractors.forEach((contractor) => {
      const teamId = contractorTeamByEffort.get(contractor.effortRef)
      if (!teamId) return
      const ids = contractorTeams.get(teamId) ?? []
      ids.push(contractor.id)
      contractorTeams.set(teamId, ids)
    })
    return {
      teams: teamInputs.map((team) => ({ ...team, memberIds: [...team.memberIds, ...(contractorTeams.get(team.id) ?? [])] })),
      agents: [
        ...agents.map((agent) => agentToInput(agent, counts[agent.id] ?? counts[`agent:${agent.id}`] ?? 0)),
        ...contractors.map((contractor) => ({ id: contractor.id, name: contractor.displayName, memberType: 'contractor' as const })),
      ],
      chatReady,
      ready: !teamsLoading && !agentsLoading && (!effortRefs.length || effort.isFetched),
    }
  }, [teams, agents, chatReady, teamsLoading, agentsLoading, rosters, includeGraph, graph.data, effort.data, effort.isFetched, effortRefs])
}
