/**
 * RunInfoTab - Run metadata display tab.
 *
 * Displays run info in grouped card sections:
 * - Status Overview (badge, duration, timestamps)
 * - Execution Details (tag, profile, session ID, run ID)
 * - Error Card (conditional, red-bordered)
 */

import { useState, useEffect } from 'react'
import { Clock, Timer, Tag, Key, Calendar, Hash, AlertCircle, ExternalLink, Loader2, Users } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { cn } from '@/lib/utils'
import { getRunDetails, retryRun, type RunDetails } from '@/services/heartbeatService'
import { CopyButton } from '@/components/shared/EventsDisplay'
import { useNotifications } from '@/lib/notifications'
import { useTeamEditorStore } from '@/hooks/useTeamEditorStore'
import { teamDetailPath } from '@/app/routes/route-paths'

interface RunInfoTabProps {
  runId: string
  className?: string
}

const STATUS_STYLES: Record<string, { bg: string; text: string; border: string }> = {
  completed: { bg: 'bg-app-success/15', text: 'text-app-success', border: 'border-app-success/30' },
  running: { bg: 'bg-app-warning/15', text: 'text-app-warning', border: 'border-app-warning/30' },
  failed: { bg: 'bg-app-danger/15', text: 'text-app-danger', border: 'border-app-danger/30' },
  cancelled: { bg: 'bg-app-surface/15', text: 'text-app-muted-foreground', border: 'border-app-border/30' },
  pending: { bg: 'bg-app-primary/15', text: 'text-app-primary', border: 'border-app-primary/30' },
}

const STATUS_DOT: Record<string, string> = {
  completed: 'bg-app-success',
  running: 'bg-app-warning animate-pulse',
  failed: 'bg-app-danger',
  cancelled: 'bg-app-surface-muted',
  pending: 'bg-app-primary',
}

