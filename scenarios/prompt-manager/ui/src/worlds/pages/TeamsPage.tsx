import { useMemo, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { ChevronRight, Plus, Search, Users } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldRoster } from '@/world/data/roster'
import {
  purposeGroup,
  purposeGroupLabels,
  purposeLabels,
  lifetimeLabels,
  useTeamDirectory,
  type TeamDirectoryEntry,
  type TeamPurposeGroup,
} from '@/world/data/teams'
import { buildDefaultCreateTeamRequest } from '@/lib/schemas/team.schema'
import { createTeam } from '@/lib/api/teams'
import { listRunningAgents } from '@/services/heartbeatService'
import { teamDetailPath } from '@/app/routes/route-paths'

const groupOrder: TeamPurposeGroup[] = ['leadership', 'supervision', 'delivery', 'other']

function TeamCard({ team, memberNames, runningCount, nested }: {
  team: TeamDirectoryEntry
  memberNames: Map<string, string>
  runningCount: number
  nested?: boolean
}) {
  const lead = team.coordination.leadAgentId
    ? memberNames.get(team.coordination.leadAgentId) ?? team.coordination.leadAgentId
    : undefined
  const members = team.memberIds.length || team.memberCount
  return (
    <li data-nested={nested || undefined}>
      <Link className="pm-team-card" to={teamDetailPath(team.id)}>
        <span className="pm-team-card-icon" aria-hidden="true"><Users size={20} /></span>
        <span className="pm-team-card-copy">
          <span className="pm-team-card-title">
            <strong>{team.displayName}</strong>
            {team.archived && <span className="pm-worlds-pill" data-tone="mute">Archived</span>}
            {runningCount > 0 && <span className="pm-worlds-pill" data-tone="gold">{runningCount} running</span>}
          </span>
          <small>{team.mission || 'No brief yet. Open the team to review its purpose and members.'}</small>
          <span className="pm-team-card-meta">
            {members} {members === 1 ? 'member' : 'members'}
            {' · '}{team.execution.maxConcurrentRuns} {team.execution.maxConcurrentRuns === 1 ? 'instance max' : 'instances max'}
            {lead ? ` · lead ${lead}` : ''}
            {team.lifetime ? ` · ${lifetimeLabels[team.lifetime] ?? team.lifetime}` : ''}
            {team.purpose ? ` · ${purposeLabels[team.purpose] ?? team.purpose}` : ''}
          </span>
        </span>
        <ChevronRight size={18} aria-hidden="true" />
      </Link>
    </li>
  )
}

function TeamGroups({ teams, memberNames, runningByTeam, term }: {
  teams: TeamDirectoryEntry[]
  memberNames: Map<string, string>
  runningByTeam: Map<string, number>
  term: string
}) {
  const byId = useMemo(() => new Map(teams.map(team => [team.id, team])), [teams])
  const childrenByParent = useMemo(() => {
    const map = new Map<string, TeamDirectoryEntry[]>()
    for (const team of teams) {
      const parents = new Set([...(team.managedByTeamIds ?? []), ...teams.filter(candidate =>
        candidate.managedTeamIds?.includes(team.id)).map(candidate => candidate.id)])
      for (const parent of parents) {
        if (!byId.has(parent)) continue
        const list = map.get(parent) ?? []
        list.push(team)
        map.set(parent, list)
      }
    }
    return map
  }, [teams, byId])
  const childIds = useMemo(() => new Set([...childrenByParent.values()].flat().map(team => team.id)), [childrenByParent])
  const normalized = term.trim().toLowerCase()
  const matches = (team: TeamDirectoryEntry) => {
    if (!normalized) return true
    const haystack = [
      team.displayName,
      team.id,
      team.mission ?? '',
      ...team.memberIds.map(id => memberNames.get(id) ?? id),
    ].join(' ').toLowerCase()
    return haystack.includes(normalized)
  }

  // Preserve hierarchy for teams with explicit manager links; group independent
  // teams by their purpose so mixed registries stay legible.
  const withParents = new Set([...childIds, ...[...byId.values()].filter(team =>
    team.managedTeamIds?.some(id => byId.has(id))).map(team => team.id)])
  const nestedIds = new Set<string>()
  const collected: ReactNode[] = []
  const visit = (team: TeamDirectoryEntry, depth: number, seen: Set<string>) => {
    if (seen.has(team.id)) return
    const nextSeen = new Set(seen)
    nextSeen.add(team.id)
    nestedIds.add(team.id)
    const children = (childrenByParent.get(team.id) ?? []).filter(child => matches(child) || matches(team))
    if (matches(team) || children.length) {
      collected.push(
        <TeamCard key={`tree-${team.id}`} team={team} memberNames={memberNames}
          runningCount={runningByTeam.get(team.id) ?? 0} nested={depth > 0} />,
      )
    }
    for (const child of children) visit(child, depth + 1, nextSeen)
  }
  for (const team of teams) {
    if (!childIds.has(team.id) && withParents.has(team.id)) visit(team, 0, new Set())
  }
  const hierarchyVisible = collected.length > 0 && teams.some(team => withParents.has(team.id))

  const sections = groupOrder.map(group => {
    const list = teams.filter(team => !nestedIds.has(team.id) && purposeGroup(team) === group && matches(team))
    return { group, list }
  }).filter(section => section.list.length > 0)

  if (!hierarchyVisible && !sections.length && !collected.length) {
    return (
      <div className="pm-worlds-empty">
        <Users size={26} aria-hidden="true" />
        <strong>{normalized ? 'No teams match' : 'No teams yet'}</strong>
        <p>{normalized ? 'Try another team name, member or purpose.' : 'Standing teams appear here once a team registry is available.'}</p>
      </div>
    )
  }

  return (
    <>
      {hierarchyVisible && (
        <section className="pm-team-group" aria-label="Team relationships">
          <div className="pm-team-group-head">
            <h2>Team relationships</h2>
            <span>{collected.length}</span>
          </div>
          <ul className="pm-team-list">{collected}</ul>
        </section>
      )}
      {sections.map(section => (
        <section className="pm-team-group" key={section.group} aria-label={purposeGroupLabels[section.group]}>
          <div className="pm-team-group-head">
            <h2>{purposeGroupLabels[section.group]}</h2>
            <span>{section.list.length}</span>
          </div>
          <ul className="pm-team-list">
            {section.list.map(team => (
              <TeamCard key={team.id} team={team} memberNames={memberNames}
                runningCount={runningByTeam.get(team.id) ?? 0} />
            ))}
          </ul>
        </section>
      ))}
    </>
  )
}

