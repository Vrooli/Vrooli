/**
 * TeamDashboardTab - Consolidated team dashboard with identity, schedule, and activity.
 *
 * Three-section layout:
 * 1. "What" - Team Identity (mission, member roster, runtime + coordination policy)
 * 2. "When" - Schedule (next up, upcoming heartbeats)
 * 3. "What happened" - Activity Feed (stats, filterable log entries)
 *
 * Reports health and last-active timestamps to the parent via callbacks.
 */

import { useEffect, useMemo, useState, useCallback } from 'react'
import { Activity, AlertTriangle, ArrowUpRight, CheckCircle2, Clock, Cpu, ExternalLink, ChevronDown, HelpCircle, PauseCircle, Target, Users } from 'lucide-react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import type {
  TeamDetails,
  TeamRole,
  UpdateTeamRequest,
  Coordination,
  CoordinationCapabilities,
  CoordinationPattern,
  Execution,
  MessagingMode,
  QueuePolicy,
  ReportingMode,
  RuntimeMode,
} from '@/types/team'
import type { Agent } from '@/types/agent'
import { cn } from '@/lib/utils'
import { selectors } from '@/constants/selectors'
import * as heartbeatService from '@/services/heartbeatService'
import { projectHeartbeatOwnerStatus } from '@/services/heartbeatService'
import type { HeartbeatConfig, TeamExecutionStatus, TeamLogEntry, TeamRunAccounting } from '@/services/heartbeatService'
import { ExpandableDescription } from '@/components/shared/ExpandableDescription'
import { AgentColorBadge } from '@/components/shared/AgentColorBadge'
import { TeamPurposePanel } from '@/components/team/TeamPurposePanel'
import { TeamEffortsPanel } from '@/components/team/TeamEffortsPanel'
import { runDetailPath } from '@/app/routes/route-paths'
import { formatRelativeTime, formatRelativePastTime, formatDate } from '@/lib/timeUtils'
import { formatScheduleSummary } from '@/lib/scheduleUtils'
import {
  buildBoundedParallelExecution,
  buildIndependentCoordination,
  buildLeaderLedCoordination,
  buildPeerCoordination,
  buildSerializedExecution,
} from '@/lib/schemas'

interface TeamDashboardTabProps {
  team: TeamDetails
  onSetRoles?: (roles: TeamRole[]) => Promise<TeamRole[]>
  onUpdate: (updates: UpdateTeamRequest) => Promise<void>
  /** All agents for resolving appearance colors in member badges */
  allAgents?: Agent[]
  /** Called when the user clicks an upcoming heartbeat entry */
  onNavigateToMemberHeartbeat?: (agentId: string) => void
  /** Called when the user clicks a member in the roster */
  onNavigateToMember?: (agentId: string) => void
  /** Report computed health to parent */
  onHealthChange?: (health: 'green' | 'yellow' | 'red' | 'gray' | 'running') => void
  /** Report most-recent activity timestamp to parent */
  onLastActiveChange?: (lastActive: string | null) => void
}

const LOGS_PAGE_SIZE = 25

type DashboardStatus = 'loading' | 'unknown' | 'idle' | 'running' | 'healthy' | 'attention' | 'blocked' | 'paused' | 'waiting'

type DashboardFixture = {
  status: Exclude<DashboardStatus, 'loading'>
  coverage: 'complete' | 'partial'
  label: string
}

const dashboardFixtures: Record<string, DashboardFixture> = {
  active: { status: 'healthy', coverage: 'complete', label: 'Active state' },
  paused: { status: 'paused', coverage: 'complete', label: 'Paused state' },
  blocked: { status: 'blocked', coverage: 'complete', label: 'Blocked state' },
  idle: { status: 'idle', coverage: 'complete', label: 'Idle state' },
  partial: { status: 'healthy', coverage: 'partial', label: 'Partial-coverage state' },
  unknown: { status: 'unknown', coverage: 'partial', label: 'Unknown-health state' },
}

const dashboardStatusCopy: Record<DashboardStatus, { label: string; tone: string; description: string }> = {
  loading: { label: 'Loading health', tone: 'text-muted-foreground', description: 'Reading current owner evidence.' },
  unknown: { label: 'Health unknown', tone: 'text-muted-foreground', description: 'Current owner health evidence is unavailable.' },
  idle: { label: 'Idle', tone: 'text-muted-foreground', description: 'The team is configured, but no owner execution has started yet.' },
  healthy: { label: 'Healthy', tone: 'text-app-success', description: 'Recent owner evidence is current.' },
  running: { label: 'Running', tone: 'text-primary', description: 'An owner execution is currently active.' },
  attention: { label: 'Needs attention', tone: 'text-app-warning', description: 'Recent owner evidence includes a failed execution or retained unresolved ownership.' },
  waiting: { label: 'Waiting for capacity', tone: 'text-muted-foreground', description: 'The exact owner request is retained and will retry on an eligible scheduled check when capacity is available.' },
  blocked: { label: 'Blocked', tone: 'text-app-danger', description: 'Work cannot advance until the next action is completed.' },
  paused: { label: 'Paused', tone: 'text-app-warning', description: 'Execution is paused; current completion is not inferred.' },
}

function initials(value: string): string {
  return value.split(/\s+/).map((part) => part[0]).join('').slice(0, 2).toUpperCase() || '?'
}

/**
 * Team dashboard tab - identity, schedule, and activity in one view.
 */
