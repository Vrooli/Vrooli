import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useLocalProfile } from '@/components/account/localProfile'
import { listWorldTeams } from '@/lib/api/teams'
import type { Team } from '@/lib/schemas/team.schema'

export interface TeamDirectoryEntry extends Team {
  memberIds: string[]
}

export interface TeamDirectory {
  entries: TeamDirectoryEntry[]
  rosters: Record<string, { agentIds?: string[] }>
  ready: boolean
  error: boolean
}

const emptyRosters: Record<string, { agentIds?: string[] }> = {}

/**
 * Team directory shared with the world roster. Uses the same query key as
 * `useWorldRoster` so Teams and World never fetch separate copies.
 */
export function useTeamDirectory(): TeamDirectory {
  const { profile, error: profileError } = useLocalProfile()
  const query = useQuery({
    queryKey: ['teams', { roster: true, scope: profile?.scope }],
    queryFn: listWorldTeams,
    staleTime: 60_000,
    gcTime: 10 * 60_000,
    enabled: Boolean(profile || profileError),
    retry: false,
  })
  return useMemo(() => {
    const rosters = query.data?.rosters ?? emptyRosters
    return {
      entries: (query.data?.teams ?? []).map(team => ({
        ...team,
        memberIds: rosters[team.id]?.agentIds ?? [],
      })),
      rosters,
      ready: query.isSuccess,
      error: query.isError,
    }
  }, [query.data, query.isSuccess, query.isError])
}

export type TeamPurposeGroup = 'leadership' | 'supervision' | 'delivery' | 'other'

export const purposeGroupLabels: Record<TeamPurposeGroup, string> = {
  leadership: 'Standing teams',
  supervision: 'Supervision',
  delivery: 'Finite delivery',
  other: 'Other teams',
}

export const purposeLabels: Record<string, string> = {
  'domain-stewardship': 'Domain stewardship',
  supervision: 'Supervision',
  delivery: 'Delivery',
}

export const lifetimeLabels: Record<string, string> = {
  standing: 'Standing',
  finite: 'Finite',
}

export function purposeGroup(team: Pick<Team, 'purpose' | 'lifetime'>): TeamPurposeGroup {
  if (team.purpose === 'supervision') return 'supervision'
  if (team.purpose === 'delivery' || team.lifetime === 'finite') return 'delivery'
  if (team.purpose === 'domain-stewardship' || team.lifetime === 'standing') return 'leadership'
  return 'other'
}
