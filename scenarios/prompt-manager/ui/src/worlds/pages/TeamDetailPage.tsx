import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  ArrowLeft,
  BookOpen,
  Check,
  ChevronRight,
  ListChecks,
  MessageCircle,
  Pencil,
  Plus,
  Save,
  Folder,
  Eye,
  Shield,
  Trash2,
  User,
  Users,
  X,
} from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldTheme } from '../worldTheme'
import { useWorldRoster } from '@/world/data/roster'
import {
  lifetimeLabels,
  purposeLabels,
} from '@/world/data/teams'
import {
  addTeamMember,
  deleteTeamOrgChartEdge,
  getTeam,
  getTeamOrgChart,
  removeTeamMember,
  setTeamOrgChart,
  setTeamRoles,
  updateTeam,
  updateTeamMember,
  updateTeamOrgChartEdge,
} from '@/lib/api/teams'
import {
  buildBoundedParallelExecution,
  buildIndependentCoordination,
  buildLeaderLedCoordination,
  buildPeerCoordination,
  buildSerializedExecution,
  type CoordinationPattern,
  type TeamRole,
} from '@/lib/schemas/team.schema'
import {
  addTask,
  deleteTask,
  getTaskBoard,
  listRunningAgents,
  updateTask,
  type TeamTask,
} from '@/services/heartbeatService'
import { agentProfilePath, chatPathForAgent, teamsPath } from '@/app/routes/route-paths'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import { useAgentData } from '@/hooks/useAgentData'
import { TeamActivityTab } from '@/components/editor/teamTabs/TeamActivityTab'
import { TeamFilesTab } from '@/components/editor/teamTabs/TeamFilesTab'
import { TeamPromptMatrixPanel } from '../team/TeamPromptMatrixPanel'
import meadow from '@/assets/islands/meadow.webp'
import orbit from '@/assets/islands/orbit.webp'

type TeamView = 'overview' | 'files' | 'prompts' | 'activity'
const teamViews: ReadonlyArray<{ id: TeamView; label: string }> = [
  { id: 'overview', label: 'Overview' },
  { id: 'files', label: 'Files' },
  { id: 'prompts', label: 'Prompts' },
  { id: 'activity', label: 'Activity' },
]

const statusOrder: TeamTask['status'][] = ['blocked', 'in-progress', 'todo', 'done']
const statusLabels: Record<TeamTask['status'], string> = {
  blocked: 'Blocked', 'in-progress': 'In progress', todo: 'To do', done: 'Done',
}
const statusTone: Record<TeamTask['status'], string | undefined> = {
  blocked: 'rose', 'in-progress': 'gold', done: 'mint', todo: undefined,
}

function Empty({ title, detail }: { title: string; detail: string }) {
  return (
    <div className="pm-worlds-empty">
      <strong>{title}</strong>
      <p>{detail}</p>
    </div>
  )
}

