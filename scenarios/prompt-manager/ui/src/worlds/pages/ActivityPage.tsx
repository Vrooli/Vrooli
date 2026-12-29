import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import {
  Activity,
  ArrowLeft,
  ArrowUpRight,
  ChevronRight,
  FileText,
  MessagesSquare,
  Radio,
  RefreshCw,
  Search,
} from 'lucide-react'
import { PageFrame } from '../PageFrame'
import '@/components/chat/conversation.css'
import '@/world/hud/workViews.css'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldRoster } from '@/world/data/roster'
import { chatDestinations } from '@/world/data/chatDestinations'
import { DEFAULT_PROFILE_KEY } from '@/hooks/useRunData'
import { useRunDuration } from '@/hooks/useRunDuration'
import { getRunReport, listRuns, type RunDetails } from '@/services/heartbeatService'
import { RunReport } from '@/world/hud/RunReport'
import Attention from '@/world/hud/Attention'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import { formatEstimate } from '@/services/formatEstimate'
import { runDetailPath } from '@/app/routes/route-paths'

const PAGE = 25
const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' })

function date(value?: string) {
  if (!value || !Number.isFinite(Date.parse(value))) return ''
  return new Date(value).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
}

function statusLabel(status: string) {
  if (status === 'needs_review') return 'Needs review'
  if (status === 'approval_pending') return 'Awaiting approval'
  if (status === 'running') return 'Running'
  if (status === 'completed') return 'Completed'
  if (status === 'failed') return 'Failed'
  return status.replace(/_/g, ' ')
}

function statusTone(status: string) {
  if (status === 'failed') return 'rose'
  if (status === 'needs_review' || status === 'approval_pending') return 'gold'
  if (status === 'completed') return 'mint'
  return undefined
}