export function TeamDashboardTab({
  team,
  onUpdate,
  allAgents,
  onNavigateToMemberHeartbeat,
  onNavigateToMember,
  onHealthChange,
  onLastActiveChange,
}: TeamDashboardTabProps) {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const dashboardFixture = dashboardFixtures[searchParams.get('ux-state') ?? '']
  // --- Heartbeat polling state ---
  const [heartbeatConfigs, setHeartbeatConfigs] = useState<HeartbeatConfig[]>([])
  const [isLoadingHeartbeats, setIsLoadingHeartbeats] = useState(false)
  const [heartbeatError, setHeartbeatError] = useState<string | null>(null)
  const [heartbeatsLoaded, setHeartbeatsLoaded] = useState(false)
  const [teamExecutionStatus, setTeamExecutionStatus] = useState<TeamExecutionStatus | null>(null)
  const [executionStatusLoaded, setExecutionStatusLoaded] = useState(false)
  const [executionStatusError, setExecutionStatusError] = useState(false)

  const leaderEffortRefs = useMemo(() => [...new Set(heartbeatConfigs.flatMap(config =>
    config.finiteLeader?.effortRef && !config.finiteLeader.retired ? [config.finiteLeader.effortRef] : [],
  ))], [heartbeatConfigs])

  // --- Activity feed state ---
  const [teamLogs, setTeamLogs] = useState<TeamLogEntry[]>([])
  const [logsOffset, setLogsOffset] = useState(0)
  const [hasMoreLogs, setHasMoreLogs] = useState(false)
  const [isLoadingLogs, setIsLoadingLogs] = useState(false)
  const [logsError, setLogsError] = useState<string | null>(null)
  const [memberFilter, setMemberFilter] = useState('')
  const [openWorkCount, setOpenWorkCount] = useState<number | null>(null)
  const [accountingResult, setAccounting] = useState<TeamRunAccounting | null>(null)
  const [accountingError, setAccountingError] = useState<string | null>(null)
  const accounting = accountingResult?.teamId === team.id && (accountingResult.agentId ?? '') === memberFilter ? accountingResult : null

  useEffect(() => {
    let active = true
    let loading = false
    setAccounting(null)
    setAccountingError(null)
    const load = async () => {
      if (loading) return
      loading = true
      try {
        const result = await heartbeatService.getTeamRunAccounting(team.id, memberFilter || undefined)
        if (active) { setAccounting(result); setAccountingError(null) }
      } catch {
        if (active) { setAccounting(null); setAccountingError('Owner run accounting unavailable.') }
      } finally { loading = false }
    }
    void load()
    const interval = setInterval(() => void load(), 60_000)
    return () => { active = false; clearInterval(interval) }
  }, [team.id, memberFilter])

  // --- Agents lookup ---
  const agentsById = useMemo(() => {
    const map = new Map<string, Agent>()
    for (const agent of allAgents ?? []) {
      map.set(agent.id, agent)
    }
    return map
  }, [allAgents])

  // --- Handlers ---
  const handleMissionChange = useCallback(
    (value: string) => {
      void onUpdate({ mission: value })
    },
    [onUpdate],
  )

  const resolvedLeadAgentId = useMemo(() => {
    return team.coordination.leadAgentId || team.members[0]?.agentId || ''
  }, [team.coordination.leadAgentId, team.members])

  useEffect(() => {
    let cancelled = false

    const loadOpenWorkCount = async () => {
      try {
        const response = await fetch('/embedded/swarm-manager/api/v1/backlog?archived=false')
        if (!response.ok) throw new Error(`Swarm Manager responded with ${response.status}`)
        const payload = (await response.json()) as {
          items?: Array<{
            status?: string
            tags?: string[]
            created_by?: { profile_key?: string }
          }>
        }
        const terminalStatuses = new Set(['done', 'completed', 'cancelled', 'dropped', 'archived'])
        const teamPrefix = `${team.id}/`
        const count = (payload.items ?? []).filter((item) => {
          const belongsToTeam =
            (item.tags ?? []).includes(team.id) || item.created_by?.profile_key?.startsWith(teamPrefix)
          return belongsToTeam && !terminalStatuses.has((item.status ?? '').toLowerCase())
        }).length
        if (!cancelled) setOpenWorkCount(count)
      } catch {
        if (!cancelled) setOpenWorkCount(null)
      }
    }

    void loadOpenWorkCount()
    return () => {
      cancelled = true
    }
  }, [team.id])

  const buildCoordinationPreset = useCallback(
    (pattern: CoordinationPattern, runtimeMode: RuntimeMode): Coordination => {
      if (pattern === 'leader-led') {
        return buildLeaderLedCoordination(resolvedLeadAgentId, runtimeMode)
      }
      if (pattern === 'peer') {
        return buildPeerCoordination()
      }
      return buildIndependentCoordination()
    },
    [resolvedLeadAgentId],
  )

  const handleRuntimeModeChange = useCallback(
    (mode: RuntimeMode) => {
      if (mode === team.runtime.mode) return

      if (mode === 'single-process') {
        if (!resolvedLeadAgentId) return
        void onUpdate({
          runtime: { mode },
          coordination: buildLeaderLedCoordination(resolvedLeadAgentId, 'single-process'),
          execution: buildSerializedExecution(),
        })
        return
      }

      const nextPattern = team.coordination.pattern
      const nextCoordination = buildCoordinationPreset(nextPattern, 'multi-process')
      const nextExecution =
        team.execution.queuePolicy === 'serialized'
          ? buildBoundedParallelExecution(Math.max(2, team.execution.maxConcurrentRuns))
          : team.execution

      void onUpdate({
        runtime: { mode },
        coordination: nextCoordination,
        execution: nextExecution,
      })
    },
    [buildCoordinationPreset, onUpdate, resolvedLeadAgentId, team.coordination.pattern, team.execution, team.runtime.mode],
  )

  const handleCoordinationPatternChange = useCallback(
    (pattern: CoordinationPattern) => {
      if (pattern === team.coordination.pattern) return
      if (team.runtime.mode === 'single-process' && pattern !== 'leader-led') return

      if (pattern === 'leader-led' && !resolvedLeadAgentId) return

      const nextCoordination =
        pattern === 'leader-led'
          ? buildLeaderLedCoordination(resolvedLeadAgentId, team.runtime.mode)
          : buildCoordinationPreset(pattern, team.runtime.mode)

      const nextExecution =
        team.runtime.mode === 'single-process'
          ? buildSerializedExecution()
          : team.execution

      void onUpdate({
        coordination: nextCoordination,
        execution: nextExecution,
      })
    },
    [buildCoordinationPreset, onUpdate, resolvedLeadAgentId, team.coordination.pattern, team.execution, team.runtime.mode],
  )

  const handleLeadAgentChange = useCallback(
    (leadAgentId: string) => {
      if (!leadAgentId) return
      void onUpdate({
        coordination: {
          ...team.coordination,
          leadAgentId,
        },
      })
    },
    [onUpdate, team.coordination],
  )

  const handleReportingModeChange = useCallback(
    (reportingMode: ReportingMode) => {
      void onUpdate({
        coordination: {
          ...team.coordination,
          reportingMode,
        },
      })
    },
    [onUpdate, team.coordination],
  )

  const handleMessagingModeChange = useCallback(
    (messagingMode: MessagingMode) => {
      const nextCapabilities: CoordinationCapabilities = {
        ...team.coordination.capabilities,
      }
      if (messagingMode !== 'async-inbox') {
        nextCapabilities.injectInbox = false
      }

      void onUpdate({
        coordination: {
          ...team.coordination,
          messagingMode,
          capabilities: nextCapabilities,
        },
      })
    },
    [onUpdate, team.coordination],
  )

  const handleCapabilityToggle = useCallback(
    (key: keyof CoordinationCapabilities, checked: boolean) => {
      const nextCapabilities: CoordinationCapabilities = {
        ...team.coordination.capabilities,
        [key]: checked,
      }
      if (key === 'injectInbox' && checked) {
        nextCapabilities.injectInbox = true
      }
      if (key === 'allowPeerTriggers' && checked && team.runtime.mode !== 'multi-process') {
        return
      }
      if (key === 'injectInbox' && checked && team.coordination.messagingMode !== 'async-inbox') {
        return
      }
      void onUpdate({
        coordination: {
          ...team.coordination,
          capabilities: nextCapabilities,
        },
      })
    },
    [onUpdate, team.coordination, team.runtime.mode],
  )

  const handleQueuePolicyChange = useCallback(
    (queuePolicy: QueuePolicy) => {
      if (team.runtime.mode === 'single-process') return

      const nextExecution: Execution =
        queuePolicy === 'serialized'
          ? buildSerializedExecution()
          : buildBoundedParallelExecution(Math.max(2, team.execution.maxConcurrentRuns))

      void onUpdate({ execution: nextExecution })
    },
    [onUpdate, team.execution.maxConcurrentRuns, team.runtime.mode],
  )

  const handleMaxConcurrentRunsChange = useCallback(
    (value: string) => {
      const parsed = Number.parseInt(value, 10)
      if (!Number.isFinite(parsed) || parsed < 2 || team.execution.queuePolicy !== 'bounded-parallel') {
        return
      }
      void onUpdate({
        execution: {
          queuePolicy: 'bounded-parallel',
          maxConcurrentRuns: parsed,
        },
      })
    },
    [onUpdate, team.execution.queuePolicy],
  )

  const runtimeSummary =
    team.runtime.mode === 'single-process'
      ? 'One leader session coordinates the team through Claude Code interop.'
      : 'Each team member runs in its own process with an explicit queue policy.'

  const coordinationSummary = (() => {
    if (team.coordination.pattern === 'leader-led') {
      return `Leader-led coordination with ${team.coordination.messagingMode} messaging and ${team.coordination.reportingMode} reporting.`
    }
    if (team.coordination.pattern === 'peer') {
      return `Peer coordination with ${team.coordination.messagingMode} messaging and ${team.coordination.reportingMode} reporting.`
    }
    return 'Independent specialists operate without a coordinator by default.'
  })()

  const executionSummary =
    team.execution.queuePolicy === 'serialized'
      ? 'Serialized execution keeps one active heartbeat run at a time.'
      : `Bounded parallel execution allows up to ${team.execution.maxConcurrentRuns} concurrent runs.`

  // --- Upcoming heartbeats ---
  const upcomingHeartbeats = useMemo(() => {
    const membersById = new Map(team.members.map((m) => [m.agentId, m]))
    const entries: { config: HeartbeatConfig; memberName: string; nextRun: Date }[] = []
    for (const config of heartbeatConfigs) {
      if (config.effectiveState !== 'scheduled') continue
      const memberName = membersById.get(config.agentId)?.displayName ?? config.agentId
      const times = config.nextExecutions ?? (config.nextExecution ? [config.nextExecution] : [])
      for (const iso of times) {
        const nextRun = new Date(iso)
        if (!Number.isNaN(nextRun.getTime())) {
          entries.push({ config, memberName, nextRun })
        }
      }
    }
    return entries.sort((a, b) => a.nextRun.getTime() - b.nextRun.getTime())
  }, [heartbeatConfigs, team.members])

  // Filter upcoming to next 24 hours
  const upcoming24h = useMemo(() => {
    const cutoff = Date.now() + 86_400_000
    return upcomingHeartbeats.filter((e) => e.nextRun.getTime() <= cutoff)
  }, [upcomingHeartbeats])

  const enabledHeartbeatCount = useMemo(() => {
    return heartbeatConfigs.filter((c) => c.enabled).length
  }, [heartbeatConfigs])

  // Local files are not an AM run ledger. Finite leaders and program
  // heartbeats produce executions without local logs, and lastExecution is one snapshot.
  const summaryStats = useMemo(() => {
    const now = Date.now()
    const oneDayAgo = now - 86_400_000
    const recentLogs = teamLogs.filter((l) => {
      const timestamp = new Date(l.timestamp).getTime()
      return timestamp >= oneDayAgo && timestamp <= now
    })
    return { localLogCount24h: recentLogs.length }
  }, [teamLogs])

  // --- Heartbeat polling (10s) ---
  useEffect(() => {
    let isActive = true
    let isFirstLoad = true
    setHeartbeatsLoaded(false)
    setHeartbeatConfigs([])
    setTeamExecutionStatus(null)
    setExecutionStatusLoaded(false)
    setExecutionStatusError(false)
    const loadHeartbeats = async () => {
      if (isFirstLoad) {
        setIsLoadingHeartbeats(true)
        setHeartbeatError(null)
      }
      try {
        const [configsResult, statusResult] = await Promise.allSettled([
          heartbeatService.listHeartbeats(team.id),
          heartbeatService.getTeamExecutionStatus(team.id),
        ])
        if (!isActive) return
        if (configsResult.status === 'fulfilled') {
          setHeartbeatConfigs(configsResult.value)
          setHeartbeatError(null)
          setHeartbeatsLoaded(true)
        } else {
          throw configsResult.reason
        }
        if (statusResult.status === 'fulfilled') {
          setTeamExecutionStatus(statusResult.value)
          setExecutionStatusError(false)
        } else {
          setTeamExecutionStatus(null)
          setExecutionStatusError(true)
        }
        setExecutionStatusLoaded(true)
      } catch (error) {
        if (!isActive) return
        if (isFirstLoad) console.warn('Failed to load heartbeat schedule:', error)
        setHeartbeatConfigs([])
        setHeartbeatError('Unable to load heartbeat schedule.')
        setHeartbeatsLoaded(false)
      } finally {
        if (isActive && isFirstLoad) setIsLoadingHeartbeats(false)
        isFirstLoad = false
      }
    }

    void loadHeartbeats()
    const interval = setInterval(() => void loadHeartbeats(), 10_000)
    return () => {
      isActive = false
      clearInterval(interval)
    }
  }, [team.id, team.enabled])

  // --- Team logs loading ---
  useEffect(() => {
    let isActive = true
    const loadLogs = async () => {
      setIsLoadingLogs(true)
      setLogsError(null)
      try {
        const response = await heartbeatService.listTeamLogs(team.id, {
          limit: LOGS_PAGE_SIZE,
          offset: logsOffset,
          agentId: memberFilter || undefined,
        })
        if (!isActive) return
        if (logsOffset === 0) {
          setTeamLogs(response.logs)
        } else {
          setTeamLogs((prev) => [...prev, ...response.logs])
        }
        setHasMoreLogs(response.hasMore)
      } catch (error) {
        if (!isActive) return
        console.warn('Failed to load team logs:', error)
        setLogsError('Local logs unavailable.')
        if (logsOffset === 0) setTeamLogs([])
      } finally {
        if (isActive) setIsLoadingLogs(false)
      }
    }

    void loadLogs()
    return () => {
      isActive = false
    }
  }, [team.id, logsOffset, memberFilter])

  // Reset pagination when filter changes
  useEffect(() => {
    setLogsOffset(0)
    setTeamLogs([])
  }, [memberFilter])

  // --- Health computation ---
  useEffect(() => {
    if (!team.enabled || heartbeatError || !heartbeatsLoaded || executionStatusError || !executionStatusLoaded) {
      onHealthChange?.('gray')
    } else {
      const ownerStates = heartbeatConfigs.map((config) => projectHeartbeatOwnerStatus(config, teamExecutionStatus, { queueReadAvailable: !executionStatusError }))
      const hasAdmissionDeferred = ownerStates.includes('admission_deferred') || Boolean(teamExecutionStatus?.admissionDeferredAgentIds?.length)
      const hasUnresolved = ownerStates.some((status) => [
        'approval_pending', 'needs_review', 'observer_unavailable', 'preparation_interrupted', 'uncertain', 'unreachable', 'unavailable', 'degraded',
      ].includes(status)) || Boolean(teamExecutionStatus?.watcherUnavailableAgentIds?.length
        || teamExecutionStatus?.needsReviewAgentIds?.length
        || teamExecutionStatus?.approvalPendingAgentIds?.length
        || teamExecutionStatus?.uncertainAgentIds?.length
        || teamExecutionStatus?.unreachableAgentIds?.length
        || teamExecutionStatus?.preparationInterruptedAgentIds?.length
        )
      const hasFailure = ownerStates.includes('failed') || ownerStates.includes('broken')
      const hasRunning = ownerStates.includes('running') || Boolean(teamExecutionStatus?.runningAgentIds?.length)
      const hasPaused = ownerStates.includes('paused') || Boolean(teamExecutionStatus?.pausedAgentIds?.length)
      if (hasUnresolved) {
        onHealthChange?.('yellow')
      } else if (hasFailure) {
        const failedConfigs = heartbeatConfigs.filter((config) =>
          ['failed', 'broken'].includes(projectHeartbeatOwnerStatus(config, teamExecutionStatus, { queueReadAvailable: !executionStatusError })),
        )
        const latestFailure = [...failedConfigs].sort((a, b) =>
          new Date(b.lastExecution?.startedAt ?? '1970-01-01T00:00:00Z').getTime() - new Date(a.lastExecution?.startedAt ?? '1970-01-01T00:00:00Z').getTime(),
        )[0]
        const latestExecution = [...heartbeatConfigs].sort((a, b) =>
          new Date(b.lastExecution?.startedAt ?? '1970-01-01T00:00:00Z').getTime() - new Date(a.lastExecution?.startedAt ?? '1970-01-01T00:00:00Z').getTime(),
        )[0]
        onHealthChange?.(latestFailure === latestExecution ? 'red' : 'yellow')
      } else if (hasRunning || hasPaused) {
        onHealthChange?.(hasRunning ? 'running' : 'gray')
      } else if (hasAdmissionDeferred) {
        onHealthChange?.('gray')
      } else if (ownerStates.includes('completed')) {
        onHealthChange?.('green')
      } else {
        onHealthChange?.('gray')
      }
    }

    // Last active
    const allExecs = heartbeatConfigs
      .filter((c) => c.lastExecution?.startedAt)
      .map((c) => c.lastExecution?.startedAt as string)
    if (allExecs.length > 0) {
      const sorted = allExecs.sort((a, b) => new Date(b).getTime() - new Date(a).getTime())
      onLastActiveChange?.(sorted[0] ?? null)
    } else {
      onLastActiveChange?.(null)
    }
  }, [heartbeatConfigs, heartbeatError, heartbeatsLoaded, teamExecutionStatus, executionStatusError, executionStatusLoaded, team.enabled, onHealthChange, onLastActiveChange])

  // --- Load more handler ---
  const handleLoadMore = useCallback(() => {
    setLogsOffset((prev) => prev + LOGS_PAGE_SIZE)
  }, [])

  // Resolve member name from agentId
  const resolveMemberName = useCallback(
    (agentId: string): string => {
      const member = team.members.find((m) => m.agentId === agentId)
      return member?.displayName ?? agentId
    },
    [team.members],
  )

  // Resolve role names from role IDs
  const roleNameMap = useMemo(() => {
    const map = new Map<string, string>()
    for (const role of team.roles) {
      map.set(role.id, role.name)
    }
    return map
  }, [team.roles])

  // RCL applicability: the library's collection/navigation primitives do not
  // model this domain-specific overview. Keep the mission, evidence states,
  // and operator guidance local; reuse existing Prompt Manager primitives and
  // hooks for editing, rows, and data loading rather than forcing a generic
  // library asset to own dashboard semantics.
  const computedDashboardStatus = useMemo<DashboardStatus>(() => {
    if (!team.enabled) return 'paused'
    if (heartbeatError || executionStatusError) return 'unknown'
    if (isLoadingHeartbeats || !heartbeatsLoaded) return 'loading'
    if (!executionStatusLoaded) return 'loading'
    const ownerStates = heartbeatConfigs.map((config) => projectHeartbeatOwnerStatus(config, teamExecutionStatus, { queueReadAvailable: !executionStatusError }))
    const hasAdmissionDeferred = ownerStates.includes('admission_deferred') || Boolean(teamExecutionStatus?.admissionDeferredAgentIds?.length)
    const retained = Boolean(teamExecutionStatus?.watcherUnavailableAgentIds?.length
      || teamExecutionStatus?.needsReviewAgentIds?.length
      || teamExecutionStatus?.approvalPendingAgentIds?.length
      || teamExecutionStatus?.uncertainAgentIds?.length
      || teamExecutionStatus?.unreachableAgentIds?.length
      || teamExecutionStatus?.preparationInterruptedAgentIds?.length
      )
    if (retained || ownerStates.some((status) => [
      'approval_pending', 'needs_review', 'observer_unavailable', 'preparation_interrupted', 'uncertain', 'unreachable', 'unavailable',
    ].includes(status)) || ownerStates.includes('failed') || ownerStates.includes('broken')) return 'attention'
    if (accounting?.terminalReasons.blocked) return 'blocked'
    if (ownerStates.includes('running') || Boolean(teamExecutionStatus?.runningAgentIds?.length)) return 'running'
    if (ownerStates.includes('paused') || Boolean(teamExecutionStatus?.pausedAgentIds?.length)) return 'paused'
    if (hasAdmissionDeferred) return 'waiting'
    if (ownerStates.includes('unknown')) return 'unknown'
    if (ownerStates.includes('completed')) return 'healthy'
    if (ownerStates.includes('team-disabled') || ownerStates.includes('paused')) return 'paused'
    if (ownerStates.length === 0 || ownerStates.some((status) => ['idle', 'disabled', 'not-scheduled'].includes(status))) return 'idle'
    return 'unknown'
  }, [accounting?.terminalReasons.blocked, heartbeatConfigs, heartbeatError, heartbeatsLoaded, executionStatusError, executionStatusLoaded, teamExecutionStatus, isLoadingHeartbeats, team.enabled])
  const dashboardStatus = dashboardFixture?.status ?? computedDashboardStatus
  const dashboardCoverage = dashboardFixture?.coverage ?? (accounting?.coverage.partial ? 'partial' : 'complete')
  const statusCopy = dashboardStatus === 'paused' && !team.enabled
    ? { ...dashboardStatusCopy.paused, description: 'Heartbeats are disabled; current execution is unknown.' }
    : dashboardStatusCopy[dashboardStatus]
  const nextHeartbeat = upcoming24h[0]
  const lastActivity = heartbeatConfigs
    .map((config) => config.lastExecution?.startedAt)
    .filter((value): value is string => Boolean(value))
    .sort((a, b) => new Date(b).getTime() - new Date(a).getTime())[0]
  const workSummary = openWorkCount === null
    ? 'Open work unavailable'
    : `${openWorkCount} open item${openWorkCount === 1 ? '' : 's'}`
  const statusIcon = dashboardStatus === 'paused'
    ? <PauseCircle aria-hidden="true" className="h-4 w-4" />
    : dashboardStatus === 'blocked' || dashboardStatus === 'attention'
      ? <AlertTriangle aria-hidden="true" className="h-4 w-4" />
      : dashboardStatus === 'waiting'
        ? <Clock aria-hidden="true" className="h-4 w-4" />
      : dashboardStatus === 'running'
        ? <Activity aria-hidden="true" className="h-4 w-4" />
      : dashboardStatus === 'idle'
        ? <Clock aria-hidden="true" className="h-4 w-4" />
        : dashboardStatus === 'unknown' || dashboardStatus === 'loading'
        ? <HelpCircle aria-hidden="true" className="h-4 w-4" />
        : <CheckCircle2 aria-hidden="true" className="h-4 w-4" />

  return (
    <div className="space-y-6 pb-6 sm:pb-0" data-testid="team-dashboard" data-dashboard-status={dashboardStatus} data-dashboard-coverage={dashboardCoverage} data-dashboard-fixture={dashboardFixture ? 'true' : 'false'}>
      {dashboardFixture && <div role="note" data-testid={selectors.teamDashboard.fixtureNotice} className="flex items-start gap-2 rounded-xl border border-app-info/30 bg-app-info/10 px-3 py-2 text-xs text-app-info dark:text-app-info"><span className="font-semibold">Fixture preview:</span><span>{dashboardFixture.label} rendered against the current team shell. This is isolated visual evidence, not live execution health.</span></div>}
      <header className="space-y-4" aria-label="Team overview">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 items-start gap-3">
            <div className="grid h-12 w-12 shrink-0 place-items-center rounded-2xl border border-primary/30 bg-primary/10 text-primary" aria-hidden="true">
              <Users className="h-6 w-6" />
            </div>
            <div className="min-w-0">
              <p className="text-[11px] font-semibold uppercase tracking-[0.16em] text-primary">Team overview</p>
              <h2 id="team-dashboard-title" className="mt-1 line-clamp-2 break-words text-xl font-semibold tracking-tight text-foreground sm:text-2xl">{team.displayName}</h2>
              <div className="mt-2 flex flex-wrap gap-1.5" aria-label="Team summary">
                <span className="rounded-full border border-border px-2 py-1 text-[11px] text-muted-foreground">{team.purpose ?? 'Team'}</span>
                <span className="rounded-full border border-border px-2 py-1 text-[11px] text-muted-foreground">{team.runtime.mode === 'single-process' ? 'Single-process' : 'Multi-process'}</span>
                <span className={cn('inline-flex items-center gap-1 rounded-full border px-2 py-1 text-[11px]', statusCopy.tone, 'border-current/30')}>
                  {statusIcon}<span>{statusCopy.label}</span>
                </span>
              </div>
            </div>
          </div>
          <a href="/swarm-manager" target="_blank" rel="noreferrer" className="inline-flex min-h-11 w-full shrink-0 items-center justify-center gap-2 rounded-lg border border-primary/40 bg-primary/10 px-3 text-sm font-medium text-primary hover:bg-primary/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary sm:w-auto">
            Review work feed <ArrowUpRight aria-hidden="true" className="h-4 w-4" />
          </a>
        </div>

        {dashboardStatus === 'paused' && (
          <div role="status" className="flex items-start gap-3 rounded-xl border border-app-warning/30 bg-app-warning/10 p-3 text-sm">
            <PauseCircle aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-app-warning" />
            <div><strong className="font-medium text-app-warning">Team is paused.</strong><p className="mt-0.5 text-muted-foreground">Existing activity is retained, but no current execution should be inferred.</p><p className="mt-1 text-foreground"><strong>Next:</strong> review retained evidence and resume only when explicitly authorized; then verify the next scheduled heartbeat.</p><a className="mt-2 inline-flex min-h-10 items-center rounded-lg border border-app-warning/40 px-3 text-xs font-medium text-app-warning hover:bg-app-warning/10 dark:text-app-warning" href="#dashboard-activity">Review retained evidence</a></div>
          </div>
        )}

        <section className="rounded-2xl border border-primary/30 bg-gradient-to-br from-primary/15 via-primary/5 to-muted/30 p-4 shadow-sm sm:p-5" aria-labelledby="mission-heading" role="region" data-testid={selectors.teamDashboard.mission}>
          <div className="flex items-start gap-3">
            <Target aria-hidden="true" className="mt-0.5 h-5 w-5 shrink-0 text-primary" />
            <div className="min-w-0 flex-1">
              <p id="mission-heading" className="text-[11px] font-semibold uppercase tracking-[0.16em] text-primary">Mission</p>
              <ExpandableDescription value={team.mission ?? ''} onChange={handleMissionChange} placeholder="Add a mission statement..." className="mt-2 text-base leading-snug text-foreground sm:text-xl" maxLines={0} />
              <p className="mt-2 text-xs text-muted-foreground">Tap or click to edit · saves automatically</p>
            </div>
          </div>
        </section>

        <nav aria-label="Dashboard sections" className="sticky top-2 z-10 mb-1 grid grid-cols-4 gap-1 rounded-xl border border-border bg-background/95 p-1 shadow-lg backdrop-blur sm:hidden">
          {[['dashboard-work', 'Work'], ['dashboard-schedule', 'Schedule'], ['dashboard-people', 'People'], ['dashboard-activity', 'Activity']].map(([href, label]) => (
            <a key={href} href={`#${href}`} className="flex min-h-11 items-center justify-center rounded-lg px-2 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary">{label}</a>
          ))}
        </nav>

        <div role="region" className="grid grid-cols-2 gap-2 px-1 pb-1 sm:grid-cols-2 lg:grid-cols-5" aria-label="Team metrics">
          {[
            { label: 'Team health', value: statusCopy.label, note: statusCopy.description, tone: statusCopy.tone },
            { label: 'Members', value: String(team.members.length), note: 'registered members', tone: 'text-foreground' },
            { label: 'Next activity', value: team.enabled && nextHeartbeat ? formatRelativeTime(nextHeartbeat.nextRun) : '—', note: team.enabled && nextHeartbeat ? nextHeartbeat.memberName : team.enabled ? 'No schedule observed' : 'heartbeats paused', tone: 'text-foreground' },
            { label: 'Open work', value: workSummary, note: openWorkCount === null ? 'read unavailable' : 'from unified work feed', tone: 'text-foreground' },
            { label: 'Last activity', value: lastActivity ? formatRelativePastTime(new Date(lastActivity)) : 'Unknown', note: lastActivity ? 'latest owner evidence' : 'no execution record', tone: 'text-foreground' },
          ].map((metric) => (
            <div key={metric.label} className="min-w-0 rounded-xl border border-border bg-muted/30 p-3">
              <p className="text-[11px] text-muted-foreground">{metric.label}</p>
              <p className={cn('mt-2 min-h-[2.5rem] break-words text-base font-semibold', metric.tone)}>{metric.value}</p>
              <p className="mt-1 line-clamp-2 min-h-[2rem] text-[11px] text-muted-foreground">{metric.note}</p>
            </div>
          ))}
        </div>
      </header>

      <section id="dashboard-work" aria-labelledby="current-work-heading" className="space-y-3">
        <div className="flex items-baseline justify-between gap-3"><h3 id="current-work-heading" className="text-base font-semibold text-foreground">Current work</h3><a href="/swarm-manager" className="text-xs font-medium text-primary hover:underline">View all work <ArrowUpRight aria-hidden="true" className="inline h-3 w-3" /></a></div>
        <div className={cn('grid gap-3', dashboardStatus === 'paused' ? 'lg:grid-cols-1' : 'lg:grid-cols-2')}>
          {dashboardStatus !== 'paused' && <article className="rounded-xl border border-primary/30 bg-primary/5 p-4">
            <div className="flex items-start justify-between gap-3"><div><p className="text-[11px] font-semibold uppercase tracking-[0.14em] text-primary">Operator guidance</p><h4 className="mt-1 font-semibold text-foreground">{statusCopy.label === 'Healthy' ? 'Keep the next handoff moving' : statusCopy.label === 'Paused' ? 'Resolve the pause intentionally' : statusCopy.label}</h4></div><span className={cn('rounded-full border border-current/30 px-2 py-1 text-[11px]', statusCopy.tone)}>{statusCopy.label}</span></div>
            <p className="mt-3 text-sm leading-relaxed text-muted-foreground">{statusCopy.description} {accounting?.terminalReasons.blocked ? 'A blocked owner run is present in the latest accounting read.' : 'Open the work feed for the authoritative task disposition.'}</p>
            <p className="mt-3 text-sm text-foreground"><strong className="text-primary">Next:</strong> {statusCopy.label === 'Paused' ? 'Review retained evidence and resume only when explicitly authorized; then verify the next scheduled heartbeat.' : statusCopy.label === 'Health unknown' || statusCopy.label === 'Loading health' ? 'Wait for an authoritative owner read before making a health decision.' : statusCopy.label === 'Idle' ? 'Wait for the first scheduled owner execution, then review its outcome evidence.' : statusCopy.label === 'Needs attention' ? 'Review retained owner state and its evidence before relying on a prior completion.' : statusCopy.label === 'Waiting for capacity' ? 'The scheduler will retry this retained request on an eligible check after capacity becomes available.' : statusCopy.label === 'Running' ? 'Wait for the active owner execution to reach a terminal state, then review its outcome evidence.' : 'Review the next open work item and its evidence.'}</p>
          </article>}
          <article className="rounded-xl border border-border bg-muted/20 p-4">
            <div className="flex items-start justify-between gap-3"><div><p className="text-[11px] font-semibold uppercase tracking-[0.14em] text-muted-foreground">Coverage</p><h4 className="mt-1 font-semibold text-foreground">Evidence stays honest</h4></div><Activity aria-hidden="true" className="h-5 w-5 text-muted-foreground" /></div>
            <p className="mt-3 text-sm leading-relaxed text-muted-foreground">{accounting ? `${accounting.observedRuns} observed owner run${accounting.observedRuns === 1 ? '' : 's'} · ${accounting.unavailableRuns} unavailable` : accountingError ? 'Accounting read unavailable; see Activity for the exact limitation.' : 'Loading owner run accounting…'}</p>
            <details className="mt-4 border-t border-border pt-3 text-xs text-muted-foreground"><summary className="cursor-pointer select-none">Show evidence and limitations</summary><p className="mt-2">Successful runtime completion still needs outcome acceptance. Partial or unavailable reads remain labeled below in Activity.</p></details>
          </article>
        </div>
      </section>

      <section id="dashboard-people" aria-labelledby="people-heading" className="space-y-3">
        <div className="flex items-baseline justify-between gap-3"><h3 id="people-heading" className="text-base font-semibold text-foreground">People <span className="font-normal text-muted-foreground">({team.members.length})</span></h3><span className="text-xs text-muted-foreground">{team.members.length ? 'Registered members' : 'No members yet'}</span></div>
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {team.members.slice(0, 6).map((member) => <button key={member.agentId} type="button" onClick={() => onNavigateToMember?.(member.agentId)} className="flex min-h-12 items-start gap-3 rounded-xl border border-border bg-muted/20 px-3 py-2 text-left hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"><span aria-hidden="true" className="mt-1 grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-primary/15 text-xs font-semibold text-primary">{initials(member.displayName)}</span><span className="min-w-0 flex-1"><span className="block break-words text-sm font-medium text-foreground">{member.displayName}</span><span className="block break-words text-xs text-muted-foreground">{member.status} · {member.roles.length ? member.roles.map((roleId) => roleNameMap.get(roleId) ?? roleId).join(', ') : 'registered member'}</span></span><span className={cn('mt-1 h-2 w-2 shrink-0 rounded-full', member.status === 'active' ? 'bg-app-success' : 'bg-app-surface-muted')} title={member.status} /></button>)}
          {team.members.length === 0 && <div className="rounded-xl border border-dashed border-border p-4 text-sm text-muted-foreground"><p>No members yet.</p><p className="mt-1">Add a member before expecting schedule or execution coverage.</p></div>}
        </div>
      </section>
      <details className="rounded-2xl border border-border bg-muted/10 p-4">
        <summary className="cursor-pointer list-none font-semibold text-foreground marker:hidden">
          <span className="flex flex-wrap items-center justify-between gap-3">
            <span>Team configuration</span>
            <span className="text-xs font-normal text-muted-foreground">Runtime, coordination, scheduling, and governance</span>
          </span>
        </summary>
        <div className="mt-5 space-y-6">
      <TeamPurposePanel key={team.id} team={team} onUpdate={onUpdate} />
      <TeamEffortsPanel
        team={team}
        leaderEffortRefs={leaderEffortRefs}
        scheduled={heartbeatsLoaded && !heartbeatError ? {
          enabled: team.enabled && heartbeatConfigs.some(config => config.enabled),
          summary: !team.enabled ? 'Team scheduling disabled' : heartbeatConfigs.length
            ? heartbeatConfigs.map(config => `${config.agentId}: ${config.enabled ? config.lifecycleState || 'schedule enabled' : 'disabled'}`).join('; ')
            : 'No member heartbeats configured',
        } : undefined}
      />

      <section data-testid={selectors.teamEditor.runtimeMode}>
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Runtime</h3>
        <div className="space-y-3">
          <div className="flex gap-2">
            {(['multi-process', 'single-process'] as const).map((mode) => {
              const selected = team.runtime.mode === mode
              const disabled = mode === 'single-process' && team.members.length === 0
              return (
                <button
                  key={mode}
                  type="button"
                  disabled={disabled}
                  onClick={() => handleRuntimeModeChange(mode)}
                  className={cn(
                    'flex-1 px-3 py-2 text-xs font-medium rounded-lg border transition-colors',
                    selected
                      ? 'bg-primary/15 border-primary/40 text-primary'
                      : 'bg-muted border-border text-muted-foreground hover:text-foreground hover:border-foreground/20',
                    disabled && 'cursor-not-allowed opacity-50',
                  )}
                >
                  <Cpu className="h-3.5 w-3.5 mx-auto mb-1" />
                  {mode === 'multi-process' ? 'Multi-Process' : 'Single-Process'}
                </button>
              )
            })}
          </div>
          <p className="text-xs text-muted-foreground">{runtimeSummary}</p>
          {team.runtime.mode === 'single-process' && team.members.length === 0 && (
            <p className="text-xs text-app-warning">Add at least one member before enabling single-process runtime.</p>
          )}
        </div>
      </section>

      <section data-testid={selectors.teamEditor.coordinationPattern}>
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Coordination</h3>
        <div className="space-y-3">
          <div className="flex gap-2">
            {(['independent', 'peer', 'leader-led'] as const).map((pattern) => {
              const selected = team.coordination.pattern === pattern
              const disabled =
                (pattern === 'leader-led' && team.members.length === 0) ||
                (team.runtime.mode === 'single-process' && pattern !== 'leader-led')
              return (
                <button
                  key={pattern}
                  type="button"
                  disabled={disabled}
                  onClick={() => handleCoordinationPatternChange(pattern)}
                  className={cn(
                    'flex-1 px-3 py-2 text-xs font-medium rounded-lg border transition-colors',
                    selected
                      ? 'bg-primary/15 border-primary/40 text-primary'
                      : 'bg-muted border-border text-muted-foreground hover:text-foreground hover:border-foreground/20',
                    disabled && 'cursor-not-allowed opacity-50',
                  )}
                >
                  {pattern === 'leader-led' ? 'Leader-Led' : pattern === 'peer' ? 'Peer' : 'Independent'}
                </button>
              )
            })}
          </div>
          <p className="text-xs text-muted-foreground">{coordinationSummary}</p>

          <div className="grid gap-3 md:grid-cols-2">
            {team.coordination.pattern === 'leader-led' && (
              <label className="space-y-1 text-xs text-muted-foreground">
                <span className="font-medium text-foreground">Lead Agent</span>
                <select
                  aria-label="Lead Agent"
                  value={team.coordination.leadAgentId ?? ''}
                  onChange={(event) => handleLeadAgentChange(event.target.value)}
                  className="w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground"
                >
                  <option value="" disabled>
                    Select lead
                  </option>
                  {team.members.map((member) => (
                    <option key={member.agentId} value={member.agentId}>
                      {member.displayName}
                    </option>
                  ))}
                </select>
              </label>
            )}

            <label className="space-y-1 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Reporting Mode</span>
              <select
                aria-label="Reporting Mode"
                value={team.coordination.reportingMode}
                onChange={(event) => handleReportingModeChange(event.target.value as ReportingMode)}
                disabled={team.coordination.pattern === 'independent'}
                className="w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground disabled:cursor-not-allowed disabled:opacity-50"
              >
                {(['none', 'org-chart', 'leader'] as const).map((mode) => (
                  <option
                    key={mode}
                    value={mode}
                    disabled={
                      (team.coordination.pattern === 'independent' && mode !== 'none') ||
                      (team.coordination.pattern === 'peer' && mode === 'leader') ||
                      (team.coordination.pattern !== 'leader-led' && mode === 'leader')
                    }
                  >
                    {mode}
                  </option>
                ))}
              </select>
            </label>

            <label className="space-y-1 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">Messaging Mode</span>
              <select
                aria-label="Messaging Mode"
                value={team.coordination.messagingMode}
                onChange={(event) => handleMessagingModeChange(event.target.value as MessagingMode)}
                className="w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground"
              >
                {(['disabled', 'async-inbox', 'in-session'] as const).map((mode) => (
                  <option
                    key={mode}
                    value={mode}
                    disabled={
                      (mode === 'in-session' && team.runtime.mode !== 'single-process') ||
                      (team.runtime.mode === 'single-process' && mode !== 'in-session')
                    }
                  >
                    {mode}
                  </option>
                ))}
              </select>
            </label>
          </div>

          <div className="grid gap-2 md:grid-cols-2">
            {(
              [
                ['showOrgContext', 'Show org context'],
                ['injectInbox', 'Inject inbox into prompt'],
                ['allowPeerTriggers', 'Allow peer triggers'],
                ['showTaskBoardGuidance', 'Show task board guidance'],
                ['showKnowledgeLogGuidance', 'Show knowledge log guidance'],
                ['requireHandoff', 'Require handoff'],
              ] as const
            ).map(([key, label]) => {
              const disabled =
                (key === 'injectInbox' && team.coordination.messagingMode !== 'async-inbox') ||
                (key === 'allowPeerTriggers' && team.runtime.mode !== 'multi-process')
              return (
                <label key={key} className={cn('flex items-center gap-2 text-xs', disabled && 'opacity-50')}>
                  <input
                    type="checkbox"
                    checked={team.coordination.capabilities[key]}
                    disabled={disabled}
                    onChange={(event) => handleCapabilityToggle(key, event.target.checked)}
                    className="h-4 w-4 rounded border-border"
                  />
                  <span>{label}</span>
                </label>
              )
            })}
          </div>
        </div>
      </section>

      <section data-testid={selectors.teamEditor.executionPolicy}>
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Execution</h3>
        <div className="space-y-3">
          <div className="flex gap-2">
            {(['serialized', 'bounded-parallel'] as const).map((policy) => {
              const selected = team.execution.queuePolicy === policy
              const disabled = team.runtime.mode === 'single-process'
              return (
                <button
                  key={policy}
                  type="button"
                  disabled={disabled}
                  onClick={() => handleQueuePolicyChange(policy)}
                  className={cn(
                    'flex-1 px-3 py-2 text-xs font-medium rounded-lg border transition-colors',
                    selected
                      ? 'bg-primary/15 border-primary/40 text-primary'
                      : 'bg-muted border-border text-muted-foreground hover:text-foreground hover:border-foreground/20',
                    disabled && 'cursor-not-allowed opacity-50',
                  )}
                >
                  {policy === 'serialized' ? 'Serialized' : 'Bounded Parallel'}
                </button>
              )
            })}
          </div>
          <p className="text-xs text-muted-foreground">{executionSummary}</p>

          <label className="space-y-1 text-xs text-muted-foreground">
            <span className="font-medium text-foreground">Max Concurrent Runs</span>
            <input
              aria-label="Max Concurrent Runs"
              type="number"
              min={team.execution.queuePolicy === 'serialized' ? 1 : 2}
              value={team.execution.maxConcurrentRuns}
              disabled={team.execution.queuePolicy !== 'bounded-parallel' || team.runtime.mode === 'single-process'}
              onChange={(event) => handleMaxConcurrentRunsChange(event.target.value)}
              className="w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground disabled:cursor-not-allowed disabled:opacity-50"
            />
          </label>
        </div>
      </section>

      <section className="rounded-lg border border-border bg-muted/20 p-4">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">Swarm Manager work</h3>
            <p className="mt-1 text-sm text-foreground">Team requests and operator dispositions live in the unified work feed.</p>
            <p className="mt-1 text-xs text-muted-foreground">
              {openWorkCount === null ? 'Open work count unavailable.' : `${openWorkCount} open work item${openWorkCount === 1 ? '' : 's'}.`}{' '}
              Open the feed to review this team&apos;s filed work and its current disposition.
            </p>
          </div>
          <a
            href="/swarm-manager"
            target="_blank"
            rel="noreferrer"
            className="inline-flex shrink-0 items-center gap-1 rounded-md border border-border px-3 py-2 text-xs font-medium text-primary hover:bg-primary/10"
          >
            Open work feed <ExternalLink className="h-3 w-3" />
          </a>
        </div>
      </section>

        </div>
      </details>

      {/* ================================================================ */}
      {/* Section 2: "When" - Schedule                                     */}
      {/* ================================================================ */}
      <section id="dashboard-schedule">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Schedule</h3>

        {/* Team-off warning */}
        {!team.enabled ? (
          <div className="flex items-start gap-3 p-3 bg-app-warning/10 border border-app-warning/30 rounded-lg">
            <Clock className="h-4 w-4 text-app-warning mt-0.5 flex-shrink-0" />
            <div>
                <p className="text-sm text-app-warning font-medium">Scheduling is paused</p>
              <p className="text-xs text-muted-foreground mt-0.5">
                No new heartbeats will run
                {enabledHeartbeatCount > 0 ? ` (${enabledHeartbeatCount} configured)` : ''} while the team is paused.
              </p>
            </div>
          </div>
        ) : isLoadingHeartbeats ? (
          <p className="text-sm text-muted-foreground">Loading heartbeat schedule...</p>
        ) : heartbeatError ? (
          <p className="text-sm text-destructive">{heartbeatError}</p>
        ) : upcoming24h.length === 0 ? (
          <div className="flex items-start gap-3 p-3 bg-muted rounded-lg">
            <Clock className="h-4 w-4 text-muted-foreground mt-0.5 flex-shrink-0" />
            <div>
              <p className="text-sm text-muted-foreground">No upcoming heartbeats in the next 24 hours.</p>
              <p className="text-xs text-muted-foreground/70 mt-0.5">
                Enable heartbeats on team members to populate this list.
              </p>
            </div>
          </div>
        ) : (
          <div className="space-y-2">
            {/* "Next up" callout - first entry */}
            {upcoming24h[0] && (
              <button
                type="button"
                onClick={() => onNavigateToMemberHeartbeat?.(upcoming24h[0]?.config.agentId ?? '')}
                className={cn(
                  'w-full flex min-h-11 items-center gap-3 p-3 bg-primary/5 border border-primary/20 rounded-lg text-left',
                  onNavigateToMemberHeartbeat && 'cursor-pointer hover:bg-primary/10 transition-colors',
                )}
              >
                <AgentColorBadge
                  appearance={agentsById.get(upcoming24h[0].config.agentId)?.appearance}
                  size="sm"
                />
                <div className="min-w-0 flex-1">
                  <p className="break-words text-sm font-medium text-foreground">
                    {upcoming24h[0].memberName}
                  </p>
                  <p className="break-words text-xs text-muted-foreground">
                    {formatScheduleSummary(upcoming24h[0].config.schedule)}
                  </p>
                </div>
                <div className="text-right flex-shrink-0">
                  <p className="text-sm font-medium text-primary">
                    {formatRelativeTime(upcoming24h[0].nextRun)}
                  </p>
                </div>
              </button>
            )}

            {/* Remaining schedule entries */}
            {upcoming24h.length > 1 && (
              <ul className="space-y-1">
                {upcoming24h.slice(1).map((entry) => (
                  <li key={`${entry.config.agentId}-${entry.nextRun.toISOString()}`}>
                    <button
                      type="button"
                      onClick={() => onNavigateToMemberHeartbeat?.(entry.config.agentId)}
                      className={cn(
                        'w-full flex min-h-11 items-center gap-2.5 px-3 py-2 bg-muted rounded-lg text-left',
                        onNavigateToMemberHeartbeat && 'cursor-pointer hover:bg-muted/70 transition-colors',
                      )}
                    >
                      <AgentColorBadge
                        appearance={agentsById.get(entry.config.agentId)?.appearance}
                        size="xs"
                      />
                      <span className="min-w-0 flex-1 break-words text-sm text-foreground">
                        {entry.memberName}
                      </span>
                      <span className="max-w-[140px] break-words text-xs text-muted-foreground">
                        {formatScheduleSummary(entry.config.schedule)}
                      </span>
                      <span className="text-xs text-muted-foreground flex-shrink-0">
                        {formatRelativeTime(entry.nextRun)}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </section>

      {/* ================================================================ */}
      {/* Section 3: "What happened" - Activity Feed                       */}
      {/* ================================================================ */}
      <section id="dashboard-activity">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Activity</h3>

        <div aria-label="Owner run accounting" className="mb-4 space-y-2 text-sm">
          {!accounting && <p role="status" className="text-muted-foreground">{accountingError ?? 'Loading owner run accounting…'}</p>}
          {accounting && <>
            <p>{accounting.knownRuns} known owner run ID{accounting.knownRuns === 1 ? '' : 's'} from PM declarations in 24h</p>
            <p className="text-muted-foreground">
              {accounting.observedRuns} observed · {accounting.unavailableRuns} unavailable · {accounting.unqueriedRuns} not queried
            </p>
            <p>{accounting.observedExecutions} distinct observed execution{accounting.observedExecutions === 1 ? '' : 's'} · {accounting.duplicateExecutions} resumed/imported duplicate{accounting.duplicateExecutions === 1 ? '' : 's'} excluded</p>
            <p>Runtime: {Object.entries(accounting.runtimeStates).map(([state, count]) => `${state}: ${count}`).join(' · ') || 'unknown'}</p>
            <p>Actual models: {Object.entries(accounting.actualModels).map(([model, count]) => `${model}: ${count}`).join(' · ') || 'unknown'} · {accounting.unknownModelExecutions} unknown</p>
            {Object.keys(accounting.terminalReasons).length > 0 && <p>Terminal reasons: {Object.entries(accounting.terminalReasons).map(([reason, count]) => `${reason}: ${count}`).join(' · ')}</p>}
            <p>Token usage: {accounting.usage.tokens == null ? 'unknown' : accounting.usage.tokens.toLocaleString()} · Actual charge: {accounting.usage.costUSD == null ? 'unknown' : `$${accounting.usage.costUSD.toFixed(2)}`}</p>
            <p className="text-muted-foreground">Usage coverage: {accounting.usage.qualifiedRuns}/{accounting.observedRuns} owner runs qualified; {accounting.usage.reportedTokenRuns} report tokens, {accounting.usage.reportedCostRuns} report cost estimates.</p>
            <p className="text-muted-foreground">{accounting.coverage.partial ? 'Partial history coverage; these are known runs, not a complete team total.' : 'Complete declared history coverage.'} Runtime completion does not establish outcome acceptance.</p>
            <details className="text-xs text-muted-foreground">
              <summary>Coverage and owner evidence</summary>
              <p>Observed <time dateTime={accounting.observedAt}>{formatDate(accounting.observedAt)}</time>; {accounting.coverage.declarationsRead}/{accounting.coverage.declarationLimit} declaration rows read; at most {accounting.coverage.ownerReadLimit} owner reads.</p>
              {accounting.coverage.invalidTimestamps > 0 && <p>{accounting.coverage.invalidTimestamps} declarations excluded because their window timestamp is unavailable.</p>}
              {accounting.coverage.limitations.map((reason) => <p key={reason}>{reason}</p>)}
              <ul>{accounting.runs.map((run) => <li key={run.runId}>
                <a className="text-primary underline" href={runDetailPath(run.runId)}>{run.runId}</a> · {run.agentIds.join(', ')} · {run.availability}
              </li>)}</ul>
            </details>
          </>}
        </div>

        {/* Summary stats bar */}
        {!isLoadingLogs && !logsError && <div className="flex gap-4 mb-3 text-sm">
          <span className="text-muted-foreground">
            {hasMoreLogs ? 'At least ' : ''}{summaryStats.localLogCount24h} local log{summaryStats.localLogCount24h !== 1 ? 's' : ''} in 24h
          </span>
        </div>}
        <p className="text-xs text-muted-foreground mb-3">
          Run totals and success rate are unavailable from local logs.{' '}
          <a className="text-primary underline" href="/embedded/agent-manager/">Agent Manager run history</a>
        </p>

        {/* Member filter */}
        {team.members.length > 1 && (
          <div className="relative mb-3">
            <select
              value={memberFilter}
              onChange={(e) => setMemberFilter(e.target.value)}
              className="w-full appearance-none px-3 py-1.5 pr-8 text-sm bg-muted border border-border rounded-lg text-foreground focus:outline-none focus:ring-2 focus:ring-primary"
            >
              <option value="">All members</option>
              {team.members.map((member) => (
                <option key={member.agentId} value={member.agentId}>
                  {member.displayName}
                </option>
              ))}
            </select>
            <ChevronDown className="absolute right-2.5 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground pointer-events-none" />
          </div>
        )}

        {/* Activity entries */}
        {logsError && <p className="text-sm text-muted-foreground" role="status">{logsError}</p>}
        {teamLogs.length === 0 && !isLoadingLogs && !logsError ? (
          <div className="flex items-start gap-3 p-3 bg-muted rounded-lg">
            <Clock className="h-4 w-4 text-muted-foreground mt-0.5 flex-shrink-0" />
            <p className="text-sm text-muted-foreground">No local logs.</p>
          </div>
        ) : (
          <ul className="space-y-1.5">
            {teamLogs.map((entry, idx) => {
              const entryDate = new Date(entry.timestamp)
              const statusNormalized = (entry.status ?? '').toLowerCase()
              return (
                <li
                  key={`${entry.agentId}-${entry.filename}-${idx}`}
                  className="flex items-center gap-2.5 px-3 py-2 bg-muted rounded-lg"
                >
                  <span
                    className={cn(
                      'inline-block h-2 w-2 rounded-full flex-shrink-0',
                      statusNormalized === 'completed' && 'bg-app-success',
                      statusNormalized === 'failed' && 'bg-app-danger',
                      statusNormalized === 'cancelled' && 'bg-app-surface-muted',
                      statusNormalized === 'running' && 'bg-app-warning animate-pulse',
                      !['completed', 'failed', 'cancelled', 'running'].includes(statusNormalized) && 'bg-app-surface-muted',
                    )}
                  />
                  <span className="min-w-0 flex-1 break-words text-sm text-foreground">
                    {resolveMemberName(entry.agentId)}
                  </span>
                  <span className="text-xs text-muted-foreground flex-shrink-0">
                    {!Number.isNaN(entryDate.getTime()) ? formatRelativePastTime(entryDate) : ''}
                  </span>
                  {entry.status && (
                    <span className="text-xs text-muted-foreground capitalize flex-shrink-0">
                      {entry.status}
                    </span>
                  )}
                  <button
                    type="button"
                    className="p-1 rounded hover:bg-background text-muted-foreground hover:text-foreground transition-colors flex-shrink-0"
                    title="Open run view"
                    onClick={() => {
                      const stem = entry.filename.replace(/\.[^.]+$/, '')
                      if (stem) {
                        navigate(runDetailPath(stem))
                      }
                    }}
                  >
                    <ExternalLink className="h-3 w-3" />
                  </button>
                </li>
              )
            })}
          </ul>
        )}

        {isLoadingLogs && (
          <p className="text-sm text-muted-foreground mt-2">Loading...</p>
        )}

        {hasMoreLogs && !isLoadingLogs && (
          <button
            type="button"
            onClick={handleLoadMore}
            className="mt-2 w-full py-1.5 text-xs font-medium text-primary hover:text-primary/80 transition-colors"
          >
            Load more
          </button>
        )}
      </section>

      {/* ================================================================ */}
      {/* Compact Footer                                                   */}
      {/* ================================================================ */}
      <footer className="text-xs text-muted-foreground pt-2 border-t border-border">
        <span className="font-mono">{team.id}</span>
        {' \u00B7 '}
        Created {formatDate(team.createdAt)}
        {' \u00B7 '}
        Updated {formatDate(team.updatedAt)}
      </footer>
    </div>
  )
}