export default function TeamDetailPage() {
  const { teamId = '' } = useParams()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const focusedTask = params.get('task') ?? ''
  const viewParam = params.get('view')
  const legacyTab = params.get('tab')
  const view: TeamView = teamViews.some(entry => entry.id === viewParam)
    ? viewParam as TeamView
    : teamViews.some(entry => entry.id === legacyTab)
      ? legacyTab as TeamView
      : 'overview'
  const activitySubTab = params.get('activity') || (legacyTab === 'activity' ? params.get('subTab') : null) || undefined
  const setView = (next: TeamView) => {
    setParams(previous => {
      const copy = new URLSearchParams(previous)
      for (const key of ['tab', 'subTab', 'mode', 'panel', 'memberId', 'memberSection']) copy.delete(key)
      if (next === 'overview') copy.delete('view')
      else copy.set('view', next)
      return copy
    }, { replace: true })
  }
  const setActivitySubTab = (subTab: string) => {
    setParams(previous => {
      const copy = new URLSearchParams(previous)
      for (const key of ['tab', 'subTab', 'mode', 'panel']) copy.delete(key)
      copy.set('view', 'activity')
      copy.set('activity', subTab)
      return copy
    }, { replace: true })
  }
  const openBoard = (taskId?: string) => {
    setParams(previous => {
      const copy = new URLSearchParams(previous)
      for (const key of ['tab', 'subTab', 'mode', 'panel']) copy.delete(key)
      copy.set('view', 'activity')
      copy.set('activity', 'tasks')
      if (taskId) copy.set('task', taskId)
      return copy
    }, { replace: true })
  }
  const { profile, error: profileError } = useLocalProfile()
  const theme = useWorldTheme()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const { agents } = useAgentData()
  const queryClient = useQueryClient()

  const team = useQuery({
    queryKey: ['teams', 'detail', profile?.scope, teamId],
    queryFn: () => getTeam(teamId),
    enabled: Boolean(profile && teamId),
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const running = useQuery({
    queryKey: ['world', 'running', profile?.scope],
    queryFn: listRunningAgents,
    enabled: Boolean(profile && teamId),
    staleTime: 4000,
    refetchInterval: 5000,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const board = useQuery({
    queryKey: ['world', 'tasks', teamId],
    queryFn: () => getTaskBoard(teamId),
    enabled: Boolean(profile && teamId),
    staleTime: 30_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const orgChart = useQuery({
    queryKey: ['teams', 'org-chart', profile?.scope, teamId],
    queryFn: () => getTeamOrgChart(teamId),
    enabled: Boolean(profile && teamId),
    staleTime: 20_000,
    retry: false,
    refetchOnWindowFocus: false,
  })

  const detail = team.data
  const [mission, setMission] = useState('')
  const [purpose, setPurpose] = useState('')
  const [lifetime, setLifetime] = useState('')
  const [editing, setEditing] = useState(false)
  const [notice, setNotice] = useState('')
  const [memberToAdd, setMemberToAdd] = useState('')
  const [removingId, setRemovingId] = useState('')
  const [addingTask, setAddingTask] = useState(false)
  const [taskTitle, setTaskTitle] = useState('')
  const [taskAssignee, setTaskAssignee] = useState('')
  const [taskPriority, setTaskPriority] = useState('P2')
  const [taskStatus, setTaskStatus] = useState<TeamTask['status']>('todo')
  const [taskDraftAssignee, setTaskDraftAssignee] = useState('')
  const [taskDraftPriority, setTaskDraftPriority] = useState('P2')
  const [taskNote, setTaskNote] = useState('')
  const [confirmDeleteTask, setConfirmDeleteTask] = useState(false)
  const [coordPattern, setCoordPattern] = useState<CoordinationPattern>('independent')
  const [coordLead, setCoordLead] = useState('')
  const [coordMax, setCoordMax] = useState(1)
  const [coordEnabled, setCoordEnabled] = useState(false)
  const [roleDraftName, setRoleDraftName] = useState('')
  const [roleDraftDescription, setRoleDraftDescription] = useState('')
  const [editingRoleId, setEditingRoleId] = useState('')
  const [editedRoleName, setEditedRoleName] = useState('')
  const [editedRoleDescription, setEditedRoleDescription] = useState('')
  const [editingMemberId, setEditingMemberId] = useState('')
  const [memberRoleDraft, setMemberRoleDraft] = useState<string[]>([])
  const [memberStatusDraft, setMemberStatusDraft] = useState('active')
  const [orgManager, setOrgManager] = useState('')
  const [orgReport, setOrgReport] = useState('')
  const [managedTeamToAdd, setManagedTeamToAdd] = useState('')

  useEffect(() => {
    if (!detail) return
    setMission(detail.mission ?? '')
    setPurpose(detail.purpose ?? '')
    setLifetime(detail.lifetime ?? '')
    setCoordPattern(detail.coordination.pattern)
    setCoordLead(detail.coordination.leadAgentId ?? '')
    setCoordMax(detail.execution.maxConcurrentRuns)
    setCoordEnabled(detail.enabled)
  }, [detail])

  const selectedTask = board.data?.tasks.find(task => task.id === focusedTask)
  const selectedTaskId = selectedTask?.id
  const selectedTaskStatus = selectedTask?.status
  const selectedTaskAssignee = selectedTask?.assignee
  const selectedTaskPriority = selectedTask?.priority
  useEffect(() => {
    if (!selectedTaskId) return
    setTaskStatus(selectedTaskStatus ?? 'todo')
    setTaskDraftAssignee(selectedTaskAssignee ?? '')
    setTaskDraftPriority(selectedTaskPriority || 'P2')
    setTaskNote('')
    setConfirmDeleteTask(false)
  }, [selectedTaskId, selectedTaskStatus, selectedTaskAssignee, selectedTaskPriority])

  const save = useMutation({
    mutationFn: () => updateTeam(teamId, {
      ...(mission.trim() ? { mission: mission.trim() } : {}),
      purpose: purpose as 'domain-stewardship' | 'delivery' | 'supervision' | '',
      lifetime: lifetime as 'standing' | 'finite' | '',
    }),
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'detail', profile?.scope, teamId], saved)
      void queryClient.invalidateQueries({ predicate: query => query.queryKey[0] === 'teams' })
      setEditing(false)
      setNotice('Team details saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save team details.'),
  })

  const refreshTeam = () => void queryClient.invalidateQueries({ predicate: query => query.queryKey[0] === 'teams' })

  const addMember = useMutation({
    mutationFn: () => addTeamMember(teamId, { agentId: memberToAdd }),
    onSuccess: () => {
      refreshTeam()
      setMemberToAdd('')
      setNotice('Member added to this team.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not add that member.'),
  })
  const removeMember = useMutation({
    mutationFn: (agentId: string) => removeTeamMember(teamId, agentId),
    onSuccess: () => {
      refreshTeam()
      setRemovingId('')
      setEditingMemberId('')
      setNotice('Member removed from this team. Their agent profile and other memberships are unchanged.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not remove that member.'),
  })
  const saveMember = useMutation({
    mutationFn: (agentId: string) => updateTeamMember(teamId, agentId, {
      roles: memberRoleDraft,
      status: memberStatusDraft,
    }),
    onSuccess: () => {
      refreshTeam()
      setEditingMemberId('')
      setNotice('Member access saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not update that member.'),
  })
  const saveRoles = useMutation({
    mutationFn: (roles: TeamRole[]) => setTeamRoles(teamId, roles),
    onSuccess: () => {
      refreshTeam()
      setEditingRoleId('')
      setRoleDraftName('')
      setRoleDraftDescription('')
      setNotice('Team roles saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save team roles.'),
  })
  const saveCoordination = useMutation({
    mutationFn: () => {
      const coordination = coordPattern === 'leader-led'
        ? buildLeaderLedCoordination(coordLead, detail?.runtime.mode ?? 'multi-process')
        : coordPattern === 'peer'
          ? buildPeerCoordination()
          : buildIndependentCoordination()
      const execution = coordMax <= 1
        ? buildSerializedExecution()
        : buildBoundedParallelExecution(coordMax)
      return updateTeam(teamId, {
        coordination,
        execution,
        ...(detail?.archived ? {} : { enabled: coordEnabled }),
      })
    },
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'detail', profile?.scope, teamId], saved)
      void queryClient.invalidateQueries({ predicate: query => query.queryKey[0] === 'teams' })
      setNotice('Coordination and limits saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save coordination and limits.'),
  })
  const refreshOrgChart = () =>
    void queryClient.invalidateQueries({ queryKey: ['teams', 'org-chart', profile?.scope, teamId] })
  const saveReportingLine = useMutation({
    mutationFn: () => updateTeamOrgChartEdge(teamId, orgReport, orgManager),
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'org-chart', profile?.scope, teamId], saved)
      refreshOrgChart()
      setNotice('Reporting line saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save that reporting line.'),
  })
  const removeReportingLine = useMutation({
    mutationFn: (reportAgentId: string) => deleteTeamOrgChartEdge(teamId, reportAgentId),
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'org-chart', profile?.scope, teamId], saved)
      refreshOrgChart()
      setNotice('Reporting line removed.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not remove that reporting line.'),
  })
  const orgEdges = useMemo(() => orgChart.data?.edges ?? [], [orgChart.data])
  const managedTeamEdges = useMemo(() => orgChart.data?.managedTeamEdges ?? [], [orgChart.data])
  const explicitManagedIds = useMemo(
    () => new Set(managedTeamEdges.map(edge => edge.managedTeamId)),
    [managedTeamEdges],
  )
  const addableManagedTeams = useMemo(() => roster.teams.filter(team =>
    team.id !== teamId && !explicitManagedIds.has(team.id)
  ).sort((a, b) => a.name.localeCompare(b.name)), [roster.teams, teamId, explicitManagedIds])
  const managedTeamValue = addableManagedTeams.some(team => team.id === managedTeamToAdd)
    ? managedTeamToAdd
    : addableManagedTeams[0]?.id ?? ''
  const saveManagedTeam = useMutation({
    mutationFn: () => setTeamOrgChart(teamId, orgEdges, [
      ...managedTeamEdges,
      { managerTeamId: teamId, managedTeamId: managedTeamValue, relationship: 'supervises', status: 'active' },
    ]),
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'org-chart', profile?.scope, teamId], saved)
      refreshOrgChart()
      refreshTeam()
      setNotice('Managed team saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save that managed team.'),
  })
  const removeManagedTeam = useMutation({
    mutationFn: (managedTeamId: string) => setTeamOrgChart(
      teamId,
      orgEdges,
      managedTeamEdges.filter(edge => edge.managedTeamId !== managedTeamId),
    ),
    onSuccess: saved => {
      queryClient.setQueryData(['teams', 'org-chart', profile?.scope, teamId], saved)
      refreshOrgChart()
      refreshTeam()
      setNotice('Managed team removed.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not remove that managed team.'),
  })

  const refreshTasks = () => void queryClient.invalidateQueries({ queryKey: ['world', 'tasks', teamId] })
  const createTask = useMutation({
    mutationFn: () => addTask(teamId, {
      title: taskTitle.trim(),
      ...(taskAssignee ? { assignee: taskAssignee } : {}),
      priority: taskPriority,
      from: 'ui-user',
    }),
    onSuccess: created => {
      refreshTasks()
      setTaskTitle('')
      setTaskAssignee('')
      setTaskPriority('P2')
      setAddingTask(false)
      setParams(next => {
        const copy = new URLSearchParams(next)
        copy.set('task', created.id)
        return copy
      }, { replace: true })
      setNotice('Task added to the team board.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not add that task.'),
  })
  const saveTask = useMutation({
    mutationFn: () => updateTask(teamId, focusedTask, {
      status: taskStatus,
      assignee: taskDraftAssignee,
      priority: taskDraftPriority,
      ...(taskNote.trim() ? { note: taskNote.trim() } : {}),
    }),
    onSuccess: () => {
      refreshTasks()
      setTaskNote('')
      setNotice('Task updated.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not update that task.'),
  })
  const removeTask = useMutation({
    mutationFn: () => deleteTask(teamId, focusedTask),
    onSuccess: () => {
      refreshTasks()
      setConfirmDeleteTask(false)
      setParams(next => {
        const copy = new URLSearchParams(next)
        copy.delete('task')
        return copy
      }, { replace: true })
      setNotice('Task removed from the board.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not delete that task.'),
  })

  const members = useMemo(() => detail?.members ?? [], [detail])
  const runs = useMemo(
    () => (running.data?.agents ?? []).filter(entry => entry.teamId === teamId),
    [running.data, teamId],
  )
  const activeRuns = runs.filter(entry => !entry.state)
  const tasks = useMemo(
    () => [...(board.data?.tasks ?? [])].sort((a, b) =>
      statusOrder.indexOf(a.status) - statusOrder.indexOf(b.status)),
    [board.data],
  )
  const memberIds = useMemo(() => new Set(members.map(member => member.agentId)), [members])
  const roles = useMemo(() => detail?.roles ?? [], [detail])
  const roleNames = useMemo(() => new Map(roles.map(role => [role.id, role.name])), [roles])
  const roleAssignments = useMemo(() => {
    const counts = new Map<string, number>()
    for (const member of members) {
      for (const id of member.roles) counts.set(id, (counts.get(id) ?? 0) + 1)
    }
    return counts
  }, [members])
  const activeMembers = useMemo(() => members.filter(member => member.status === 'active'), [members])
  const orgManagerValue = members.some(member => member.agentId === orgManager)
    ? orgManager
    : members[0]?.agentId ?? ''
  const orgReportValue = members.some(member => member.agentId === orgReport) && orgReport !== orgManagerValue
    ? orgReport
    : members.find(member => member.agentId !== orgManagerValue)?.agentId ?? ''
  const memberDisplayName = (agentId: string) =>
    roster.agents.find(agent => agent.id === agentId)?.name ??
    members.find(member => member.agentId === agentId)?.displayName ?? agentId
  const availableAgents = useMemo(() => roster.agents.filter(agent =>
    agent.memberType !== 'contractor' && !memberIds.has(agent.id)
  ).sort((a, b) => a.name.localeCompare(b.name)), [roster.agents, memberIds])
  const children = roster.teams.filter(team => detail?.managedTeamIds?.includes(team.id))
  const parentIds = detail?.managedByTeamIds ?? []
  const canManage = detail?.managementAuthorized !== false
  const leadIsProtected = (agentId: string) =>
    Boolean(detail?.enabled && detail.coordination.pattern === 'leader-led' && detail.coordination.leadAgentId === agentId)
  const coordinationReady = coordPattern !== 'leader-led' ||
    activeMembers.some(member => member.agentId === coordLead)
  const image = theme === 'orbit' ? orbit : meadow

  if (profileError && !profile) {
    return <PageFrame active="teams"><div className="pm-worlds-page"><p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p></div></PageFrame>
  }
  if (!profile) {
    return <PageFrame active="teams"><div className="pm-worlds-page"><p role="status">Checking local access…</p></div></PageFrame>
  }

  return (
    <PageFrame active="teams">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <Link className="pm-team-back" to={teamsPath()}>
          <ArrowLeft size={17} aria-hidden="true" />All teams
        </Link>

        {team.isError && !detail ? (
          <div className="pm-worlds-card"><p className="pm-worlds-error" role="alert">Couldn’t load this team. It may have been removed.</p></div>
        ) : !detail ? (
          <div className="pm-worlds-card">
            <p role="status">Loading team…</p>
            <span className="pm-skeleton-strip" aria-hidden="true" />
          </div>
        ) : (
          <>
            <section className="pm-worlds-card pm-team-hero" aria-label={`${detail.displayName} overview`}>
              <div className="pm-team-banner"><img src={image} alt="" /></div>
              <div className="pm-team-hero-body">
                <div className="pm-team-hero-title">
                  <div>
                    <div className="pm-worlds-eyebrow">Team · {detail.id}</div>
                    <h1>{detail.displayName}</h1>
                    <p>{detail.mission || 'No brief yet.'}</p>
                  </div>
                  <div className="pm-team-hero-actions">
                    {detail.coordination.leadAgentId && (
                      <Link className="pm-worlds-button" to={chatPathForAgent(detail.coordination.leadAgentId, detail.id)} style={{ textDecoration: 'none' }}>
                        <MessageCircle size={17} />Chat with lead
                      </Link>
                    )}
                  </div>
                </div>
                <div className="pm-team-badges">
                  {detail.purpose && <span className="pm-worlds-pill">{purposeLabels[detail.purpose] ?? detail.purpose}</span>}
                  {detail.lifetime && <span className="pm-worlds-pill" data-tone={detail.lifetime === 'finite' ? 'gold' : 'mint'}>{lifetimeLabels[detail.lifetime] ?? detail.lifetime}</span>}
                  {detail.archived && <span className="pm-worlds-pill" data-tone="mute">Archived</span>}
                  {!detail.enabled && <span className="pm-worlds-pill" data-tone="mute">Scheduling off</span>}
                  {parentIds.map(id => (
                    <Link key={id} className="pm-worlds-pill" to={`/teams/${encodeURIComponent(id)}`}>
                      Under {roster.teams.find(team => team.id === id)?.name ?? id}
                    </Link>
                  ))}
                </div>
              </div>
            </section>

            <div className="pm-worlds-stats" aria-label="Team summary">
              <div><strong>{detail.memberCount || members.length}</strong><span>Members</span></div>
              <div><strong>{running.isError ? '—' : activeRuns.length}</strong><span>Executing now</span></div>
              <div><strong>{detail.execution.maxConcurrentRuns}</strong><span>Concurrency max</span></div>
            </div>
            {!canManage && (
              <p className="pm-worlds-notice" role="status">
                This caller can read the team but cannot change its composition or scheduling.
              </p>
            )}
            {notice && <p className="pm-worlds-notice" role="status">{notice}</p>}

            <nav className="pm-team-views" role="tablist" aria-label="Team workspace sections">
              {teamViews.map(entry => (
                <button key={entry.id} type="button" role="tab" aria-selected={view === entry.id}
                  onClick={() => setView(entry.id)}>
                  {entry.id === 'overview' ? <Users size={16} aria-hidden="true" />
                    : entry.id === 'files' ? <Folder size={16} aria-hidden="true" />
                      : entry.id === 'prompts' ? <Eye size={16} aria-hidden="true" />
                        : <Activity size={16} aria-hidden="true" />}
                  {entry.label}
                </button>
              ))}
            </nav>

            {view === 'overview' && (<>
            <div className="pm-team-detail-grid">
              <section className="pm-worlds-card" aria-label="Team members">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Members</h2>
                    <p>People and agents bound to this team. Temporary effort assignments stay with the owner.</p>
                  </div>
                  <span className="pm-worlds-pill">{members.length}</span>
                </div>
                {members.length === 0 ? (
                  <Empty title="No members yet" detail="Add members above or connect an agent." />
                ) : (
                  <ul className="pm-worlds-list pm-team-members">
                    {members.map(member => {
                      const agent = roster.agents.find(item => item.id === member.agentId)
                      const run = runs.find(entry => entry.agentId === member.agentId)
                      const displayName = agent?.name ?? member.displayName
                      const editingThis = editingMemberId === member.agentId
                      return (
                        <li key={member.agentId} data-editing={editingThis || undefined}>
                          <div className="pm-team-member-row">
                            <span className="pm-team-member-portrait"><PortraitIcon agentId={member.agentId} /></span>
                            <span className="pm-team-member-copy">
                              <strong>{displayName}</strong>
                              <small>
                                {[
                                  member.roles.length
                                    ? member.roles.map(id => roleNames.get(id) ?? id).join(', ')
                                    : 'No roles',
                                  member.status,
                                  run ? (run.state ? `Held · ${run.state.replace(/_/g, ' ')}` : 'Executing now') : 'Idle',
                                ].join(' · ')}
                              </small>
                            </span>
                            <span className="pm-team-member-actions">
                              {removingId === member.agentId ? (
                                <span className="pm-team-remove-confirm">
                                  <button type="button" className="pm-worlds-button" data-variant="quiet"
                                    disabled={removeMember.isPending}
                                    onClick={() => removeMember.mutate(member.agentId)}>
                                    {removeMember.isPending ? 'Removing…' : 'Confirm'}
                                  </button>
                                  <button type="button" className="pm-team-remove-cancel" onClick={() => setRemovingId('')}>Cancel</button>
                                </span>
                              ) : (
                                <>
                                  {run?.runId && !run.state && (
                                    <Link to={`/activity?run=${encodeURIComponent(run.runId)}`} aria-label={`Open ${displayName} run`}>
                                      <Activity size={17} />
                                    </Link>
                                  )}
                                  <Link to={agentProfilePath(member.agentId, detail.id)} aria-label={`Open ${displayName} profile`}>
                                    <User size={17} />
                                  </Link>
                                  <Link to={chatPathForAgent(member.agentId, detail.id)} aria-label={`Chat with ${displayName}`}>
                                    <MessageCircle size={17} />
                                  </Link>
                                  {canManage && (
                                    <>
                                      <button type="button" aria-label={`Edit ${displayName} roles and status`}
                                        aria-expanded={editingThis}
                                        onClick={() => {
                                          if (editingThis) { setEditingMemberId(''); return }
                                          setRemovingId('')
                                          setEditingMemberId(member.agentId)
                                          setMemberRoleDraft(member.roles)
                                          setMemberStatusDraft(member.status)
                                          setNotice('')
                                        }}>
                                        <Pencil size={17} />
                                      </button>
                                      <button type="button" aria-label={`Remove ${displayName} from this team`}
                                        onClick={() => { setRemovingId(member.agentId); setEditingMemberId('') }}>
                                        <Trash2 size={17} />
                                      </button>
                                    </>
                                  )}
                                </>
                              )}
                            </span>
                          </div>
                          {editingThis && (
                            <div className="pm-team-member-editor">
                              <fieldset>
                                <legend>Roles</legend>
                                {roles.length === 0 ? (
                                  <p className="pm-team-muted-note">No roles are defined for this team yet.</p>
                                ) : roles.map(role => (
                                  <label className="pm-team-check" key={role.id}>
                                    <input type="checkbox" checked={memberRoleDraft.includes(role.id)}
                                      onChange={event => setMemberRoleDraft(current =>
                                        event.target.checked
                                          ? [...current, role.id]
                                          : current.filter(id => id !== role.id))} />
                                    <span>
                                      {role.name}
                                      {role.description ? <small>{role.description}</small> : null}
                                    </span>
                                  </label>
                                ))}
                              </fieldset>
                              <label>
                                <span>Membership status</span>
                                <select className="pm-worlds-select" value={memberStatusDraft}
                                  onChange={event => setMemberStatusDraft(event.target.value)}>
                                  <option value="active">Active</option>
                                  <option value="pending">Pending</option>
                                  <option value="inactive" disabled={leadIsProtected(member.agentId)}>Inactive</option>
                                </select>
                              </label>
                              {leadIsProtected(member.agentId) && (
                                <p className="pm-team-muted-note">
                                  This member is the configured lead of an enabled leader-led team. Change the lead or pause scheduling before deactivating them.
                                </p>
                              )}
                              <div className="pm-team-brief-actions">
                                <button type="button" className="pm-worlds-button" data-variant="quiet"
                                  onClick={() => { setEditingMemberId(''); setNotice('') }}>
                                  Cancel
                                </button>
                                <button type="button" className="pm-worlds-button" disabled={saveMember.isPending}
                                  onClick={() => saveMember.mutate(member.agentId)}>
                                  <Save size={15} />{saveMember.isPending ? 'Saving…' : 'Save member'}
                                </button>
                              </div>
                            </div>
                          )}
                        </li>
                      )
                    })}
                  </ul>
                )}
                {canManage && (availableAgents.length > 0 ? (
                  <form className="pm-team-add-member" onSubmit={event => { event.preventDefault(); addMember.mutate() }}>
                    <label>
                      <span>Add a member</span>
                      <select className="pm-worlds-select" aria-label="Agent to add" value={memberToAdd}
                        onChange={event => setMemberToAdd(event.target.value)}>
                        <option value="">Choose an agent…</option>
                        {availableAgents.map(agent => (
                          <option key={agent.id} value={agent.id}>{agent.name}</option>
                        ))}
                      </select>
                    </label>
                    <button type="submit" className="pm-worlds-button" disabled={!memberToAdd || addMember.isPending}>
                      <Plus size={16} />{addMember.isPending ? 'Adding…' : 'Add member'}
                    </button>
                  </form>
                ) : (
                  <p className="pm-team-muted-note">
                    {roster.agents.length ? 'Every available agent already belongs to this team.' : 'Connect or create an agent to add members.'}
                  </p>
                ))}
              </section>

              <section className="pm-worlds-card" aria-label="Team brief">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Team brief</h2>
                    <p>What this team is responsible for and how long it lasts.</p>
                  </div>
                  {canManage && (
                    <button type="button" className="pm-worlds-button" data-variant="quiet"
                      onClick={() => { setEditing(value => !value); setNotice('') }}>
                      {editing ? 'Cancel' : 'Edit brief'}
                    </button>
                  )}
                </div>
                {!editing ? (
                  <dl className="pm-team-facts">
                    <div><dt>Mission</dt><dd>{detail.mission || 'Not written yet.'}</dd></div>
                    <div><dt>Purpose</dt><dd>{detail.purpose ? purposeLabels[detail.purpose] ?? detail.purpose : 'Unspecified'}</dd></div>
                    <div><dt>Lifetime</dt><dd>{detail.lifetime ? lifetimeLabels[detail.lifetime] ?? detail.lifetime : 'Unspecified'}</dd></div>
                    <div><dt>Lead</dt><dd>{detail.coordination.leadAgentId
                      ? roster.agents.find(agent => agent.id === detail.coordination.leadAgentId)?.name ?? detail.coordination.leadAgentId
                      : 'No lead agent'}</dd></div>
                    <div><dt>Coordination</dt><dd>{detail.coordination.pattern} · {detail.runtime.mode}</dd></div>
                  </dl>
                ) : (
                  <form className="pm-team-brief-form" onSubmit={event => { event.preventDefault(); save.mutate() }}>
                    <label>
                      <span>Mission</span>
                      <textarea className="pm-worlds-input" rows={4} maxLength={500} value={mission}
                        placeholder="What is this team responsible for?"
                        onChange={event => { setMission(event.target.value); setNotice('') }} />
                    </label>
                    <div className="pm-team-brief-row">
                      <label>
                        <span>Purpose</span>
                        <select className="pm-worlds-select" value={purpose} onChange={event => setPurpose(event.target.value)}>
                          <option value="">Unspecified</option>
                          <option value="domain-stewardship">Domain stewardship</option>
                          <option value="supervision">Supervision</option>
                          <option value="delivery">Delivery</option>
                        </select>
                      </label>
                      <label>
                        <span>Lifetime</span>
                        <select className="pm-worlds-select" value={lifetime} onChange={event => setLifetime(event.target.value)}>
                          <option value="">Unspecified</option>
                          <option value="standing">Standing</option>
                          <option value="finite">Finite</option>
                        </select>
                      </label>
                    </div>
                    <div className="pm-team-brief-actions">
                      <button type="submit" className="pm-worlds-button" disabled={save.isPending}>
                        {save.isPending ? 'Saving…' : <><Save size={16} />Save brief</>}
                      </button>
                    </div>
                  </form>
                )}
              </section>
            </div>

            <div className="pm-team-detail-grid">
              <section className="pm-worlds-card" aria-label="Roles">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Roles</h2>
                    <p>Role definitions shared by this team. Assign them to members from the members list.</p>
                  </div>
                  <span className="pm-worlds-pill">{roles.length}</span>
                </div>
                {roles.length === 0 ? (
                  <Empty title="No roles yet" detail="Add a role such as lead, reviewer or researcher to describe responsibilities." />
                ) : (
                  <ul className="pm-worlds-list pm-team-roles">
                    {roles.map(role => {
                      const assigned = roleAssignments.get(role.id) ?? 0
                      const edits = editingRoleId === role.id
                      return (
                        <li key={role.id}>
                          {edits ? (
                            <div className="pm-team-role-editor">
                              <label>
                                <span>Role name</span>
                                <input className="pm-worlds-input" value={editedRoleName} maxLength={60}
                                  aria-label={`Edit ${role.name} name`}
                                  onChange={event => setEditedRoleName(event.target.value)} />
                              </label>
                              <label>
                                <span>Description</span>
                                <input className="pm-worlds-input" value={editedRoleDescription} maxLength={200}
                                  aria-label={`Edit ${role.name} description`}
                                  onChange={event => setEditedRoleDescription(event.target.value)} />
                              </label>
                              <div className="pm-team-brief-actions">
                                <button type="button" className="pm-worlds-button" data-variant="quiet"
                                  onClick={() => setEditingRoleId('')}><X size={15} />Cancel</button>
                                <button type="button" className="pm-worlds-button"
                                  disabled={!editedRoleName.trim() || saveRoles.isPending}
                                  onClick={() => saveRoles.mutate(roles.map(item => item.id === role.id
                                    ? { ...item, name: editedRoleName.trim(), ...(editedRoleDescription.trim()
                                      ? { description: editedRoleDescription.trim() }
                                      : {}) }
                                    : item))}>
                                  <Check size={15} />{saveRoles.isPending ? 'Saving…' : 'Save role'}
                                </button>
                              </div>
                            </div>
                          ) : (
                            <div className="pm-team-member-row">
                              <span className="pm-worlds-row-icon" aria-hidden="true"><Shield size={19} /></span>
                              <span className="pm-team-member-copy">
                                <strong>{role.name}</strong>
                                <small>
                                  {[role.description, assigned ? `${assigned} ${assigned === 1 ? 'member' : 'members'}` : 'Unassigned']
                                    .filter(Boolean).join(' · ')}
                                </small>
                              </span>
                              {canManage && (
                                <span className="pm-team-member-actions">
                                  <button type="button" aria-label={`Edit role ${role.name}`}
                                    onClick={() => {
                                      setEditingRoleId(role.id)
                                      setEditedRoleName(role.name)
                                      setEditedRoleDescription(role.description ?? '')
                                      setNotice('')
                                    }}><Pencil size={17} /></button>
                                  <button type="button" aria-label={`Delete role ${role.name}`}
                                    title={assigned ? 'Remove this role from members before deleting it.' : 'Delete role'}
                                    disabled={assigned > 0 || saveRoles.isPending}
                                    onClick={() => saveRoles.mutate(roles.filter(item => item.id !== role.id))}>
                                    <Trash2 size={17} />
                                  </button>
                                </span>
                              )}
                            </div>
                          )}
                        </li>
                      )
                    })}
                  </ul>
                )}
                {canManage && (
                  <form className="pm-team-add-member pm-team-add-role" onSubmit={event => {
                    event.preventDefault()
                    const name = roleDraftName.trim()
                    if (!name) return
                    const id = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
                    if (!id || roles.some(role => role.id === id || role.name.toLowerCase() === name.toLowerCase())) {
                      setNotice('A role with that name already exists.')
                      return
                    }
                    saveRoles.mutate([...roles, {
                      id,
                      name,
                      ...(roleDraftDescription.trim() ? { description: roleDraftDescription.trim() } : {}),
                    }])
                  }}>
                    <label>
                      <span>New role name</span>
                      <input className="pm-worlds-input" value={roleDraftName} maxLength={60}
                        aria-label="New role name" placeholder="e.g. Reviewer"
                        onChange={event => { setRoleDraftName(event.target.value); setNotice('') }} />
                    </label>
                    <label>
                      <span>Description</span>
                      <input className="pm-worlds-input" value={roleDraftDescription} maxLength={200}
                        aria-label="New role description" placeholder="What this role is responsible for"
                        onChange={event => setRoleDraftDescription(event.target.value)} />
                    </label>
                    <button type="submit" className="pm-worlds-button"
                      disabled={!roleDraftName.trim() || saveRoles.isPending}>
                      <Plus size={16} />{saveRoles.isPending ? 'Saving…' : 'Add role'}
                    </button>
                  </form>
                )}
              </section>

              <section className="pm-worlds-card" aria-label="Coordination and limits">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Coordination and limits</h2>
                    <p>How members work together and how many runs this team may execute at once.</p>
                  </div>
                  <span className="pm-worlds-pill">{detail.coordination.pattern}</span>
                </div>
                {!canManage ? (
                  <dl className="pm-team-facts">
                    <div><dt>Pattern</dt><dd>{detail.coordination.pattern} · {detail.runtime.mode}</dd></div>
                    <div><dt>Lead</dt><dd>{detail.coordination.leadAgentId
                      ? roster.agents.find(agent => agent.id === detail.coordination.leadAgentId)?.name ?? detail.coordination.leadAgentId
                      : 'No lead agent'}</dd></div>
                    <div><dt>Scheduling</dt><dd>{detail.enabled ? 'On' : 'Paused'}</dd></div>
                    <div><dt>Concurrency</dt><dd>{detail.execution.queuePolicy} · max {detail.execution.maxConcurrentRuns}</dd></div>
                  </dl>
                ) : (
                  <form className="pm-team-brief-form" onSubmit={event => { event.preventDefault(); saveCoordination.mutate() }}>
                    <div className="pm-team-brief-row">
                      <label>
                        <span>Coordination pattern</span>
                        <select className="pm-worlds-select" value={coordPattern}
                          onChange={event => {
                            const next = event.target.value as CoordinationPattern
                            setCoordPattern(next)
                            if (next === 'leader-led' && !activeMembers.some(member => member.agentId === coordLead)) {
                              setCoordLead(activeMembers[0]?.agentId ?? '')
                            }
                            setNotice('')
                          }}>
                          <option value="independent">Independent — no coordination overhead</option>
                          <option value="peer">Peer — shared inbox and org context</option>
                          <option value="leader-led">Leader-led — one active lead coordinates</option>
                        </select>
                      </label>
                      {coordPattern === 'leader-led' && (
                        <label>
                          <span>Lead agent</span>
                          <select className="pm-worlds-select" value={coordLead}
                            onChange={event => { setCoordLead(event.target.value); setNotice('') }}>
                            {!activeMembers.length && <option value="">No active members</option>}
                            {activeMembers.map(member => (
                              <option key={member.agentId} value={member.agentId}>
                                {roster.agents.find(agent => agent.id === member.agentId)?.name ?? member.displayName}
                              </option>
                            ))}
                          </select>
                        </label>
                      )}
                    </div>
                    <div className="pm-team-brief-row">
                      <label>
                        <span>Concurrent runs</span>
                        <input className="pm-worlds-input" type="number" min={1} max={16} value={coordMax}
                          aria-label="Maximum concurrent runs"
                          onChange={event => { setCoordMax(Math.max(1, Math.min(16, Number(event.target.value) || 1))); setNotice('') }} />
                      </label>
                      <label>
                        <span>Scheduling</span>
                        <select className="pm-worlds-select" value={coordEnabled && !detail.archived ? 'on' : 'off'}
                          disabled={detail.archived}
                          onChange={event => { setCoordEnabled(event.target.value === 'on'); setNotice('') }}>
                          <option value="off">Paused</option>
                          <option value="on">On</option>
                        </select>
                      </label>
                    </div>
                    <p className="pm-team-muted-note">
                      {detail.runtime.mode === 'multi-process' ? 'Multi-process runtime' : 'Single-process runtime'}
                      {' · '}mode changes stay in the full workspace.
                    </p>
                    {!coordinationReady && (
                      <p className="pm-worlds-error" role="alert">
                        Leader-led teams need an active member as lead before saving.
                      </p>
                    )}
                    <div className="pm-team-brief-actions">
                      <button type="submit" className="pm-worlds-button"
                        disabled={!coordinationReady || saveCoordination.isPending}>
                        <Save size={16} />{saveCoordination.isPending ? 'Saving…' : 'Save coordination'}
                      </button>
                    </div>
                  </form>
                )}
              </section>
            </div>

            <section className="pm-worlds-card" aria-label="Reporting lines">
              <div className="pm-worlds-card-head">
                <div>
                  <h2>Reporting lines</h2>
                  <p>Manager and report relationships among team members. Reporting lines describe coordination and never grant extra permissions.</p>
                </div>
                <span className="pm-worlds-pill">{orgEdges.length}</span>
              </div>
              {orgChart.isError ? (
                <p className="pm-worlds-notice">Reporting lines are unavailable right now.</p>
              ) : !orgChart.data ? (
                <p role="status">Loading reporting lines…</p>
              ) : orgEdges.length === 0 ? (
                <Empty title="No reporting lines" detail="Add a manager and report below to describe how this team coordinates." />
              ) : (
                <ul className="pm-worlds-list pm-team-org-lines">
                  {orgEdges.map(edge => (
                    <li key={edge.reportAgentId}>
                      <div className="pm-team-member-row">
                        <span className="pm-worlds-row-icon" aria-hidden="true"><Users size={19} /></span>
                        <span className="pm-team-member-copy">
                          <strong>{memberDisplayName(edge.reportAgentId)}</strong>
                          <small>Reports to {memberDisplayName(edge.managerAgentId)}</small>
                        </span>
                        {canManage && (
                          <span className="pm-team-member-actions">
                            <button type="button"
                              aria-label={`Remove reporting line for ${memberDisplayName(edge.reportAgentId)}`}
                              disabled={removeReportingLine.isPending}
                              onClick={() => { setNotice(''); removeReportingLine.mutate(edge.reportAgentId) }}>
                              <Trash2 size={17} />
                            </button>
                          </span>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              )}
              {canManage && members.length >= 2 ? (
                <form className="pm-team-add-member pm-team-org-form" onSubmit={event => {
                  event.preventDefault()
                  if (!orgManagerValue || !orgReportValue || orgManagerValue === orgReportValue) return
                  setNotice('')
                  saveReportingLine.mutate()
                }}>
                  <label>
                    <span>Manager</span>
                    <select className="pm-worlds-select" aria-label="Reporting manager" value={orgManagerValue}
                      onChange={event => { setOrgManager(event.target.value); setNotice('') }}>
                      {members.map(member => (
                        <option key={member.agentId} value={member.agentId}>{memberDisplayName(member.agentId)}</option>
                      ))}
                    </select>
                  </label>
                  <label>
                    <span>Report</span>
                    <select className="pm-worlds-select" aria-label="Reporting report" value={orgReportValue}
                      onChange={event => { setOrgReport(event.target.value); setNotice('') }}>
                      {members.map(member => (
                        <option key={member.agentId} value={member.agentId}>{memberDisplayName(member.agentId)}</option>
                      ))}
                    </select>
                  </label>
                  <button type="submit" className="pm-worlds-button"
                    disabled={!orgManagerValue || !orgReportValue || orgManagerValue === orgReportValue || saveReportingLine.isPending}>
                    <Plus size={16} />{saveReportingLine.isPending ? 'Saving…' : 'Save reporting line'}
                  </button>
                </form>
              ) : canManage ? (
                <p className="pm-team-muted-note">Add at least two members to define reporting lines.</p>
              ) : null}
              <div className="pm-team-org-teams">
                <div className="pm-team-org-subhead">
                  <h3>Managed teams</h3>
                  <span className="pm-worlds-pill">{managedTeamEdges.length}</span>
                </div>
                <p className="pm-team-muted-note">
                  Explicit team-level relationships stored on this team. Supervision teams also project delivery teams from their effort scope automatically.
                </p>
                {managedTeamEdges.length > 0 && (
                  <ul className="pm-worlds-list pm-team-org-lines">
                    {managedTeamEdges.map(edge => {
                      const managed = roster.teams.find(team => team.id === edge.managedTeamId)
                      const managedName = managed?.name || edge.managedTeamId
                      return (
                        <li key={edge.managedTeamId}>
                          <div className="pm-team-member-row">
                            <span className="pm-worlds-row-icon" aria-hidden="true"><Users size={19} /></span>
                            <span className="pm-team-member-copy">
                              <strong>{managedName}</strong>
                              <small>{edge.relationship || 'supervises'} · {edge.status || 'active'}</small>
                            </span>
                            {canManage && (
                              <span className="pm-team-member-actions">
                                <button type="button" aria-label={`Remove managed team ${managedName}`}
                                  disabled={removeManagedTeam.isPending}
                                  onClick={() => { setNotice(''); removeManagedTeam.mutate(edge.managedTeamId) }}>
                                  <Trash2 size={17} />
                                </button>
                              </span>
                            )}
                          </div>
                        </li>
                      )
                    })}
                  </ul>
                )}
                {canManage && addableManagedTeams.length > 0 && (
                  <form className="pm-team-add-member pm-team-org-form" onSubmit={event => {
                    event.preventDefault()
                    if (!managedTeamValue) return
                    setNotice('')
                    saveManagedTeam.mutate()
                  }}>
                    <label>
                      <span>Managed team</span>
                      <select className="pm-worlds-select" aria-label="Managed team" value={managedTeamValue}
                        onChange={event => { setManagedTeamToAdd(event.target.value); setNotice('') }}>
                        {addableManagedTeams.map(team => (
                          <option key={team.id} value={team.id}>{team.name || team.id}</option>
                        ))}
                      </select>
                    </label>
                    <button type="submit" className="pm-worlds-button"
                      disabled={!managedTeamValue || saveManagedTeam.isPending}>
                      <Plus size={16} />{saveManagedTeam.isPending ? 'Saving…' : 'Add managed team'}
                    </button>
                  </form>
                )}
              </div>
            </section>

            <div className="pm-team-detail-grid">
              <section className="pm-worlds-card" aria-label="Active execution">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Active work</h2>
                    <p>Runs observed for this team. Owner state and transcripts stay in Agent Manager.</p>
                  </div>
                  <span className="pm-worlds-pill" data-tone={activeRuns.length ? 'gold' : undefined}>{activeRuns.length} running</span>
                </div>
                {running.isError ? (
                  <p className="pm-worlds-notice">Live execution status is unavailable right now.</p>
                ) : runs.length === 0 ? (
                  <Empty title="Nothing running" detail="When a member starts work here, its run appears in this list." />
                ) : (
                  <ul className="pm-worlds-list pm-team-runs">
                    {runs.map((entry, index) => (
                      <li key={`${entry.agentId}-${entry.runId}-${index}`}>
                        <Link className="pm-worlds-row" to={entry.runId ? `/activity?run=${encodeURIComponent(entry.runId)}` : '/activity'}>
                          <span className="pm-worlds-row-icon" aria-hidden="true"><Activity size={19} /></span>
                          <span className="pm-worlds-row-copy">
                            <strong>{roster.agents.find(agent => agent.id === entry.agentId)?.name ?? entry.agentId}</strong>
                            <small>{entry.state ? `Held · ${entry.state.replace(/_/g, ' ')}` : 'Executing now'}
                              {entry.runId ? ` · ${entry.runId.slice(0, 8)}` : ''}</small>
                          </span>
                          <ChevronRight size={17} aria-hidden="true" />
                        </Link>
                      </li>
                    ))}
                  </ul>
                )}
                {detail.coordination.leadAgentId && (
                  <div className="pm-settings-links">
                    <Link className="pm-worlds-button" data-variant="quiet"
                      to={agentProfilePath(detail.coordination.leadAgentId, detail.id)} style={{ textDecoration: 'none' }}>
                      <BookOpen size={16} />Lead profile and context
                    </Link>
                  </div>
                )}
              </section>

              <section className="pm-worlds-card" aria-label="Team tasks">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Team tasks</h2>
                    <p>Shared board for this team. Select a task to update status, assignment, priority or notes, or open the full board for drag-and-drop.</p>
                  </div>
                  <div className="pm-team-task-head-actions">
                    <button type="button" className="pm-worlds-button" data-variant="quiet"
                      aria-expanded={addingTask} onClick={() => { setAddingTask(value => !value); setNotice('') }}>
                      <Plus size={15} />New task
                    </button>
                    <button type="button" className="pm-worlds-button" data-variant="quiet"
                      onClick={() => openBoard(focusedTask || undefined)}>
                      <ListChecks size={16} />Open board
                    </button>
                  </div>
                </div>
                {addingTask && (
                  <form className="pm-team-new-task" onSubmit={event => { event.preventDefault(); createTask.mutate() }}>
                    <label>
                      <span>Task title</span>
                      <input className="pm-worlds-input" value={taskTitle} maxLength={200} required
                        aria-label="New team task title" placeholder="What should be done?"
                        onChange={event => setTaskTitle(event.target.value)} />
                    </label>
                    <div className="pm-team-brief-row">
                      <label>
                        <span>Assignee</span>
                        <select className="pm-worlds-select" aria-label="New task assignee" value={taskAssignee}
                          onChange={event => setTaskAssignee(event.target.value)}>
                          <option value="">Unassigned</option>
                          {members.map(member => (
                            <option key={member.agentId} value={member.agentId}>
                              {roster.agents.find(agent => agent.id === member.agentId)?.name ?? member.displayName}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label>
                        <span>Priority</span>
                        <select className="pm-worlds-select" aria-label="New task priority" value={taskPriority}
                          onChange={event => setTaskPriority(event.target.value)}>
                          <option value="P1">P1 · High</option>
                          <option value="P2">P2 · Normal</option>
                          <option value="P3">P3 · Low</option>
                        </select>
                      </label>
                    </div>
                    <div className="pm-team-brief-actions">
                      <button type="button" className="pm-worlds-button" data-variant="quiet"
                        onClick={() => { setAddingTask(false); setTaskTitle('') }}>Cancel</button>
                      <button type="submit" className="pm-worlds-button" disabled={!taskTitle.trim() || createTask.isPending}>
                        <Plus size={16} />{createTask.isPending ? 'Adding…' : 'Add task'}
                      </button>
                    </div>
                  </form>
                )}
                {board.isError ? (
                  <p className="pm-worlds-error" role="alert">Couldn’t load this team’s tasks.</p>
                ) : !board.data ? (
                  <p role="status">Loading tasks…</p>
                ) : tasks.length === 0 ? (
                  <Empty title="No tasks yet" detail="Add the first task above, or create one from a conversation." />
                ) : (
                  <ul className="pm-worlds-list pm-team-tasks">
                    {tasks.map(task => (
                      <li key={task.id} data-selected={task.id === focusedTask || undefined}>
                        <Link className="pm-worlds-row"
                          to={`/teams/${encodeURIComponent(detail.id)}?task=${encodeURIComponent(task.id)}`}>
                          <span className="pm-worlds-pill" data-tone={statusTone[task.status]}>{statusLabels[task.status]}</span>
                          <span className="pm-worlds-row-copy">
                            <strong>{task.title}</strong>
                            <small>{[roster.agents.find(agent => agent.id === task.assignee)?.name || task.assignee || 'Unassigned',
                              task.priority,
                              task.updatedAt ? new Date(task.updatedAt).toLocaleDateString() : ''].filter(Boolean).join(' · ')}</small>
                          </span>
                          <ChevronRight size={17} aria-hidden="true" />
                        </Link>
                      </li>
                    ))}
                  </ul>
                )}
                {selectedTask && (
                  <div className="pm-team-task-detail" aria-label={`Task ${selectedTask.title}`}>
                    <div className="pm-team-task-detail-head">
                      <div>
                        <small>Selected task</small>
                        <strong>{selectedTask.title}</strong>
                      </div>
                      <span className="pm-worlds-pill" data-tone={statusTone[selectedTask.status]}>
                        {statusLabels[selectedTask.status]}
                      </span>
                    </div>
                    <form className="pm-team-task-form" onSubmit={event => { event.preventDefault(); saveTask.mutate() }}>
                      <div className="pm-team-brief-row">
                        <label>
                          <span>Status</span>
                          <select className="pm-worlds-select" aria-label="Task status" value={taskStatus}
                            onChange={event => setTaskStatus(event.target.value as TeamTask['status'])}>
                            <option value="todo">To do</option>
                            <option value="in-progress">In progress</option>
                            <option value="blocked">Blocked</option>
                            <option value="done">Done</option>
                          </select>
                        </label>
                        <label>
                          <span>Assignee</span>
                          <select className="pm-worlds-select" aria-label="Task assignee" value={taskDraftAssignee}
                            onChange={event => setTaskDraftAssignee(event.target.value)}>
                            <option value="">Unassigned</option>
                            {members.map(member => (
                              <option key={member.agentId} value={member.agentId}>
                                {roster.agents.find(agent => agent.id === member.agentId)?.name ?? member.displayName}
                              </option>
                            ))}
                            {taskDraftAssignee && !members.some(member => member.agentId === taskDraftAssignee) && (
                              <option value={taskDraftAssignee}>
                                {roster.agents.find(agent => agent.id === taskDraftAssignee)?.name ?? taskDraftAssignee}
                              </option>
                            )}
                          </select>
                        </label>
                        <label>
                          <span>Priority</span>
                          <select className="pm-worlds-select" aria-label="Task priority" value={taskDraftPriority}
                            onChange={event => setTaskDraftPriority(event.target.value)}>
                            <option value="P1">P1 · High</option>
                            <option value="P2">P2 · Normal</option>
                            <option value="P3">P3 · Low</option>
                            {taskDraftPriority && !['P1', 'P2', 'P3'].includes(taskDraftPriority) && (
                              <option value={taskDraftPriority}>{taskDraftPriority}</option>
                            )}
                          </select>
                        </label>
                      </div>
                      <label>
                        <span>Add a note</span>
                        <textarea className="pm-worlds-input" rows={2} maxLength={1000} value={taskNote}
                          aria-label="Task note" placeholder="Progress evidence, blocker or next action…"
                          onChange={event => setTaskNote(event.target.value)} />
                      </label>
                      {selectedTask.notes && selectedTask.notes.length > 0 && (
                        <details className="pm-team-task-notes">
                          <summary>Notes ({selectedTask.notes.length})</summary>
                          <ul>
                            {selectedTask.notes.map((note, index) => (
                              <li key={`${note.at}-${index}`}>
                                <small>{note.by || 'Unknown'} · {note.at ? new Date(note.at).toLocaleString() : 'Unknown time'}</small>
                                <p>{note.text}</p>
                              </li>
                            ))}
                          </ul>
                        </details>
                      )}
                      <div className="pm-team-task-actions">
                        <button type="submit" className="pm-worlds-button" disabled={saveTask.isPending}>
                          <Save size={16} />{saveTask.isPending ? 'Saving…' : 'Save task'}
                        </button>
                        {confirmDeleteTask ? (
                          <span className="pm-team-remove-confirm">
                            <small>Delete this task from the team board?</small>
                            <button type="button" className="pm-worlds-button" data-variant="quiet"
                              onClick={() => setConfirmDeleteTask(false)}>Cancel</button>
                            <button type="button" className="pm-worlds-button" data-variant="quiet"
                              disabled={removeTask.isPending} onClick={() => removeTask.mutate()}>
                              {removeTask.isPending ? 'Deleting…' : 'Confirm delete'}
                            </button>
                          </span>
                        ) : (
                          <button type="button" className="pm-worlds-button" data-variant="quiet"
                            onClick={() => setConfirmDeleteTask(true)}>
                            <Trash2 size={15} />Delete task
                          </button>
                        )}
                      </div>
                    </form>
                  </div>
                )}
              </section>
            </div>

            {children.length > 0 && (
              <section className="pm-worlds-card" aria-label="Managed teams">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Teams reporting here</h2>
                    <p>Teams managed by this team. Relationships do not grant extra permissions.</p>
                  </div>
                  <span className="pm-worlds-pill">{children.length}</span>
                </div>
                <ul className="pm-worlds-list">
                  {children.map(child => (
                    <li key={child.id}>
                      <Link className="pm-worlds-row" to={`/teams/${encodeURIComponent(child.id)}`}>
                        <span className="pm-worlds-row-icon" aria-hidden="true"><Users size={19} /></span>
                        <span className="pm-worlds-row-copy">
                          <strong>{child.name}</strong>
                          <small>{child.memberIds.length} members · {child.name}</small>
                        </span>
                        <ChevronRight size={17} aria-hidden="true" />
                      </Link>
                    </li>
                  ))}
                </ul>
              </section>
            )}
            </>)}

            {view === 'files' && (
              <section className="pm-worlds-card pm-team-workspace pm-team-workspace-files" aria-label="Team files">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Shared files</h2>
                    <p>Files owned by this team. Changes here stay inside this team's shared workspace.</p>
                  </div>
                </div>
                <div className="pm-team-files-frame">
                  <TeamFilesTab teamId={detail.id}
                    showEffortWorkspaces={detail.purpose === 'delivery' && detail.lifetime === 'finite'} />
                </div>
              </section>
            )}

            {view === 'prompts' && (
              <section className="pm-worlds-card pm-team-workspace" aria-label="Team prompt matrix">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Prompt matrix</h2>
                    <p>What every member receives when this team launches. Expand a cell to inspect its sections.</p>
                  </div>
                </div>
                <TeamPromptMatrixPanel teamId={detail.id}
                  onNavigateToMember={agentId => navigate(agentProfilePath(agentId, detail.id))} />
              </section>
            )}

            {view === 'activity' && (
              <section className="pm-worlds-card pm-team-workspace pm-team-activity" aria-label="Team activity and board">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Team activity</h2>
                    <p>Handoffs, the shared task board and the team knowledge log.</p>
                  </div>
                  <button type="button" className="pm-worlds-button" data-variant="quiet"
                    onClick={() => openBoard(focusedTask || undefined)}>
                    <ListChecks size={16} />Open task board
                  </button>
                </div>
                <TeamActivityTab teamId={detail.id} members={members} allAgents={agents}
                  className="pm-team-activity-panel"
                  initialSubTab={activitySubTab} onSubTabChange={setActivitySubTab} />
              </section>
            )}
          </>
        )}

        <div className="pm-settings-links">
          <Link className="pm-worlds-button" data-variant="quiet" to="/tasks" style={{ textDecoration: 'none' }}>
            <ListChecks size={17} />All tasks
          </Link>
          <Link className="pm-worlds-button" data-variant="quiet" to="/activity" style={{ textDecoration: 'none' }}>
            <Activity size={17} />Activity and reports
          </Link>
        </div>
      </div>
    </PageFrame>
  )
}
