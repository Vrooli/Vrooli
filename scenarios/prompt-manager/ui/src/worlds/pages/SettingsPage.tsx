import { Suspense, lazy, useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity as UsageIcon,
  Bell,
  BookOpen,
  Eye,
  Folder,
  FolderPlus,
  Heart,
  Lock,
  Monitor,
  Moon,
  Network,
  Palette,
  RefreshCw,
  Settings as SettingsIcon,
  SlidersHorizontal,
  Sparkles,
  Sun,
  Sunset,
  Trash2,
  User,
} from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { useTheme } from '@/hooks/use-theme'
import { useWorldTheme, worldSupportsDaylight } from '../worldTheme'
import { formatSunTime } from '../world/sun'
import { PlanAccess } from '@/components/account/PlanAccess'
import { SupportReport } from '@/components/account/SupportReport'
import { useWorldPreferences, describeSaveState } from '@/world/data/config'
import { setPortraitMotion, usePortraitMotion } from '@/components/chat/motion/portraitMotion'
import { worldPaused, startView, reduceMotion, highContrast, keyboardHints } from '../world/playPreferences'
import { useWorldCustomization } from '../world/customization'
import { useWorldRoster } from '@/world/data/roster'
import { listFolderDirectory } from '@/lib/api/folders'
import {
  getHeartbeatControlStatus,
  listRunningAgents,
  pauseHeartbeatControl,
  resumeHeartbeatControl,
  type HeartbeatControlStatus,
} from '@/services/heartbeatService'
import Attention from '@/world/hud/Attention'

const TeamUsage = lazy(() => import('@/components/account/TeamUsage'))

type Section = 'display' | 'attention' | 'sources' | 'automation' | 'privacy' | 'usage' | 'advanced'

const tabs: Array<{ id: Section; label: string; icon: typeof Palette }> = [
  { id: 'display', label: 'Display', icon: Palette },
  { id: 'attention', label: 'Attention', icon: Bell },
  { id: 'sources', label: 'Sources', icon: Folder },
  { id: 'automation', label: 'Automation', icon: SlidersHorizontal },
  { id: 'privacy', label: 'Privacy', icon: Lock },
  { id: 'usage', label: 'Usage', icon: UsageIcon },
  { id: 'advanced', label: 'Advanced', icon: SettingsIcon },
]

const controlStatusLabels: Record<string, string> = {
  active: 'Active',
  'warning-idle-soon': 'Idle soon',
  'paused-auto-idle': 'Paused automatically',
  'paused-manual': 'Paused manually',
}

function Toggle({ icon, label, description, pressed, onChange }: {
  icon?: ReactNode
  label: string
  description: string
  pressed: boolean
  onChange: (next: boolean) => void
}) {
  return (
    <button type="button" className="pm-settings-toggle" aria-pressed={pressed} onClick={() => onChange(!pressed)}>
      {icon && <span className="pm-worlds-row-icon" aria-hidden="true">{icon}</span>}
      <span className="pm-settings-toggle-copy"><strong>{label}</strong><small>{description}</small></span>
      <span className="pm-toggle-track" aria-hidden="true"><span className="pm-toggle-thumb" /></span>
    </button>
  )
}

function storageEstimate() {
  try {
    let bytes = 0
    let entries = 0
    for (let index = 0; index < localStorage.length; index++) {
      const key = localStorage.key(index)
      if (!key) continue
      entries++
      bytes += key.length + (localStorage.getItem(key)?.length ?? 0)
    }
    return { bytes, entries }
  } catch {
    return null
  }
}

function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

