import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  Bell,
  BookOpen,
  ChevronRight,
  Compass,
  Footprints,
  Heart,
  ListChecks,
  Map as MapIcon,
  Maximize2,
  MessagesSquare,
  Minus,
  Pause,
  Play,
  Plus,
  PlusCircle,
  RotateCcw,
  RotateCw,
  Search,
  Shield,
  Sparkles,
  User,
  Users,
  Wand2,
} from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldPreferences } from '@/world/data/config'
import { useWorldRoster } from '@/world/data/roster'
import { sampleRoster, sampleStates } from '@/world/data/sample'
import { chatDestinations } from '@/world/data/chatDestinations'
import { groupRosterByTeam, readStoredSeats, seatRoster, writeStoredSeats } from '@/world/hud/islands/seats'
import { landscape, landscapes, type LandscapeId } from '@/world/hud/islands/landscape'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import { PortraitCovered } from '@/components/chat/motion/portraitMotion'
import { formatDuration } from '@/world/hud/format'
import { actorLabel } from '@/world/hud/observedWork'
import { listRunningAgents } from '@/services/heartbeatService'
import { runDetailPath } from '@/app/routes/route-paths'
import { Archipelago, type ArchipelagoHandle } from '../world/Archipelago'
import { CustomizeDialog, type CustomizeTab } from '../world/CustomizeDialog'
import { SupportDialog } from '../world/SupportDialog'
import { AskDialog } from '../world/AskDialog'
import { MiniGameDialog } from '../world/MiniGameDialog'
import { useWorldCustomization } from '../world/customization'
import { useSupport } from '@/components/account/useSupport'
import { usePrefersReducedMotion } from '../world/useReducedMotion'
import { worldPaused, keyboardHints } from '../world/playPreferences'
import { useResolvedTheme } from '@/hooks/use-theme'
import { matchAskActor, useWorldVitality, type WorldAsk } from '../world/vitality'
import { addPersonalTask } from '@/world/data/personalTasks'
import type { WorldActor } from '../world/types'
import { useWorldThemeController, type WorldTheme } from '../worldTheme'
import '../world/world.css'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { useAttentionRequests } from '@/world/hud/Attention'

const Attention = lazy(() => import('@/world/hud/Attention'))

type Filter = 'all' | 'working' | 'available'
type WorldDialog = 'customize' | 'support' | 'attention' | null

function themeFor(world: LandscapeId): WorldTheme {
  return world === 'orbit' ? 'orbit' : world === 'honeywood' ? 'honeywood' : 'meadow'
}

function worldName(world: LandscapeId) {
  return landscapes.find(item => item.id === world)?.name ?? 'Meadow Isles'
}

function WorldSkeleton() {
  return (
    <div className="pm-world-skeleton" role="status" aria-live="polite">
      <div className="pm-world-skeleton-roster" aria-hidden="true">
        <span className="pm-skeleton-line" style={{ width: '45%' }} />
        <span className="pm-skeleton-pill" />
        <span className="pm-skeleton-block" />
        <span className="pm-skeleton-block" />
        <span className="pm-skeleton-block" />
      </div>
      <div className="pm-world-skeleton-stage" aria-hidden="true">
        <span className="pm-skeleton-island" />
        <span className="pm-skeleton-island pm-skeleton-island-alt" />
        <span className="pm-skeleton-bridge" />
      </div>
      <span className="sr-only">Loading your islands and agents…</span>
    </div>
  )
}