export default function TeamsPage() {
  const { profile, error } = useLocalProfile()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const directory = useTeamDirectory()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const running = useQuery({
    queryKey: ['world', 'running', profile?.scope],
    queryFn: listRunningAgents,
    enabled: Boolean(profile),
    staleTime: 4000,
    refetchInterval: 5000,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const [term, setTerm] = useState('')
  const [filter, setFilter] = useState<'all' | 'standing' | 'finite'>('all')
  const [creating, setCreating] = useState(false)
  const [teamName, setTeamName] = useState('')
  const [teamMission, setTeamMission] = useState('')
  const [teamPurpose, setTeamPurpose] = useState<'domain-stewardship' | 'supervision'>('domain-stewardship')
  const [createError, setCreateError] = useState('')
  const [saving, setSaving] = useState(false)

  const resetCreate = () => {
    setTeamName('')
    setTeamMission('')
    setTeamPurpose('domain-stewardship')
    setCreateError('')
  }
  const submitCreate = async () => {
    const displayName = teamName.trim()
    if (!displayName || saving) return
    setSaving(true)
    setCreateError('')
    try {
      const base = buildDefaultCreateTeamRequest(displayName)
      const created = await createTeam({
        ...base,
        ...(teamMission.trim() ? { mission: teamMission.trim() } : {}),
        purpose: teamPurpose,
        lifetime: 'standing',
      })
      await queryClient.invalidateQueries({ predicate: query => query.queryKey[0] === 'teams' })
      setCreating(false)
      resetCreate()
      navigate(teamDetailPath(created.id))
    } catch (cause) {
      setCreateError(cause instanceof Error ? cause.message : 'Could not create this team. Check local access and try again.')
    } finally {
      setSaving(false)
    }
  }

  const memberNames = useMemo(() => new Map(roster.agents.map(agent => [agent.id, agent.name])), [roster.agents])
  const runningByTeam = useMemo(() => {
    const map = new Map<string, number>()
    for (const entry of running.data?.agents ?? []) {
      if (entry.state || !entry.teamId) continue
      map.set(entry.teamId, (map.get(entry.teamId) ?? 0) + 1)
    }
    return map
  }, [running.data])
  const visible = useMemo(() => directory.entries.filter(team => {
    if (filter === 'standing' && team.lifetime !== 'standing') return false
    if (filter === 'finite' && team.lifetime !== 'finite') return false
    return true
  }), [directory.entries, filter])
  const totalRunning = [...runningByTeam.values()].reduce((total, count) => total + count, 0)
  const standing = directory.entries.filter(team => team.lifetime === 'standing').length
  const finite = directory.entries.filter(team => team.lifetime === 'finite').length

  return (
    <PageFrame active="teams">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <div className="pm-worlds-eyebrow">Worlds / Teams</div>
        <h1>Teams</h1>
        <p className="pm-worlds-subtitle">See who works together, who leads, and how much they can run at once.</p>

        {error && !profile ? (
          <div className="pm-worlds-card"><p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p></div>
        ) : !profile ? (
          <div className="pm-worlds-card"><p role="status">Checking local access…</p></div>
        ) : (
          <>
            <div className="pm-worlds-stats" aria-label="Team summary">
              <div><strong>{directory.entries.length}</strong><span>Teams</span></div>
              <div><strong>{standing}</strong><span>Standing teams</span></div>
              <div><strong>{running.isError ? '—' : totalRunning}</strong><span>Executing now</span></div>
            </div>

            <div className="pm-worlds-toolbar">
              <label className="pm-worlds-search">
                <Search size={18} aria-hidden="true" />
                <input type="search" aria-label="Search teams" placeholder="Search teams, members or purpose"
                  value={term} onChange={event => setTerm(event.target.value)} />
              </label>
              <div className="pm-worlds-segmented" role="tablist" aria-label="Team lifetime">
                {([
                  ['all', 'All'],
                  ['standing', 'Standing'],
                  ['finite', 'Finite'],
                ] as const).map(([id, label]) => (
                  <button key={id} type="button" role="tab" aria-selected={filter === id}
                    onClick={() => setFilter(id)}>{label}</button>
                ))}
              </div>
              <button type="button" className="pm-worlds-button" onClick={() => { resetCreate(); setCreating(true) }}>
                <Plus size={17} />New standing team
              </button>
            </div>

            {directory.error && !directory.entries.length ? (
              <div className="pm-worlds-card"><p className="pm-worlds-error" role="alert">Couldn’t load teams. Check local access and try again.</p></div>
            ) : !directory.ready && !directory.entries.length ? (
              <div className="pm-worlds-card">
                <p role="status">Loading teams…</p>
                <span className="pm-skeleton-strip" aria-hidden="true" />
              </div>
            ) : (
              <div className="pm-teams-directory">
                <TeamGroups teams={visible} memberNames={memberNames} runningByTeam={runningByTeam} term={term} />
              </div>
            )}

            <div className="pm-settings-links">
              <Link className="pm-worlds-button" data-variant="quiet" to="/profile" style={{ textDecoration: 'none' }}>
                <Users size={17} />Agent profiles
              </Link>
              <Link className="pm-worlds-button" data-variant="quiet" to="/tasks" style={{ textDecoration: 'none' }}>
                Team tasks
              </Link>
              <Link className="pm-worlds-button" data-variant="quiet" to="/connect" style={{ textDecoration: 'none' }}>
                Connect a source
              </Link>
            </div>
            <p className="pm-teams-footnote">
              {finite} finite delivery {finite === 1 ? 'team is' : 'teams are'} kept for historic work and are not created here.
              Standing teams can gain members, briefs and task boards from their team profile.
            </p>
          </>
        )}
        {creating && (
          <Dialog open onClose={() => { setCreating(false); resetCreate() }} title="New standing team"
            closeLabel="Close new team" fullScreenMobile panelClassName="pm-world-dialog pm-team-dialog">
            <form className="pm-team-create-form" onSubmit={event => { event.preventDefault(); void submitCreate() }}>
              <p>Create a team that persists over time. Finite delivery team creation stays retired; existing finite work remains readable.</p>
              <label>
                <span>Team name</span>
                <input className="pm-worlds-input" autoFocus required maxLength={100} value={teamName}
                  placeholder="e.g. Local runtimes" onChange={event => { setTeamName(event.target.value); setCreateError('') }} />
              </label>
              <label>
                <span>Mission</span>
                <textarea className="pm-worlds-input" rows={3} maxLength={500} value={teamMission}
                  placeholder="What is this team responsible for?" onChange={event => setTeamMission(event.target.value)} />
              </label>
              <label>
                <span>Purpose</span>
                <select className="pm-worlds-select" value={teamPurpose}
                  onChange={event => setTeamPurpose(event.target.value as typeof teamPurpose)}>
                  <option value="domain-stewardship">Domain stewardship</option>
                  <option value="supervision">Supervision</option>
                </select>
              </label>
              {createError && <p className="pm-worlds-error" role="alert">{createError}</p>}
              <div className="pm-team-brief-actions">
                <button type="button" className="pm-worlds-button" data-variant="quiet"
                  onClick={() => { setCreating(false); resetCreate() }}>Cancel</button>
                <button type="submit" className="pm-worlds-button" disabled={!teamName.trim() || saving}>
                  <Plus size={16} />{saving ? 'Creating…' : 'Create team'}
                </button>
              </div>
            </form>
          </Dialog>
        )}
      </div>
    </PageFrame>
  )
}