function FolderDirectoryPanel({ profileScope }: { profileScope: string }) {
  const query = useQuery({
    queryKey: ['settings', 'folders', profileScope],
    queryFn: ({ signal }) => listFolderDirectory(signal),
    staleTime: 30_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const directory = query.data
  const linked = directory?.roots.filter(root => root.linked).length ?? 0
  return (
    <div>
      <h2>Sources and integrations</h2>
      <p>Approved folders stay read-only and are checked by filename only. External runtimes need a qualified adapter before they can be discovered, observed or chatted with.</p>
      {query.isError ? (
        <p className="pm-worlds-error" role="alert">Couldn’t check approved folders. Local work and existing links are unchanged.</p>
      ) : !directory ? (
        <p role="status">Checking approved folders…</p>
      ) : (
        <>
          <div className="pm-worlds-stats" aria-label="Source summary">
            <div><strong>{directory.enabled ? directory.roots.length : 'Off'}</strong><span>Approved folders</span></div>
            <div><strong>{linked}</strong><span>Linked folders</span></div>
            <div><strong>folder/v1</strong><span>Adapter · read-only</span></div>
          </div>
          {!directory.enabled || directory.roots.length === 0 ? (
            <div className="pm-worlds-empty">
              <Folder size={26} aria-hidden="true" />
              <strong>No approved folders yet</strong>
              <p>The installation owner lists allowed folders with <code>PROMPT_MANAGER_AGENT_ROOTS</code>. Nothing is scanned before that.</p>
            </div>
          ) : (
            <ul className="pm-worlds-list">
              {directory.roots.map(root => (
                <li key={root.id}>
                  <Link className="pm-worlds-row" to="/connect">
                    <span className="pm-worlds-row-icon" aria-hidden="true"><Folder size={20} /></span>
                    <span className="pm-worlds-row-copy">
                      <strong>{root.name}</strong>
                      <small>Folder {root.id.slice(0, 8)} · files stay in place</small>
                    </span>
                    <span className="pm-worlds-pill" data-tone={root.linked ? 'mint' : undefined}>{root.linked ? 'Linked' : 'Not linked'}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      <div className="pm-worlds-row">
        <span className="pm-worlds-row-icon" aria-hidden="true"><Sparkles size={20} /></span>
        <span className="pm-worlds-row-copy">
          <strong>OpenClaw, Hermes and other machines</strong>
          <small>Compatibility questions only. No discovery, chat, control or editing adapter is qualified yet.</small>
        </span>
        <span className="pm-worlds-pill" data-tone="mute">Compatibility only</span>
      </div>
      <div className="pm-settings-link-list">
        <Link className="pm-worlds-row" to="/connect">
          <span className="pm-worlds-row-icon" aria-hidden="true"><FolderPlus size={21} /></span>
          <span className="pm-worlds-row-copy">
            <strong>Manage sources in Connect</strong>
            <small>Preview folders, create an agent or review compatibility checks</small>
          </span>
          <span aria-hidden="true">›</span>
        </Link>
        <Link className="pm-worlds-row" to="/account">
          <span className="pm-worlds-row-icon" aria-hidden="true"><User size={21} /></span>
          <span className="pm-worlds-row-copy">
            <strong>Machines, providers and billing</strong>
            <small>Execution and model billing stay with Agent Manager and your provider</small>
          </span>
          <span aria-hidden="true">›</span>
        </Link>
      </div>
    </div>
  )
}

function AutomationPanel({ profileScope }: { profileScope: string }) {
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const client = useQueryClient()
  const [confirmPause, setConfirmPause] = useState(false)
  const running = useQuery({
    queryKey: ['settings', 'running', profileScope],
    queryFn: listRunningAgents,
    staleTime: 4000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const controlKey = ['settings', 'heartbeat-control', profileScope] as const
  const control = useQuery({
    queryKey: controlKey,
    queryFn: getHeartbeatControlStatus,
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const updateControl = (data: HeartbeatControlStatus) => {
    client.setQueryData(controlKey, data)
  }
  const pause = useMutation({
    mutationFn: () => pauseHeartbeatControl({ reason: 'Paused from Prompt Manager Settings' }),
    onSuccess: data => { updateControl(data); setConfirmPause(false) },
  })
  const resume = useMutation({
    mutationFn: resumeHeartbeatControl,
    onSuccess: updateControl,
  })
  const workingCount = roster.agents.filter(agent =>
    running.data?.agents.some(entry => entry.agentId === agent.id && !entry.state)).length
  const status = control.data
  const paused = status?.status === 'paused-manual' || status?.status === 'paused-auto-idle'
  const teams = status?.teams ?? []
  const nonActiveTeams = teams.filter(team => team.status !== 'active').slice(0, 5)
  return (
    <div>
      <h2>Automation</h2>
      <p>Schedules, triggers, heartbeats and concurrency limits stay with each agent and team so changes apply to the right scope. Global controls pause scheduled heartbeats without deleting them.</p>
      <div className="pm-worlds-stats" aria-label="Automation summary">
        <div><strong>{roster.agents.length}</strong><span>Agents known</span></div>
        <div><strong>{running.isFetching ? '…' : running.isError ? '—' : workingCount}</strong><span>Executing now</span></div>
        <div><strong>{!status ? '—' : paused ? 'Paused' : status.status === 'warning-idle-soon' ? 'Idle soon' : 'Active'}</strong><span>Heartbeat control</span></div>
      </div>
      {running.isError && <p className="pm-worlds-notice">Live execution status is unavailable right now. Saved schedules are unchanged.</p>}
      <div className="pm-settings-automation-card">
        <div className="pm-worlds-row-copy">
          <strong>Global heartbeat control</strong>
          <small>{control.isError ? 'Heartbeat control status is unavailable right now.'
            : !status ? 'Checking heartbeat control…'
              : status.effectivePolicy.enabled
                ? `Auto-pause after ${status.effectivePolicy.pauseAfterDaysWithoutHumanEngagement} days without human engagement · warn at ${status.effectivePolicy.warningAfterDaysWithoutHumanEngagement} days`
                : 'Automatic idle pausing is off. Manual pause still applies to every scheduled team.'}</small>
        </div>
        {status && (
          <div className="pm-settings-automation-actions">
            <span className="pm-worlds-pill" data-tone={paused ? 'gold' : 'mint'}>{controlStatusLabels[status.status] ?? status.status}</span>
            {paused ? (
              <button type="button" className="pm-worlds-button" data-variant="quiet"
                disabled={resume.isPending} onClick={() => resume.mutate()}>
                {resume.isPending ? 'Resuming…' : 'Resume automation'}
              </button>
            ) : confirmPause ? (
              <span className="pm-settings-confirm">
                <small>Pause every scheduled heartbeat? Running work is not stopped.</small>
                <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => setConfirmPause(false)}>Keep active</button>
                <button type="button" className="pm-worlds-button" disabled={pause.isPending} onClick={() => pause.mutate()}>
                  {pause.isPending ? 'Pausing…' : 'Confirm pause'}
                </button>
              </span>
            ) : (
              <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => setConfirmPause(true)}>
                Pause all automation
              </button>
            )}
          </div>
        )}
        {(control.isError || pause.isError || resume.isError) && (
          <p className="pm-worlds-error" role="alert">Heartbeat control could not be updated. Schedules are unchanged; retry when the owner is reachable.</p>
        )}
        {status?.pausedReason && <p className="pm-settings-automation-note">Paused reason: {status.pausedReason}{status.resumeHint ? ` · ${status.resumeHint}` : ''}</p>}
      </div>
      {nonActiveTeams.length > 0 && (
        <div className="pm-settings-link-list">
          {nonActiveTeams.map(team => (
            <Link className="pm-worlds-row" key={team.teamId ?? team.scope} to={team.teamId ? `/teams/${encodeURIComponent(team.teamId)}` : '/teams'}>
              <span className="pm-worlds-row-icon" aria-hidden="true"><SlidersHorizontal size={20} /></span>
              <span className="pm-worlds-row-copy">
                <strong>{roster.teams.find(item => item.id === team.teamId)?.name ?? team.teamId ?? 'Global override'}</strong>
                <small>{controlStatusLabels[team.status] ?? team.status}{team.pausedReason ? ` · ${team.pausedReason}` : ''}</small>
              </span>
              <span aria-hidden="true">›</span>
            </Link>
          ))}
        </div>
      )}
      <div className="pm-settings-link-list">
        <Link className="pm-worlds-row" to="/profile">
          <span className="pm-worlds-row-icon" aria-hidden="true"><User size={21} /></span>
          <span className="pm-worlds-row-copy">
            <strong>Agent schedules and limits</strong>
            <small>Open a profile, choose a team, then review Automation</small>
          </span>
          <span aria-hidden="true">›</span>
        </Link>
        <Link className="pm-worlds-row" to="/teams">
          <span className="pm-worlds-row-icon" aria-hidden="true"><BookOpen size={21} /></span>
          <span className="pm-worlds-row-copy">
            <strong>Team relationships and concurrency</strong>
            <small>Inspect memberships, managers, active runs and instance limits</small>
          </span>
          <span aria-hidden="true">›</span>
        </Link>
      </div>
    </div>
  )
}

export default function SettingsPage() {
  const { profile, error } = useLocalProfile()
  const [section, setSection] = useState<Section>('display')
  const worldTheme = useWorldTheme()
  const daylightWorld = worldSupportsDaylight(worldTheme)
  const {
    theme, setTheme, appearanceLocked, sunsetLocation, sunsetStatus, sunsetWindow,
    requestSunsetLocation, forgetSunsetLocation,
  } = useTheme()
  const preferences = useWorldPreferences(undefined, Boolean(profile))
  const motionOn = usePortraitMotion()
  const startInChats = startView.useChoice() === 'chats'
  const paused = worldPaused.useChoice() === 'true'
  const reducedMotion = reduceMotion.useChoice() === 'true'
  const contrast = highContrast.useChoice() === 'true'
  const hints = keyboardHints.useChoice() === 'true'
  const { reset: resetCustomization } = useWorldCustomization()
  const [notice, setNotice] = useState('')
  const [storage, setStorage] = useState<ReturnType<typeof storageEstimate>>(null)

  useEffect(() => { if (section === 'advanced') setStorage(storageEstimate()) }, [section])

  const resetPreferences = () => {
    startView.set('world')
    worldPaused.set('false')
    reduceMotion.set('false')
    highContrast.set('false')
    keyboardHints.set('true')
    setPortraitMotion(true)
    preferences.update({ ambientLife: true })
    resetCustomization()
    setNotice('Display preferences and world customization were reset. Personal tasks and chats are unchanged.')
  }

  return (
    <PageFrame active="settings">
      <div className="pm-worlds-page pm-settings-page">
        <div className="pm-worlds-eyebrow">Worlds / Personal</div>
        <h1>Settings</h1>
        <p className="pm-worlds-subtitle">Preferences, sources and account. Local work stays available without an account.</p>

        <section className="pm-worlds-card pm-settings-account-card" aria-label="Account and sources">
          <Link to="/account">
            <span className="pm-worlds-row-icon" aria-hidden="true"><User size={21} /></span>
            <span>
              <strong>{profile?.kind === 'operator' ? 'Vrooli account' : 'Local profile'}</strong>
              <small>{profile?.kind === 'operator' ? 'Usage, devices and disconnect' : 'Sign in to Vrooli when you need hosted work'}</small>
            </span>
            <span aria-hidden="true">›</span>
          </Link>
          <Link to="/connect">
            <span className="pm-worlds-row-icon" aria-hidden="true"><FolderPlus size={21} /></span>
            <span>
              <strong>Agent sources</strong>
              <small>Folders, runtimes and trusted devices</small>
            </span>
            <span aria-hidden="true">›</span>
          </Link>
          <Link to="/world?support=1">
            <span className="pm-worlds-row-icon" aria-hidden="true"><Heart size={21} /></span>
            <span>
              <strong>Support the project</strong>
              <small>Optional supporter collection and world extras</small>
            </span>
            <span aria-hidden="true">›</span>
          </Link>
        </section>

        <div className="pm-worlds-segmented" role="tablist" aria-label="Settings sections" style={{ marginTop: 18 }}>
          {tabs.map(tab => (
            <button key={tab.id} type="button" role="tab" aria-selected={section === tab.id} onClick={() => setSection(tab.id)}>
              {tab.label}
            </button>
          ))}
        </div>

        <section className="pm-worlds-card" role="tabpanel" aria-label={tabs.find(tab => tab.id === section)?.label}>
          {error && !profile ? <p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p>
            : !profile ? <p role="status">Checking local access…</p>
            : section === 'display' && (
              <div>
                <h2>Display</h2>
                <p>Applies to islands, profiles and chats in this browser. Reduced motion from your system always takes priority.</p>
                <div className="pm-settings-toggle-list">
                  <div className="pm-settings-choice-row">
                    <span>
                      <span className="pm-worlds-row-icon" aria-hidden="true"><Sun size={19} /></span>
                      <span className="pm-settings-choice-copy">
                        <strong>Appearance</strong>
                        <small>{appearanceLocked || !daylightWorld
                          ? 'Starfall Station is in space and stays in night mode'
                          : theme === 'sunset'
                            ? 'Light by day; night after real local sunset'
                            : 'Light, dark, real sunset or follow your device'}</small>
                      </span>
                    </span>
                    {appearanceLocked || !daylightWorld ? (
                      <span className="pm-worlds-pill" data-tone="info">
                        <Moon size={14} aria-hidden="true" />Always night in space
                      </span>
                    ) : (
                      <div className="pm-worlds-segmented" role="group" aria-label="Appearance">
                        {([
                          ['light', 'Light', Sun],
                          ['dark', 'Dark', Moon],
                          ['sunset', 'Sunset', Sunset],
                          ['system', 'System', Monitor],
                        ] as const).map(([id, label, Icon]) => (
                          <button key={id} type="button" aria-pressed={theme === id} aria-label={label}
                            title={id === 'sunset' ? 'Follow the real local sunset for night-time in the world' : undefined}
                            onClick={() => {
                              setTheme(id)
                              if (id === 'sunset' && !sunsetLocation && sunsetStatus === 'idle') void requestSunsetLocation()
                            }}>
                            <Icon size={14} aria-hidden="true" />{label}
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                  {theme === 'sunset' && !appearanceLocked && daylightWorld && (
                    <div className="pm-settings-sunset" role="status">
                      <div>
                        <strong>{sunsetWindow.isNight ? 'Night in the world' : 'Daylight in the world'}</strong>
                        <small>
                          {sunsetWindow.polar
                            ? `Polar ${sunsetWindow.polar} at this location`
                            : `Sunset ${formatSunTime(sunsetWindow.sunset)} · Sunrise ${formatSunTime(sunsetWindow.sunrise)}`}
                          {sunsetWindow.source === 'location'
                            ? ' · using this device’s location locally'
                            : ' · using a local clock estimate'}
                        </small>
                      </div>
                      {sunsetLocation ? (
                        <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={forgetSunsetLocation}>
                          Forget location
                        </button>
                      ) : (
                        <button type="button" className="pm-worlds-button" data-variant="quiet"
                          disabled={sunsetStatus === 'locating'} onClick={() => void requestSunsetLocation()}>
                          {sunsetStatus === 'locating' ? 'Locating…' : 'Use my location'}
                        </button>
                      )}
                      {sunsetStatus === 'denied' && <p className="pm-worlds-notice">Location was declined. Sunset mode continues with a local 6pm–6am estimate.</p>}
                      {sunsetStatus === 'unavailable' && <p className="pm-worlds-notice">Location is unavailable here. Sunset mode continues with a local 6pm–6am estimate.</p>}
                    </div>
                  )}
                  <Toggle icon={<Sparkles size={19} />} label="Gentle mode" description="Slow wildlife and turn off chases and space zaps in the world"
                    pressed={!preferences.preferences.ambientLife}
                    onChange={gentle => preferences.update({ ambientLife: !gentle })} />
                  <Toggle icon={<Eye size={19} />} label="Pause world effects" description="Freeze wildlife, chases and reactions until you resume them"
                    pressed={paused}
                    onChange={value => worldPaused.set(value ? 'true' : 'false')} />
                  <Toggle icon={<Heart size={19} />} label="Agent motion" description="Play Rive portraits when an agent is working"
                    pressed={motionOn}
                    onChange={value => setPortraitMotion(value)} />
                  <Toggle icon={<RefreshCw size={19} />} label="Reduce motion" description="Stop ambient movement and animations without changing your system preference"
                    pressed={reducedMotion}
                    onChange={value => reduceMotion.set(value ? 'true' : 'false')} />
                  <Toggle icon={<Eye size={19} />} label="High contrast" description="Strengthen borders and muted text across every surface"
                    pressed={contrast}
                    onChange={value => highContrast.set(value ? 'true' : 'false')} />
                  <Toggle icon={<SlidersHorizontal size={19} />} label="Keyboard hints" description="Show pan, zoom and walk hints over the world"
                    pressed={hints}
                    onChange={value => keyboardHints.set(value ? 'true' : 'false')} />
                  <Toggle icon={<UsageIcon size={19} />} label="Start in chats" description="Skip loading the world first when opening Worlds"
                    pressed={startInChats}
                    onChange={value => startView.set(value ? 'chats' : 'world')} />
                </div>
                {preferences.saveState.status !== 'idle' && (
                  <p role={preferences.saveState.status === 'error' || preferences.saveState.status === 'unavailable' || preferences.saveState.status === 'conflict' ? 'alert' : 'status'}
                    className="pm-settings-save">
                    {describeSaveState(preferences.saveState)}
                    {['error', 'unavailable', 'conflict'].includes(preferences.saveState.status) && (
                      <button type="button" onClick={preferences.retry}>Try again</button>
                    )}
                  </p>
                )}
                <div className="pm-settings-links">
                  <Link className="pm-worlds-button" data-variant="quiet" to="/world" style={{ textDecoration: 'none' }}>
                    <Sparkles size={17} />Open the world
                  </Link>
                  <Link className="pm-worlds-button" data-variant="quiet" to="/connect" style={{ textDecoration: 'none' }}>
                    <FolderPlus size={17} />Manage sources
                  </Link>
                  <Link className="pm-worlds-button" data-variant="quiet" to="/world?customize=1" style={{ textDecoration: 'none' }}>
                    <SlidersHorizontal size={17} />Customize worlds
                  </Link>
                  <Link className="pm-worlds-button" data-variant="quiet" to="/world?support=1" style={{ textDecoration: 'none' }}>
                    <Heart size={17} />Support the project
                  </Link>
                </div>
              </div>
            )}
            {profile && section === 'attention' && (
              <div>
                <h2>Attention</h2>
                <p>Questions from agents and other apps appear here. Delivery channels, quiet hours and reminders are owned by Notification Hub.</p>
                <Attention />
                <div className="pm-settings-links">
                  <Link className="pm-worlds-button" data-variant="quiet" to="/activity" style={{ textDecoration: 'none' }}>
                    <Bell size={17} />Review activity and requests
                  </Link>
                </div>
              </div>
            )}
            {profile && section === 'sources' && <FolderDirectoryPanel profileScope={profile.scope} />}
            {profile && section === 'automation' && <AutomationPanel profileScope={profile.scope} />}
            {profile && section === 'privacy' && (
              <div>
                <h2>Privacy and local access</h2>
                <ul className="pm-settings-facing-list">
                  <li>Your files stay where they are. Connecting a folder only reads approved roots and never moves your source files.</li>
                  <li>Chat drafts and saved conversation shortcuts stay in this browser profile{profile.temporary ? ' (storage is currently unavailable, so they may disappear on reload)' : ''}.</li>
                  <li>Account access is read-only for one hour and can’t spend credits or change your plan.</li>
                  <li>Agent Manager and Notification Hub remain the authorities for run transcripts and decisions. Removing a local shortcut does not delete provider history.</li>
                </ul>
                <div className="pm-settings-links">
                  <Link className="pm-worlds-button" data-variant="quiet" to="/connect" style={{ textDecoration: 'none' }}>
                    Review sources
                  </Link>
                  <Link className="pm-worlds-button" data-variant="quiet" to="/account" style={{ textDecoration: 'none' }}>
                    Account and disconnect
                  </Link>
                </div>
              </div>
            )}
            {profile && section === 'usage' && (
              <div className="pm-settings-account-embed">
                <h2>Usage</h2>
                <p>Estimates come from recorded runs. Check your provider for actual charges.</p>
                {profile.kind === 'operator' ? <PlanAccess /> : (
                  <p className="pm-worlds-notice">Sign in as a verified local operator to review hosted usage and connect a Vrooli account.</p>
                )}
                <details style={{ marginTop: 16 }}>
                  <summary style={{ cursor: 'pointer', minHeight: 44, fontWeight: 900 }}>Team usage and estimates</summary>
                  <Suspense fallback={<p role="status">Loading usage…</p>}><TeamUsage scope={profile.scope} /></Suspense>
                </details>
              </div>
            )}
            {profile && section === 'advanced' && (
              <div>
                <h2>Advanced and help</h2>
                <p>Diagnostics and local recovery controls. Nothing here sends data anywhere.</p>
                <div className="pm-worlds-row">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><Sparkles size={21} /></span>
                  <span className="pm-worlds-row-copy">
                    <strong>Browser storage</strong>
                    <small>{profile.temporary ? 'Unavailable in this browser profile'
                      : storage ? `${formatBytes(storage.bytes)} across ${storage.entries} ${storage.entries === 1 ? 'entry' : 'entries'}` : 'Couldn’t inspect browser storage'}</small>
                  </span>
                  <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => setStorage(storageEstimate())}>
                    <RefreshCw size={15} />Refresh
                  </button>
                </div>
                <div className="pm-settings-link-list">
                  <Link className="pm-worlds-row" to="/graph">
                    <span className="pm-worlds-row-icon" aria-hidden="true"><Network size={21} /></span>
                    <span className="pm-worlds-row-copy">
                      <strong>Relationship graph</strong>
                      <small>Advanced view of skills, agents, teams and objectives</small>
                    </span>
                    <span aria-hidden="true">›</span>
                  </Link>
                </div>
                <div className="pm-settings-shortcuts">
                  <h3>Keyboard shortcuts</h3>
                  <dl>
                    <div><dt><kbd>W</kbd> <kbd>A</kbd> <kbd>S</kbd> <kbd>D</kbd></dt><dd>Pan the world or walk</dd></div>
                    <div><dt><kbd>+</kbd> / <kbd>−</kbd></dt><dd>Zoom in and out</dd></div>
                    <div><dt><kbd>R</kbd></dt><dd>Rotate the world 45°</dd></div>
                    <div><dt><kbd>0</kbd></dt><dd>Show all islands</dd></div>
                    <div><dt><kbd>E</kbd></dt><dd>Talk to a nearby agent while walking</dd></div>
                    <div><dt><kbd>Esc</kbd></dt><dd>Close a selection or leave walk mode</dd></div>
                  </dl>
                </div>
                <div className="pm-settings-reset">
                  <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={resetPreferences}>
                    <Trash2 size={16} />Reset display preferences
                  </button>
                  <small>Resets display and world choices only. Personal tasks, chats and folders stay intact.</small>
                </div>
                {notice && <p className="pm-worlds-notice" role="status">{notice}</p>}
                <SupportReport area="settings" status="ready" />
                <p className="pm-settings-build">Prompt Manager · {import.meta.env.MODE} build · local-first</p>
              </div>
            )}
        </section>

        <div className="pm-settings-links">
          <Link className="pm-worlds-button" data-variant="quiet" to="/account" style={{ textDecoration: 'none' }}>
            <User size={17} />Account and usage
          </Link>
          <Link className="pm-worlds-button" data-variant="quiet" to="/tasks" style={{ textDecoration: 'none' }}>
            Tasks
          </Link>
          <Link className="pm-worlds-button" data-variant="quiet" to="/activity" style={{ textDecoration: 'none' }}>
            Attention and activity
          </Link>
        </div>
      </div>
    </PageFrame>
  )
}