function formatTimestamp(iso?: string): string {
  if (!iso) return 'Unknown'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

function computeDuration(startedAt?: string, endedAt?: string): string | null {
  if (!startedAt) return null
  const start = new Date(startedAt).getTime()
  if (Number.isNaN(start)) return null
  const end = endedAt ? new Date(endedAt).getTime() : Date.now()
  if (Number.isNaN(end)) return null
  const diffMs = end - start
  if (diffMs < 0) return null
  const secs = Math.floor(diffMs / 1000)
  const mins = Math.floor(secs / 60)
  const hrs = Math.floor(mins / 60)
  if (hrs > 0) return `${hrs}h ${mins % 60}m ${secs % 60}s`
  if (mins > 0) return `${mins}m ${secs % 60}s`
  return `${secs}s`
}

function truncateId(id: string, chars = 8): string {
  if (id.length <= chars + 3) return id
  return `${id.slice(0, chars)}...`
}

export function RunInfoTab({ runId, className }: RunInfoTabProps) {
  const toast = useNotifications()
  const navigate = useNavigate()
  const [runDetails, setRunDetails] = useState<RunDetails | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [elapsed, setElapsed] = useState('')
  const [retrying, setRetrying] = useState(false)
  const [agentManagerUiUrl, setAgentManagerUiUrl] = useState<string | null>(null)

  // Resolve agent-manager UI URL via embedded proxy
  useEffect(() => {
    let cancelled = false
    fetch(`/embedded/${encodeURIComponent('agent-manager')}/external-url`)
      .then((res) => (res.ok ? res.json() : null))
      .then((data: { url?: string } | null) => {
        if (!cancelled && data?.url) {
          setAgentManagerUiUrl(data.url)
        }
      })
      .catch(() => { /* agent-manager not available */ })
    return () => { cancelled = true }
  }, [])

  // Fetch run details
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)

    void (async () => {
      try {
        const details = await getRunDetails(runId)
        if (controller.signal.aborted) return
        setRunDetails(details)
      } catch (err) {
        if (controller.signal.aborted) return
        setError(err instanceof Error ? err.message : 'Failed to load run details')
      } finally {
        if (!controller.signal.aborted) setLoading(false)
      }
    })()

    return () => controller.abort()
  }, [runId])

  // Live elapsed time ticker
  const isRunning = runDetails?.status === 'running'
  const startedAt = runDetails?.startedAt

  useEffect(() => {
    if (!isRunning || !startedAt) return
    const tick = () => setElapsed(computeDuration(startedAt) ?? '')
    tick()
    const interval = setInterval(tick, 1000)
    return () => clearInterval(interval)
  }, [isRunning, startedAt])

  if (loading) {
    return (
      <div className={cn('flex items-center justify-center py-12', className)}>
        <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (error) {
    return <p className={cn('text-sm text-destructive py-4', className)}>{error}</p>
  }

  const status = runDetails?.status ?? 'unknown'
  const styles = STATUS_STYLES[status] ?? { bg: 'bg-app-surface/15', text: 'text-app-muted-foreground', border: 'border-app-border/30' }
  const duration = isRunning ? elapsed : computeDuration(startedAt, runDetails?.endedAt)
  const canRetry = runDetails?.actions?.canRetry ?? !!runDetails?.error

  const handleRetry = async () => {
    if (!runDetails?.id) return
    setRetrying(true)
    try {
      const result = await retryRun(runDetails.id)
      toast({
        title: 'Retry triggered',
        description: result.runId ? `Started run ${truncateId(result.runId, 12)}` : undefined,
        variant: 'success',
      })
    } catch (err) {
      toast({
        title: 'Failed to retry run',
        description: err instanceof Error ? err.message : 'Unknown error',
        variant: 'destructive',
      })
    } finally {
      setRetrying(false)
    }
  }

  return (
    <div className={cn('space-y-4', className)}>
      {/* Status Overview */}
      <section className="bg-muted/30 rounded-lg p-4">
        <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Status Overview</h4>
        <div className="flex items-center gap-3 mb-3">
          <span className={cn('inline-flex items-center gap-2 px-3 py-1 rounded-full text-sm font-medium border', styles.bg, styles.text, styles.border)}>
            <span className={cn('inline-block h-2 w-2 rounded-full flex-shrink-0', STATUS_DOT[status] ?? 'bg-app-surface-muted')} />
            <span className="capitalize">{status}</span>
          </span>
        </div>
        {duration && (
          <div className="mb-3">
            <div className="flex items-center gap-2 text-muted-foreground mb-1">
              <Timer className="h-3.5 w-3.5" />
              <span className="text-xs">Duration</span>
            </div>
            <p className={cn('text-2xl font-semibold tabular-nums', isRunning && 'text-app-warning')}>
              {duration}
              {isRunning && <span className="text-sm font-normal ml-1.5 text-app-warning/70">(running)</span>}
            </p>
          </div>
        )}
        <div className="grid gap-1.5 text-sm">
          <div className="flex items-center gap-2 text-muted-foreground">
            <Clock className="h-3.5 w-3.5" />
            <span className="text-xs min-w-[52px]">Started</span>
            <span className="text-foreground text-xs">{formatTimestamp(startedAt)}</span>
          </div>
          {runDetails?.endedAt && (
            <div className="flex items-center gap-2 text-muted-foreground">
              <Clock className="h-3.5 w-3.5" />
              <span className="text-xs min-w-[52px]">Ended</span>
              <span className="text-foreground text-xs">{formatTimestamp(runDetails.endedAt)}</span>
            </div>
          )}
        </div>
      </section>

      {/* Execution Details */}
      <section className="bg-muted/30 rounded-lg p-4">
        <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-3">Execution Details</h4>
        <dl className="grid gap-2.5">
          {runDetails?.teamId && runDetails.agentId && (
            <div className="flex items-center gap-3">
              <Users className="h-4 w-4 text-muted-foreground" />
              <dt className="text-xs text-muted-foreground min-w-[72px]">Source</dt>
              <dd className="text-sm">
                <button
                  type="button"
                  onClick={() => {
                    const teamId = runDetails?.teamId // eslint-disable-line @typescript-eslint/no-unnecessary-condition -- runDetails can be null at click time
                    const agentId = runDetails?.agentId // eslint-disable-line @typescript-eslint/no-unnecessary-condition -- runDetails can be null at click time
                    if (teamId && agentId) {
                      navigate(teamDetailPath(teamId, { tab: 'members', member: agentId }))
                      useTeamEditorStore.getState().setSelectedMemberId(agentId)
                    }
                  }}
                  className="text-app-primary hover:text-app-primary transition-colors cursor-pointer"
                >
                  {runDetails.teamId} / {runDetails.agentId}
                </button>
              </dd>
            </div>
          )}
          {runDetails?.tag && (
            <div className="flex items-center gap-3">
              <Tag className="h-4 w-4 text-muted-foreground" />
              <dt className="text-xs text-muted-foreground min-w-[72px]">Tag</dt>
              <dd className="text-sm font-mono">{runDetails.tag}</dd>
            </div>
          )}
          {runDetails?.profileId && (
            <div className="flex items-center gap-3">
              <Key className="h-4 w-4 text-muted-foreground" />
              <dt className="text-xs text-muted-foreground min-w-[72px]">Profile</dt>
              <dd className="text-sm font-mono">{runDetails.profileId}</dd>
            </div>
          )}
          {runDetails?.sessionId && (
            <div className="flex items-center gap-3">
              <Calendar className="h-4 w-4 text-muted-foreground" />
              <dt className="text-xs text-muted-foreground min-w-[72px]">Session</dt>
              <dd className="text-sm flex items-center gap-1.5">
                <span className="font-mono text-xs" title={runDetails.sessionId}>
                  {truncateId(runDetails.sessionId)}
                </span>
                <CopyButton text={runDetails.sessionId} />
              </dd>
            </div>
          )}
          <div className="flex items-center gap-3">
            <Hash className="h-4 w-4 text-muted-foreground" />
            <dt className="text-xs text-muted-foreground min-w-[72px]">Run ID</dt>
            <dd className="text-sm flex items-center gap-1.5">
              <span className="font-mono text-xs" title={runDetails?.id}>
                {runDetails?.id ? truncateId(runDetails.id) : 'N/A'}
              </span>
              {runDetails?.id && <CopyButton text={runDetails.id} />}
            </dd>
          </div>
          {runDetails?.id && agentManagerUiUrl && (
            <div className="flex items-center gap-3">
              <ExternalLink className="h-4 w-4 text-muted-foreground" />
              <a
                href={`${agentManagerUiUrl}/runs/${runDetails.id}`}
                target="_blank"
                rel="noopener noreferrer"
                className="text-xs text-app-primary hover:text-app-primary transition-colors"
              >
                View in Agent Manager
              </a>
            </div>
          )}
        </dl>
      </section>

      {/* Error Card */}
      {runDetails?.error && (
        <section className="bg-app-danger/10 border border-app-danger/30 rounded-lg p-4">
          <div className="flex items-center gap-2 mb-2">
            <AlertCircle className="h-4 w-4 text-app-danger" />
            <h4 className="text-xs font-semibold uppercase tracking-wider text-app-danger">Error</h4>
            <div className="ml-auto flex items-center gap-2">
              <button
                type="button"
                onClick={() => void handleRetry()}
                disabled={!canRetry || retrying}
                className={cn(
                  'px-2.5 py-1 text-xs rounded-md border transition-colors',
                  canRetry && !retrying
                    ? 'border-app-danger/40 text-app-danger hover:bg-app-danger/20'
                    : 'border-app-danger/40 text-app-danger/60 cursor-not-allowed'
                )}
              >
                {retrying ? 'Retrying...' : 'Retry'}
              </button>
              <CopyButton text={runDetails.error} />
            </div>
          </div>
          <p className="text-sm text-app-danger whitespace-pre-wrap font-mono">{runDetails.error}</p>
        </section>
      )}
    </div>
  )
}