function SelectedRunCard({ run, scope, roster }: {
  run: RunDetails
  scope: string
  roster: ReturnType<typeof useWorldRoster>
}) {
  const duration = useRunDuration(run)
  const report = useQuery({
    queryKey: ['world', 'activity-selected-report', scope, run.id],
    queryFn: () => getRunReport(run.id),
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const agent = roster.agents.find(item => item.id === run.agentId)
  const team = roster.teams.find(item => item.id === run.teamId)
  const destination = run.agentId
    ? [...chatDestinations(roster).values()].find(item =>
        item.member.id === run.agentId && (!run.teamId || item.member.teamId === run.teamId))
    : undefined
  const data = report.data
  const waiting = ['needs_review', 'approval_pending'].includes(run.status)
  const output = data?.output?.text.trim()
  const outputPreview = output ? output.replace(/\s+/g, ' ').slice(0, 300) : ''
  const files = data?.files ?? []
  return (
    <section className="pm-activity-card pm-activity-selected-card" aria-label="Selected work">
      <div className="pm-activity-selected-head">
        <div className="pm-activity-person">
          <PortraitIcon agentId={run.agentId ?? 'agent'} />
          <span>
            <strong>{agent?.name || team?.name || run.tag || 'Heartbeat run'}</strong>
            <small>{[agent ? team?.name : run.teamId, run.agentId && team?.name ? 'Team run' : ''].filter(Boolean).join(' · ') || 'Local run'}</small>
          </span>
        </div>
        <div className="pm-activity-selected-actions">
          <span className="pm-worlds-pill" data-tone={statusTone(run.status)}>{statusLabel(run.status)}</span>
          {destination && (
            <Link className="pm-chat-watch" to={`/chats?${new URLSearchParams({
              agent: destination.member.id,
              ...(destination.member.teamId ? { team: destination.member.teamId } : {}),
            }).toString()}`}>
              <MessagesSquare size={16} />Chat
            </Link>
          )}
        </div>
      </div>
      <h2 className="pm-activity-work-title">{run.tag || 'Recent run'}</h2>
      <p className="pm-activity-run-meta">{date(run.startedAt) || 'Start time unknown'}</p>
      <div className="pm-worlds-stats" aria-label="Selected run summary">
        <div><strong>{duration ?? '—'}</strong><span>Elapsed</span></div>
        <div><strong>{run.reportedSummary?.tokensUsed?.toLocaleString() ?? '—'}</strong><span>Tokens</span></div>
        <div><strong>{run.actualModel || 'Local'}</strong><span>Model</span></div>
      </div>
      {waiting ? (
        <div className="pm-activity-attention" role="status">
          <small><Radio size={14} aria-hidden="true" />Needs you</small>
          <strong>Review before this result is accepted</strong>
          <p>{run.status === 'approval_pending'
            ? 'The agent is waiting for approval to continue. Review the request in the report.'
            : 'The run finished with items that need human review. Open the report to check the evidence.'}</p>
          <Link className="pm-worlds-button" to={`/activity?run=${encodeURIComponent(run.id)}`}>
            Review and reply <ArrowUpRight size={16} />
          </Link>
        </div>
      ) : (
        <div className="pm-activity-replay" data-status={run.status}>
          <small>Run status</small>
          <strong>{run.status === 'completed' ? 'Result ready to review' : statusLabel(run.status)}</strong>
          <progress max={100} value={run.status === 'completed' ? 100 : run.status === 'failed' ? 100 : 55} aria-label="Run progress" />
        </div>
      )}
      <ol className="pm-activity-timeline">
        {run.startedAt && (
          <li>
            <time dateTime={run.startedAt}>{clock.format(new Date(run.startedAt))}</time>
            <div>
              <b>Started run</b>
              <p>{agent?.name || 'An agent'} began work{team?.name ? ` in ${team.name}` : ''}.</p>
            </div>
          </li>
        )}
        {run.error && (
          <li>
            <time>{run.endedAt ? clock.format(new Date(run.endedAt)) : 'Now'}</time>
            <div>
              <b>Run failed</b>
              <p>{run.error}</p>
            </div>
          </li>
        )}
        {outputPreview && (
          <li>
            <time>{run.endedAt ? clock.format(new Date(run.endedAt)) : 'Now'}</time>
            <div>
              <b>{waiting ? 'Latest output' : 'Reported result'}</b>
              <p>{outputPreview}{output && output.length > 300 ? '…' : ''}</p>
            </div>
          </li>
        )}
        {!outputPreview && !run.error && (
          <li>
            <time>{run.endedAt ? clock.format(new Date(run.endedAt)) : 'Now'}</time>
            <div>
              <b>{waiting ? 'Waiting for you' : statusLabel(run.status)}</b>
              <p>{report.isFetching ? 'Checking the reported result…'
                : ['running', 'starting', 'pending'].includes(run.status) ? 'The agent is still working. Review its report when it finishes.'
                  : 'No final reply has been identified yet. Execution history may show what was observed.'}</p>
            </div>
          </li>
        )}
      </ol>
      {files.length > 0 && (
        <div className="pm-activity-files" aria-label="Reported files">
          {files.slice(0, 2).map(group => (
            <div key={group.label}>
              <FileText size={16} aria-hidden="true" />
              <span><strong>{group.label}</strong><small>{group.paths?.length ?? 0} reported {(group.paths?.length ?? 0) === 1 ? 'file' : 'files'}</small></span>
            </div>
          ))}
        </div>
      )}
      <div className="pm-activity-actions">
        <Link className="pm-worlds-button" to={`/activity?run=${encodeURIComponent(run.id)}`}>
          <FileText size={16} />Open run report
        </Link>
        <Link className="pm-worlds-button" data-variant="quiet" to={runDetailPath(run.id)} state={{ workScope: scope }}>
          <Activity size={16} />Execution history
        </Link>
        {run.reportedSummary?.costEstimate != null && (
          <span className="pm-activity-cost">Estimated {formatEstimate(run.reportedSummary.costEstimate)}</span>
        )}
      </div>
    </section>
  )
}

export default function ActivityPage() {
  const { profile, error } = useLocalProfile()
  const roster = useWorldRoster({ includeGraph: false })
  const [params, setParams] = useSearchParams()
  const runId = params.get('run')
  const scope = profile?.scope ?? ''
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('')
  const [teamFilter, setTeamFilter] = useState('')
  const [showAll, setShowAll] = useState(false)

  const query = useInfiniteQuery({
    queryKey: ['world', 'activity', scope],
    enabled: Boolean(profile) && !runId,
    staleTime: 15_000,
    retry: false,
    refetchOnWindowFocus: false,
    initialPageParam: 0,
    queryFn: async ({ pageParam }) => {
      const page = await listRuns({ profileKey: DEFAULT_PROFILE_KEY, limit: PAGE, offset: pageParam })
      return { ...page, next: page.hasMore && page.runs.length ? pageParam + page.runs.length : undefined }
    },
    getNextPageParam: last => last.next,
  })

  const pages = query.data?.pages
  const total = pages?.[pages.length - 1]?.total
  const loaded = useMemo(() => {
    const seen = new Map<string, NonNullable<typeof pages>[number]['runs'][number]>()
    for (const page of pages ?? []) for (const run of page.runs) if (!seen.has(run.id)) seen.set(run.id, run)
    return [...seen.values()]
  }, [pages])
  const needle = search.trim().toLowerCase()
  const rows = loaded.filter(run => {
    if (status && run.status !== status) return false
    if (teamFilter && run.teamId !== teamFilter) return false
    if (!needle) return true
    const agentName = roster.agents.find(agent => agent.id === run.agentId)?.name
    const teamName = roster.teams.find(team => team.id === run.teamId)?.name
    return [run.id, run.tag, run.taskId, run.status, run.agentId, run.teamId, agentName, teamName]
      .filter(Boolean).join(' ').toLowerCase().includes(needle)
  })
  const teamOptions = useMemo(() => roster.teams
    .filter(team => loaded.some(run => run.teamId === team.id))
    .sort((a, b) => a.name.localeCompare(b.name)), [loaded, roster.teams])
  const completed = loaded.filter(run => run.status === 'completed').length
  const failed = loaded.filter(run => run.status === 'failed').length
  const active = loaded.filter(run => ['running', 'pending', 'starting'].includes(run.status)).length
  const statuses = useMemo(() => [...new Set(loaded.map(run => run.status))], [loaded])
  const selectedRun = rows[0] ?? loaded[0]
  const visibleRows = showAll ? rows : rows.slice(0, 6)

  if (runId) {
    return (
      <PageFrame active="activity">
        <div className="pm-worlds-page pm-worlds-page-wide">
          <div className="pm-activity-report">
            <div className="pm-worlds-eyebrow">Activity / Run report</div>
            <h1>Run report</h1>
            <p className="pm-worlds-subtitle">Review the result, evidence and reported usage.</p>
            <div className="pm-activity-card">
              {profile ? <RunReport scope={profile.scope} id={runId} roster={roster} onBack={() => {
                const next = new URLSearchParams(params); next.delete('run'); setParams(next, { replace: true })
              }} /> : <p role="status">Checking local access…</p>}
            </div>
          </div>
        </div>
      </PageFrame>
    )
  }

  return (
    <PageFrame active="activity">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <div className="pm-worlds-eyebrow">Activity / Today</div>
        <h1>While you were away</h1>
        <p className="pm-worlds-subtitle">
          {!loaded.length ? 'Recent runs and reports will appear here.' :
            `${completed} report${completed === 1 ? '' : 's'} ready. ${failed ? `${failed} failed. ` : ''}Review the work or return to a conversation.`}
        </p>
        {error && !profile ? <p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p> :
          !profile ? <p role="status">Checking local access…</p> : (
          <div className="pm-activity-grid">
            <div className="pm-activity-main">
              {selectedRun ? <SelectedRunCard run={selectedRun} scope={scope} roster={roster} /> : (
                total === undefined && !query.isError ? (
                  <section className="pm-activity-card pm-activity-loading" aria-label="Loading recent work" role="status">
                    <span className="pm-skeleton-line" style={{ width: '32%' }} />
                    <span className="pm-skeleton-strip" />
                    <span className="pm-skeleton-strip" />
                    <span className="pm-skeleton-strip" />
                    <span className="sr-only">Loading runs and reports…</span>
                  </section>
                ) : <section className="pm-activity-card pm-activity-empty" aria-label="No recent runs">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><Activity size={21} /></span>
                  <h2>{query.isError ? 'Recent work unavailable' : 'No new runs yet'}</h2>
                  <p>{query.isError ? 'Couldn’t load recent work. Refresh in Recent work to try again.' :
                    'Start a conversation and its runs, output and reports will appear here for review.'}</p>
                  {total !== undefined && !query.isError && (
                    <div className="pm-activity-actions">
                      <Link className="pm-worlds-button" to="/chats"><MessagesSquare size={16} />Open chats</Link>
                      <Link className="pm-worlds-button" data-variant="quiet" to="/connect"><ArrowLeft size={16} />Connect an agent</Link>
                    </div>
                  )}
                </section>
              )}
            </div>
            <aside className="pm-activity-side">
              <section className="pm-activity-card pm-activity-recent" aria-label="Recent work">
                <div className="pm-activity-card-head">
                  <h2>Recent work</h2>
                  <button type="button" className="pm-worlds-button" data-variant="quiet"
                    aria-label="Refresh recent work" disabled={query.isFetching} onClick={() => void query.refetch()}>
                    <RefreshCw size={16} />Refresh
                  </button>
                </div>
                <div className="pm-activity-filters">
                  <label className="pm-worlds-search">
                    <Search size={17} aria-hidden="true" />
                    <input type="search" aria-label="Search loaded runs" placeholder="Search loaded runs"
                      value={search} onChange={event => setSearch(event.target.value)} />
                  </label>
                  <select className="pm-worlds-select" aria-label="Filter loaded runs by status" value={status}
                    onChange={event => setStatus(event.target.value)}>
                    <option value="">All statuses</option>
                    {statuses.map(value => <option key={value} value={value}>{statusLabel(value)}</option>)}
                  </select>
                  {teamOptions.length > 1 && (
                    <select className="pm-worlds-select" aria-label="Filter loaded runs by team" value={teamFilter}
                      onChange={event => setTeamFilter(event.target.value)}>
                      <option value="">All teams</option>
                      {teamOptions.map(team => <option key={team.id} value={team.id}>{team.name}</option>)}
                    </select>
                  )}
                </div>
                {query.isError && !query.isFetchNextPageError ? <p className="pm-worlds-error" role="alert">Couldn’t load recent work. Refresh to try again.</p> :
                  total === undefined ? <div className="pm-activity-list-skeleton" role="status">
                    <span className="pm-skeleton-strip" /><span className="pm-skeleton-strip" /><span className="pm-skeleton-strip" />
                    <span className="sr-only">Loading recent work…</span>
                  </div> :
                  rows.length === 0 ? <div className="pm-worlds-empty">
                    <Activity size={24} aria-hidden="true" />
                    <strong>{loaded.length ? 'No matching runs' : 'No runs yet'}</strong>
                    <p>{loaded.length ? 'Try another search or status.' : 'Runs started from a conversation will show up here.'}</p>
                  </div> : (
                    <ul className="pm-activity-work-list">
                      {visibleRows.map(run => (
                        <li key={run.id} data-selected={selectedRun?.id === run.id ? 'true' : undefined}>
                          <Link to={`/activity?run=${encodeURIComponent(run.id)}`}>
                            <span className="pm-worlds-row-icon" aria-hidden="true"><Activity size={19} /></span>
                            <span className="pm-worlds-row-copy">
                              <strong>{run.tag || 'Heartbeat run'}</strong>
                              <small>{[run.agentId && roster.agents.find(agent => agent.id === run.agentId)?.name, date(run.startedAt)].filter(Boolean).join(' · ') || run.id.slice(0, 8)}</small>
                            </span>
                            <span className="pm-worlds-pill" data-tone={statusTone(run.status)}>{statusLabel(run.status)}</span>
                            <ChevronRight size={18} aria-hidden="true" />
                          </Link>
                        </li>
                      ))}
                    </ul>
                  )}
                {rows.length > 6 && (
                  <button type="button" className="pm-worlds-button" data-variant="quiet" style={{ width: '100%', marginTop: 8 }}
                    onClick={() => setShowAll(value => !value)}>
                    {showAll ? 'Show fewer runs' : `Show all ${rows.length} matching runs`}
                  </button>
                )}
                <div className="pm-activity-list-meta" aria-live="polite">
                  <span>{loaded.length ? `${rows.length} of ${loaded.length} loaded${total && total > loaded.length ? ` · ${total} total` : ''}` : ''}</span>
                  <span>{active ? `${active} in progress` : ''}{active && completed ? ' · ' : ''}{completed ? `${completed} completed` : ''}</span>
                </div>
                {query.hasNextPage && (
                  <button type="button" className="pm-worlds-button" data-variant="quiet" style={{ width: '100%', marginTop: 10 }}
                    disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
                    {query.isFetchingNextPage ? 'Loading older runs…' : 'Load older runs'}
                  </button>
                )}
              </section>

              <section className="pm-activity-card" aria-label="Needs your attention">
                <h2>Needs you</h2>
                <Attention />
              </section>

              <section className="pm-activity-card" aria-label="Next run">
                <h2>Next run</h2>
                <p>Compare machines before launching another job. No messages or files leave this device unless you start a run.</p>
                <div className="pm-activity-actions">
                  <Link className="pm-worlds-button" data-variant="quiet" to="/chats">
                    <ArrowLeft size={16} />Return to chats
                  </Link>
                </div>
              </section>
            </aside>
          </div>
        )}
      </div>
    </PageFrame>
  )
}