export default function WorldPage() {
  const { profile, error } = useLocalProfile()
  const navigate = useNavigate()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const { customization, update: updateCustomization } = useWorldCustomization()
  const world = landscape.useChoice()
  const preferences = useWorldPreferences(undefined, Boolean(profile))
  const reduced = usePrefersReducedMotion()
  const pausedChoice = worldPaused.useChoice()
  const paused = pausedChoice === 'true'
  const hints = keyboardHints.useChoice() === 'true'
  const resolvedTheme = useResolvedTheme()
  const gentle = !preferences.preferences.ambientLife
  const archRef = useRef<ArchipelagoHandle>(null)
  const { setPreview: setThemePreview } = useWorldThemeController()
  const [previewWorld, setPreviewWorld] = useState<LandscapeId | null>(null)
  const [dialog, setDialog] = useState<WorldDialog>(null)
  const [activeAsk, setActiveAsk] = useState<WorldAsk | null>(null)
  const [miniGame, setMiniGame] = useState<WorldTheme | null>(null)
  const [customizeTab, setCustomizeTab] = useState<CustomizeTab>('worlds')
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [teamFilter, setTeamFilter] = useState('')
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [taskNotice, setTaskNotice] = useState('')
  const [placesOpen, setPlacesOpen] = useState(false)
  const [rosterOpen, setRosterOpen] = useState(false)
  const [walkMode, setWalkMode] = useState(false)
  const [previousSeats, saveSeats] = useState<readonly (string | null)[]>([])
  const [samplePreviousSeats, saveSampleSeats] = useState<readonly (string | null)[]>([])
  const loadedSeatScope = useRef('')
  const [seatScope, setSeatScope] = useState('')
  const [params, setParams] = useSearchParams()
  const sample = params.get('sample') === '1'

  useEffect(() => {
    const openDialog = params.get('customize') === '1' ? 'customize' : params.get('support') === '1' ? 'support' : null
    const focusParam = params.get('focus')
    const next = new URLSearchParams(params)
    let changed = false
    if (openDialog) {
      setCustomizeTab('worlds')
      setDialog(openDialog)
      next.delete('customize')
      next.delete('support')
      changed = true
    }
    if (focusParam) {
      setFocusedId(focusParam)
      next.delete('focus')
      changed = true
    }
    if (changed) setParams(next, { replace: true })
    // Consume deep links once and keep the address clean.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const changePreview = useCallback((next: LandscapeId | null) => {
    setPreviewWorld(next)
    setThemePreview(next ? themeFor(next) : null)
  }, [setThemePreview])

  useEffect(() => () => setThemePreview(null), [setThemePreview])
  useEffect(() => { setTaskNotice('') }, [focusedId])

  const sourceAgents = sample ? sampleRoster.agents : roster.agents
  const sourceTeams = sample ? sampleRoster.teams : roster.teams
  const activePreviousSeats = sample ? samplePreviousSeats : previousSeats
  const activeSaveSeats = sample ? saveSampleSeats : saveSeats
  const seats = useMemo(() => {
    const teamByAgent = new Map<string, string>()
    for (const team of sourceTeams) {
      for (const id of team.memberIds) {
        if (!teamByAgent.has(id)) teamByAgent.set(id, team.id)
      }
    }
    const ordered = groupRosterByTeam(sourceAgents, sourceTeams)
    return seatRoster(activePreviousSeats, ordered, id => teamByAgent.get(id))
  }, [activePreviousSeats, sourceAgents, sourceTeams])
  if (seats !== activePreviousSeats) activeSaveSeats(seats)

  useEffect(() => {
    if (!profile || loadedSeatScope.current === profile.scope) return
    loadedSeatScope.current = profile.scope
    saveSeats(readStoredSeats(profile.storage))
    setSeatScope(profile.scope)
  }, [profile])

  useEffect(() => {
    if (!profile || sample || seatScope !== profile.scope) return
    writeStoredSeats(profile.storage, seats)
  }, [profile, sample, seatScope, seats])

  const running = useQuery({
    queryKey: ['world', 'running', profile?.scope],
    queryFn: listRunningAgents,
    enabled: Boolean(profile && !sample),
    staleTime: 4000,
    refetchInterval: 5000,
    refetchOnWindowFocus: false,
    retry: false,
  })

  const { hub: attentionHub, requests: attention } = useAttentionRequests()

  const actors = useMemo<WorldActor[]>(() => sourceAgents.map(agent => {
    const team = sourceTeams.find(item => item.memberIds.includes(agent.id))
    const sampleState = sample ? sampleStates[agent.id] : undefined
    const entries = sample ? [] : running.data?.agents.filter(entry =>
      entry.agentId === agent.id && (!team || entry.teamId === team.id)) ?? []
    const entry = entries.find(item => !item.state) ?? entries[0]
    return {
      id: agent.id,
      name: agent.name,
      teamId: team?.id,
      teamName: team?.name,
      colors: agent.colors,
      skillCount: agent.skillCount,
      memberType: agent.memberType,
      state: sampleState?.state ?? (entry ? (entry.state ? 'idle' : 'working') : 'idle'),
      ownerState: sampleState?.ownerState || entry?.state || undefined,
      runId: entry && !entry.state ? entry.runId : undefined,
      stateSince: entry?.startedAt && Number.isFinite(Date.parse(entry.startedAt)) ? Date.parse(entry.startedAt) / 1000 : undefined,
    }
  }), [sourceAgents, sourceTeams, sample, running.data])

  const term = search.trim().toLowerCase()
  const filtered = useMemo(() => actors.filter(actor => {
    if (teamFilter && actor.teamId !== teamFilter) return false
    const working = actor.state === 'working' || Boolean(actor.ownerState) || Boolean(actor.runId)
    if (filter === 'working' && !working) return false
    if (filter === 'available' && working) return false
    if (term && ![actor.name, actor.teamName ?? '', actor.id].some(value => value.toLowerCase().includes(term))) return false
    return true
  }), [actors, term, filter, teamFilter])

  const hasFilter = Boolean(term) || filter !== 'all' || Boolean(teamFilter)
  const visibleIds = useMemo(() => hasFilter ? new Set(filtered.map(actor => actor.id)) : null, [hasFilter, filtered])
  const focusedActor = focusedId ? actors.find(actor => actor.id === focusedId) : undefined
  const workingCount = actors.filter(actor => actor.state === 'working' || Boolean(actor.ownerState) || Boolean(actor.runId)).length
  const availableCount = actors.length - workingCount
  const islandCount = Math.max(1, Math.ceil(seats.length / 5))
  const shownWorld = previewWorld ?? world
  const shownTheme = themeFor(shownWorld)
  const { supporter, signInUrl, check: checkSupport } = useSupport()
  const pendingAttention = sample ? 0 : attention.data?.totalAwaiting ?? 0

  const askList = useMemo<WorldAsk[] | undefined>(() => {
    if (sample) return []
    if (!attention.data) return undefined
    return attention.data.asks.map(ask => ({
      id: ask.id,
      sender: ask.sender,
      question: ask.question,
      title: ask.title,
      bigPicture: ask.bigPicture,
      source: ask.source,
      state: ask.state,
    }))
  }, [attention.data, sample])

  const vitality = useWorldVitality({
    asks: askList ?? [],
    world: shownTheme,
    actors,
  })
  const matchedAskActor = useMemo(
    () => (activeAsk ? matchAskActor(activeAsk, actors) : undefined),
    [activeAsk, actors],
  )

  const handleAsk = useCallback((ask: WorldAsk) => setActiveAsk(ask), [])
  const openAttention = useCallback(() => {
    setActiveAsk(null)
    setDialog('attention')
  }, [])
  const handleOverflow = useCallback(() => setDialog('attention'), [])

  const openChat = (actor: WorldActor) => {
    if (sample) return
    const destinations = chatDestinations(roster)
    const destination = [...destinations.values()].find(item =>
      item.member.id === actor.id && (!actor.teamId || item.member.teamId === actor.teamId))
    if (!destination) return
    const key = [...destinations.entries()].find(([, item]) => item === destination)?.[0]
    if (key) navigate(`/chats?c=${encodeURIComponent(key)}`)
  }

  const togglePaused = () => worldPaused.set(paused ? 'false' : 'true')
  const reselectFromRoster = (actor: WorldActor, active: boolean) => {
    setRosterOpen(false)
    if (walkMode) setWalkMode(false)
    if (active) {
      setFocusedId(null)
      return
    }
    setFocusedId(actor.id)
    archRef.current?.greet(actor.id)
  }
  const effectsPaused = paused || Boolean(dialog) || Boolean(activeAsk) || Boolean(miniGame)

  const topBar = (
    <div className="pm-world-topbar">
      <div className="pm-world-heading">
        <button type="button" className="pm-world-title" onClick={() => { setCustomizeTab('worlds'); setDialog('customize') }}>
          <span className="pm-world-title-icon" aria-hidden="true"><Sparkles size={20} /></span>
          <span>
            <strong>{worldName(shownWorld)}</strong>
            <small>{workingCount} working · {availableCount} available</small>
          </span>
          <ChevronRight size={16} aria-hidden="true" />
        </button>
      </div>
      <div className="pm-world-top-actions">
        {sample ? (
          <span className="pm-world-attention-pill pm-world-sample-pill">
            <span className="pm-world-attention-icon" aria-hidden="true"><Sparkles size={18} /></span>
            <span>
              <strong>Sample world</strong>
              <small>{actors.length} simulated agents</small>
            </span>
          </span>
        ) : (
          <button type="button" className="pm-world-attention-pill" onClick={() => setDialog('attention')}
            aria-label={attention.isError ? 'Attention unavailable · open requests' : pendingAttention ? `Attention · ${pendingAttention} waiting` : 'Attention'}>
            <span className="pm-world-attention-icon" aria-hidden="true"><Bell size={18} /></span>
            <span>
              <strong>{attention.isError ? 'Attention offline' : `Attention · ${pendingAttention}`}</strong>
              <small>{attention.isError ? 'Open to retry' : pendingAttention ? 'Review requests' : 'All clear'}</small>
            </span>
            <ChevronRight size={15} aria-hidden="true" />
          </button>
        )}
        <button type="button" className="pm-world-mobile-agents" aria-expanded={rosterOpen}
          onClick={() => setRosterOpen(open => !open)}>
          <User size={17} aria-hidden="true" />Agents
        </button>
        <button type="button" className="pm-world-customize-button" onClick={() => { setCustomizeTab('worlds'); setDialog('customize') }}>
          <Wand2 size={17} aria-hidden="true" />Customize
        </button>
      </div>
    </div>
  )

  return (
    <PageFrame active="world" className="pm-world-page">
      <PortraitCovered.Provider value={Boolean(dialog) || Boolean(activeAsk) || Boolean(miniGame)}>
      <div className="pm-world-page-inner">
        {error && !profile ? (
          <div className="pm-world-message" role="alert">
            <strong>Couldn’t check local access</strong>
            <p>Reload the page to check again. Your agents and local profile are unchanged.</p>
          </div>
        ) : !profile || (!roster.ready && !actors.length) ? (
          <WorldSkeleton />
        ) : (
          <>
            <aside className="pm-world-roster" aria-label="My agents" data-open={rosterOpen || undefined}>
              <header className="pm-world-roster-head">
                <div>
                  <h2>My agents <span>{hasFilter ? `${filtered.length}/${actors.length}` : actors.length}</span></h2>
                </div>
                <Link className="pm-world-add-agent" to="/connect" aria-label="Add or connect an agent" title="Add agent">
                  <PlusCircle size={22} />
                </Link>
              </header>
              <label className="pm-world-roster-search">
                <Search size={17} aria-hidden="true" />
                <input type="search" aria-label="Find an agent" placeholder="Find an agent or skill"
                  value={search} onChange={event => setSearch(event.target.value)} />
              </label>
              <div className="pm-world-filter-tabs" role="tablist" aria-label="Filter agents">
                {(['all', 'working', 'available'] as const).map(item => (
                  <button key={item} type="button" role="tab" aria-selected={filter === item}
                    onClick={() => setFilter(item)}>
                    {item === 'all' ? 'All' : item === 'working' ? 'Working' : 'Available'}
                  </button>
                ))}
              </div>
              {sourceTeams.length > 1 && (
                <label className="pm-world-team-filter">
                  <span>Team</span>
                  <select value={teamFilter} onChange={event => setTeamFilter(event.target.value)} aria-label="Filter by team">
                    <option value="">All teams</option>
                    {sourceTeams.map(team => <option key={team.id} value={team.id}>{team.name}</option>)}
                  </select>
                </label>
              )}
              <ul className="pm-world-roster-list">
                {filtered.map(actor => {
                  const active = actor.id === focusedId
                  const seatIndex = seats.indexOf(actor.id)
                  const island = seatIndex >= 0 ? Math.floor(seatIndex / 5) + 1 : null
                  return (
                    <li key={actor.id}>
                      <button type="button" className="pm-world-roster-row" aria-pressed={active}
                        onClick={() => reselectFromRoster(actor, active)}>
                        <span className="pm-world-roster-portrait"><PortraitIcon agentId={actor.id} /></span>
                        <span className="pm-world-roster-copy">
                          <strong>{actor.name}</strong>
                          <small>{actor.teamName || (actor.memberType === 'contractor' ? 'Active run' : 'Independent agent')}</small>
                          <span className="pm-world-roster-state" data-state={actor.ownerState ? 'held' : actor.state}>
                            <i />{actorLabel(actor)}
                            {!actor.ownerState && actor.stateSince !== undefined && (
                              <> · {formatDuration(Math.max(0, Date.now() / 1000 - actor.stateSince))}</>
                            )}
                          </span>
                        </span>
                        {islandCount > 1 && island !== null && <span className="pm-world-roster-island">#{island}</span>}
                        <ChevronRight size={16} aria-hidden="true" />
                      </button>
                    </li>
                  )
                })}
                {filtered.length === 0 && (
                  <li className="pm-world-roster-empty">
                    <strong>{actors.length === 0 ? 'No agents yet' : 'No agents match'}</strong>
                    <p>{actors.length === 0
                      ? 'Connect a folder or create an agent to bring someone into your world.'
                      : 'Try another name or clear a filter.'}</p>
                  </li>
                )}
              </ul>
              <footer className="pm-world-roster-footer">
                <Link to="/connect">
                  <Compass size={18} aria-hidden="true" />
                  <span>
                    <strong>{islandCount > 1 ? 'Neighborhoods' : 'Find agents'}</strong>
                    <small>{islandCount > 1 ? `${islandCount} islands · ${actors.length} agents` : 'Connect folders or create an agent'}</small>
                  </span>
                  <ChevronRight size={16} aria-hidden="true" />
                </Link>
              </footer>
            </aside>

            <div className="pm-world-stage-wrap" data-walk={walkMode || undefined}>
              {topBar}
              {sample && (
                <div className="pm-world-preview-banner pm-world-sample-banner" role="status">
                  <span>Sample world · simulated agents and activity. Nothing leaves this browser.</span>
                  <button type="button" className="pm-worlds-button" onClick={() => {
                    const next = new URLSearchParams(params)
                    next.delete('sample')
                    setParams(next, { replace: true })
                    setFocusedId(null)
                    setWalkMode(false)
                  }}>
                    Exit sample
                  </button>
                </div>
              )}
              {previewWorld && previewWorld !== world && !sample && (
                <div className="pm-world-preview-banner" role="status">
                  <span>Previewing {worldName(previewWorld)} · your saved world is {worldName(world)}.</span>
                  <button type="button" className="pm-worlds-button" onClick={() => setDialog('support')}>
                    <Heart size={15} aria-hidden="true" />Support the project
                  </button>
                </div>
              )}
              <Archipelago
                ref={archRef}
                seats={seats}
                actors={actors}
                visibleIds={visibleIds}
                theme={shownTheme}
                worldId={shownWorld}
                customization={customization}
                focusedId={focusedId}
                onFocus={setFocusedId}
                onChatActor={openChat}
                asks={askList ?? []}
                vitalityKind={vitality.kind}
                bunnies={vitality.bunnies}
                shields={vitality.shields}
                answered={vitality.answered}
                celebrate={vitality.celebrate}
                paused={effectsPaused}
                gentle={gentle}
                reduced={reduced}
                walkMode={walkMode}
                onWalkModeChange={setWalkMode}
                onAsk={handleAsk}
                onBunnyCaught={vitality.bunnyCaught}
                onZap={vitality.zap}
                onAttentionOverflow={handleOverflow}
                hideIslandPlate={sample}
                night={resolvedTheme === 'dark'}
                onSecret={() => setMiniGame(shownTheme)}
              />
              {actors.length === 0 && roster.ready && (
                <div className="pm-world-empty" role="status">
                  <strong>Your world is ready</strong>
                  <p>Connect a folder, create an agent, or explore a sample to bring your first character to an island.</p>
                  <Link className="pm-worlds-button" to="/connect">Find agents</Link>
                </div>
              )}
              {actors.length > 0 && hasFilter && filtered.length === 0 && (
                <div className="pm-world-empty" role="status">
                  <strong>No matching agents</strong>
                  <p>Try another name or clear the world filters to see every island again.</p>
                  <button type="button" className="pm-worlds-button" onClick={() => {
                    setSearch('')
                    setFilter('all')
                    setTeamFilter('')
                  }}>Clear filters</button>
                </div>
              )}
              {focusedActor && (
                <aside className="pm-world-selected" aria-label={`Selected agent ${focusedActor.name}`}>
                  <div className="pm-world-selected-head">
                    <span className="pm-world-selected-portrait"><PortraitIcon agentId={focusedActor.id} /></span>
                    <div>
                      <small>Selected agent</small>
                      <strong>{focusedActor.name}</strong>
                      <span>{focusedActor.teamName || (focusedActor.memberType === 'contractor' ? 'Active run' : 'Independent agent')}</span>
                    </div>
                    <button type="button" className="pm-world-selected-close" aria-label="Close agent details"
                      onClick={() => setFocusedId(null)}>×</button>
                  </div>
                  <div className="pm-world-selected-meta">
                    <span data-state={focusedActor.ownerState ? 'held' : focusedActor.state}>
                      <i />{actorLabel(focusedActor)}
                      {!focusedActor.ownerState && focusedActor.stateSince !== undefined && (
                        <> · {formatDuration(Math.max(0, Date.now() / 1000 - focusedActor.stateSince))}</>
                      )}
                    </span>
                    <span>{focusedActor.skillCount ?? 0} {(focusedActor.skillCount ?? 0) === 1 ? 'skill' : 'skills'}</span>
                    {vitality.kind === 'orbit' && (
                      <span><Shield size={12} aria-hidden="true" />Shield {vitality.shields[focusedActor.id] ?? 100}%</span>
                    )}
                  </div>
                  <div className="pm-world-selected-actions">
                    {!sample && focusedActor.memberType !== 'contractor' && (
                      <button type="button" className="pm-world-chat-action" onClick={() => openChat(focusedActor)}>
                        <MessagesSquare size={16} aria-hidden="true" />Chat
                      </button>
                    )}
                    <button type="button" className="pm-world-wave-action" onClick={() => archRef.current?.greet(focusedActor.id)}>
                      <Sparkles size={15} aria-hidden="true" />Say hi
                    </button>
                    {!sample && (
                      <>
                        <button type="button" onClick={() => {
                          try {
                            addPersonalTask(profile, {
                              title: `Follow up with ${focusedActor.name}`,
                              origin: [focusedActor.name, focusedActor.teamName].filter(Boolean).join(' · '),
                              href: `/profile/${encodeURIComponent(focusedActor.id)}`,
                              agentId: focusedActor.id,
                            })
                            setTaskNotice(`Added a task for ${focusedActor.name}.`)
                          } catch (failure) {
                            setTaskNotice(failure instanceof Error ? failure.message : 'Could not save the task.')
                          }
                        }}>
                          <ListChecks size={15} aria-hidden="true" />Assign task
                        </button>
                        {focusedActor.runId && (
                          <Link to={`/activity?run=${encodeURIComponent(focusedActor.runId)}`}>
                            <Activity size={16} aria-hidden="true" />Watch run
                          </Link>
                        )}
                        <Link to={`/profile/${encodeURIComponent(focusedActor.id)}`}>Profile</Link>
                        {focusedActor.runId && (
                          <Link to={runDetailPath(focusedActor.runId)}>History</Link>
                        )}
                      </>
                    )}
                    {sample && (
                      <Link to="/connect" onClick={() => {
                        const next = new URLSearchParams(params)
                        next.delete('sample')
                        setParams(next, { replace: true })
                      }}>Connect a real agent</Link>
                    )}
                  </div>
                  {sample && (
                    <p className="pm-world-task-notice" role="status">
                      Simulated for the tour. Exit the sample to connect real agents or folders.
                    </p>
                  )}
                  {taskNotice && (
                    <p className="pm-world-task-notice" role="status">
                      {taskNotice} <Link to="/tasks">Open Tasks</Link>
                    </p>
                  )}
                </aside>
              )}
              <div className="pm-world-pulse" role="group" aria-label="World activity and effects">
                <span className="pm-pulse-item"><i data-state="working" aria-hidden="true" />{workingCount} working</span>
                <span className="pm-pulse-item">{availableCount} available</span>
                <span className="pm-pulse-vitality" title="Decorative wildlife is separate from real work">
                  {vitality.kind === 'orbit'
                    ? <><Shield size={13} aria-hidden="true" />Shields {vitality.averageShield}%</>
                    : <>{vitality.bunnies} bunnies</>}
                  <span className="pm-pulse-answered"> · {vitality.answered} answered here</span>
                </span>
                {gentle && (
                  <button type="button" className="pm-pulse-badge" title="Gentle mode is on. Restore full world effects."
                    aria-label="Gentle mode is on. Restore full world effects."
                    onClick={() => preferences.update({ ambientLife: true })}>
                    Gentle
                  </button>
                )}
                <button type="button" className="pm-pulse-pause" aria-pressed={paused} onClick={togglePaused}
                  title={paused ? 'Resume playful effects' : 'Pause playful effects'}>
                  {paused ? <Play size={13} aria-hidden="true" /> : <Pause size={13} aria-hidden="true" />}
                  <span>{paused ? 'Resume' : 'Pause'}</span>
                </button>
              </div>
              {hints && (
                <div className="pm-world-hint">
                  {walkMode
                    ? 'WASD or tap the ground to walk · Press E near an agent to chat'
                    : 'Drag to pan · Scroll to zoom · Select an agent to work together'}
                </div>
              )}
              <div className="pm-world-toolbar" role="toolbar" aria-label="World controls">
                <div className="pm-world-places-wrap">
                  <button type="button" className="pm-world-toolbar-button pm-world-places-button"
                    aria-expanded={placesOpen} onClick={() => setPlacesOpen(open => !open)}>
                    <MapIcon size={17} aria-hidden="true" />Places
                  </button>
                  {placesOpen && (
                    <nav className="pm-world-places" aria-label="World places">
                      <Link to="/library" onClick={() => setPlacesOpen(false)}>
                        <BookOpen aria-hidden="true" /><span><strong>Library</strong><small>Skills, packs and prompts</small></span>
                      </Link>
                      <Link to="/activity" onClick={() => setPlacesOpen(false)}>
                        <Activity aria-hidden="true" /><span><strong>Observatory</strong><small>Activity and reports</small></span>
                      </Link>
                      <Link to="/chats" onClick={() => setPlacesOpen(false)}>
                        <MessagesSquare aria-hidden="true" /><span><strong>Post office</strong><small>Chats with agents</small></span>
                      </Link>
                      <Link to="/tasks" onClick={() => setPlacesOpen(false)}>
                        <ListChecks aria-hidden="true" /><span><strong>Notice board</strong><small>Tasks and work</small></span>
                      </Link>
                      <button type="button" onClick={() => { setPlacesOpen(false); setCustomizeTab('worlds'); setDialog('customize') }}>
                        <Wand2 aria-hidden="true" /><span><strong>Boutique</strong><small>Worlds, skins and objects</small></span>
                      </button>
                      <Link to="/teams" onClick={() => setPlacesOpen(false)}>
                        <Users aria-hidden="true" /><span><strong>Town hall</strong><small>Teams, roles and limits</small></span>
                      </Link>
                      <Link to="/settings" onClick={() => setPlacesOpen(false)}>
                        <Wand2 aria-hidden="true" /><span><strong>Settings</strong><small>Account, sources and display</small></span>
                      </Link>
                    </nav>
                  )}
                </div>
                <button type="button" className="pm-world-toolbar-button" aria-pressed={walkMode}
                  onClick={() => setWalkMode(mode => {
                    if (!mode) setFocusedId(null)
                    return !mode
                  })} title="Walk around">
                  <Footprints size={16} aria-hidden="true" /><span className="pm-world-tool-label">Walk</span>
                </button>
                <span className="pm-world-toolbar-group" role="group" aria-label="Zoom">
                  <button type="button" aria-label="Zoom out" title="Zoom out" onClick={() => archRef.current?.zoomBy(1 / 1.23)}><Minus size={17} /></button>
                  <button type="button" aria-label="Zoom in" title="Zoom in" onClick={() => archRef.current?.zoomBy(1.23)}><Plus size={17} /></button>
                </span>
                <button type="button" className="pm-world-toolbar-button" onClick={() => archRef.current?.rotateBy(45)}
                  aria-label="Rotate world" title="Rotate world">
                  <RotateCw size={16} aria-hidden="true" />
                </button>
                <button type="button" className="pm-world-toolbar-button" onClick={() => archRef.current?.recenter()}
                  aria-label="Recenter world" title="Recenter world">
                  <RotateCcw size={16} aria-hidden="true" />
                </button>
                <button type="button" className="pm-world-toolbar-button" onClick={() => archRef.current?.fitAll()}
                  aria-label="Show all islands" title="Show all islands">
                  <Maximize2 size={16} aria-hidden="true" />
                </button>
              </div>
            </div>

            {dialog === 'customize' && (
              <CustomizeDialog
                tab={customizeTab}
                onTabChange={setCustomizeTab}
                world={world}
                previewWorld={previewWorld}
                customization={customization}
                supporter={supporter}
                onClose={() => { setDialog(null); changePreview(null) }}
                onSelectWorld={id => { landscape.set(id); changePreview(null) }}
                onPreviewWorld={changePreview}
                onUpdate={updateCustomization}
                onSupport={() => setDialog('support')}
              />
            )}
            {dialog === 'support' && (
              <SupportDialog
                signInUrl={signInUrl}
                supporter={supporter}
                onCheck={checkSupport}
                previewing={previewWorld}
                onClose={() => setDialog(null)}
                onPreview={() => changePreview(previewWorld === 'honeywood' ? null : 'honeywood')}
              />
            )}
            {miniGame && (
              <MiniGameDialog world={miniGame} onClose={() => setMiniGame(null)} />
            )}
            {activeAsk && (
              <AskDialog
                ask={activeAsk}
                actor={matchedAskActor}
                hubUrl={attentionHub.data}
                onClose={() => setActiveAsk(null)}
                onOpenAttention={openAttention}
              />
            )}
            {dialog === 'attention' && (
              <Dialog open onClose={() => setDialog(null)} title="Attention" closeLabel="Close attention" fullScreenMobile
                panelClassName="pm-world-dialog">
                <div className="pm-worlds-portal pm-worlds-dialog-body">
                  <Suspense fallback={<p role="status">Opening Attention…</p>}><Attention /></Suspense>
                  {attentionHub.data && (
                    <p><a href={`${attentionHub.data}/asks`} target="_blank" rel="noreferrer">Open Notification Hub</a></p>
                  )}
                </div>
              </Dialog>
            )}
          </>
        )}
      </div>
      </PortraitCovered.Provider>
    </PageFrame>
  )
}
