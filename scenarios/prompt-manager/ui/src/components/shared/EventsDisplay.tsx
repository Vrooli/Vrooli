/**
 * EventsDisplay - Reusable event stream renderer for run events.
 *
 * Supports:
 * - Self-fetching mode (fetches via readHistoryPage when no events prop provided)
 * - Pass-through mode (renders provided events directly)
 * - Live polling (3s interval when live=true)
 * - Auto-scroll with pause-on-scroll
 * - Filter by event types
 * - Text search filtering
 */

import { useState, useEffect, useRef, useCallback, useMemo } from 'react'
import { copyToClipboard } from '@/lib/clipboard'
import { Loader2, ChevronDown, ChevronRight, Copy, Check } from 'lucide-react'
import { MarkdownRenderer } from '@/components/markdown/MarkdownRenderer'
import { readHistoryPage } from '@/services/runHistory'
import type { RunEvent } from '@/services/heartbeatService'
import { cn } from '@/lib/utils'

// ============================================================================
// Helpers
// ============================================================================

/** Safely stringify an unknown value for display. */
function str(v: unknown, fallback = ''): string {
  if (v == null) return fallback
  if (typeof v === 'string') return v
  if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  return JSON.stringify(v)
}

// ============================================================================
// CopyButton
// ============================================================================

/** Copy-to-clipboard button with check feedback. */
export function CopyButton({ text, label, className }: { text: string; label?: string; className?: string }) {
  const [copied, setCopied] = useState(false)
  const handleCopy = useCallback(() => {
    void copyToClipboard(text).then(() => {
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    })
  }, [text])
  return (
    <button
      type="button"
      onClick={handleCopy}
      className={cn(
        'inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-app-muted-foreground transition-colors',
        className,
      )}
      title={label ?? 'Copy'}
    >
      {copied ? <Check className="h-3 w-3 text-app-success" /> : <Copy className="h-3 w-3" />}
      {label && <span>{copied ? 'Copied' : label}</span>}
    </button>
  )
}

// ============================================================================
// Event Type Components
// ============================================================================

export function EventRow({ event }: { event: RunEvent }) {
  if (event.raw && !event.payloadType) return <GenericEvent event={event} />
  if (event.payloadType && event.payloadType !== 'data' && event.payloadType !== event.eventType) {
    return <GenericEvent event={event} />
  }
  switch (event.eventType) {
    case 'message':
      return <MessageEvent event={event} />
    case 'tool_call':
      return <ToolCallEvent event={event} />
    case 'tool_result':
      return <ToolResultEvent event={event} />
    case 'status':
      return <StatusEvent event={event} />
    case 'metric':
      return <MetricEvent event={event} />
    case 'log':
      return <LogEvent event={event} />
    case 'error':
      return <ErrorEvent event={event} />
    default:
      return <GenericEvent event={event} />
  }
}

export function MessageEvent({ event }: { event: RunEvent }) {
  const role = str(event.data.role, 'unknown')
  const content = str(event.data.content)
  return (
    <div className="rounded-lg bg-app-surface/50 p-3">
      <div className="flex items-center justify-between">
        <span className={cn(
          'text-[10px] font-semibold uppercase tracking-wider',
          role === 'assistant' ? 'text-app-primary' : 'text-app-muted-foreground',
        )}>
          {role}
        </span>
        <CopyButton text={content} />
      </div>
      <div className="text-sm text-app-muted-foreground mt-1">
        <MarkdownRenderer content={content} />
      </div>
    </div>
  )
}

export function ToolCallEvent({ event }: { event: RunEvent }) {
  const [open, setOpen] = useState(false)
  const toolName = str(event.data.tool_name ?? event.data.name, 'tool')
  const input = event.data.input ?? event.data.arguments
  return (
    <div className="rounded-lg border border-app-warning/20 bg-app-warning/5 p-3">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex items-center gap-2 w-full text-left"
      >
        {open ? <ChevronDown className="h-3 w-3 text-app-warning" /> : <ChevronRight className="h-3 w-3 text-app-warning" />}
        <span className="text-xs font-medium bg-app-warning/20 text-app-warning px-1.5 py-0.5 rounded">{toolName}</span>
        <span className="text-[10px] text-muted-foreground">tool call</span>
      </button>
      {open && input != null && (
        <pre className="text-xs text-app-muted-foreground mt-2 overflow-x-auto whitespace-pre-wrap font-mono bg-app-surface/50 p-2 rounded">
          {typeof input === 'string' ? input : JSON.stringify(input, null, 2)}
        </pre>
      )}
    </div>
  )
}

export function ToolResultEvent({ event }: { event: RunEvent }) {
  const [open, setOpen] = useState(false)
  const success = event.data.success === true && !event.data.error
  const failed = event.data.success === false || !!event.data.error
  const output = event.data.output ?? event.data.result ?? event.data.content
  return (
    <div className={cn(
      'rounded-lg border p-3',
      success ? 'border-app-success/20 bg-app-success/5'
        : failed ? 'border-app-danger/20 bg-app-danger/5' : 'border-app-border/20 bg-app-surface/5',
    )}>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex items-center gap-2 w-full text-left"
      >
        {open ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
        <span className={cn('text-xs font-medium', success ? 'text-app-success' : failed ? 'text-app-danger' : 'text-muted-foreground')}>
          {success ? 'Success' : failed ? 'Failed' : 'Outcome unknown'}
        </span>
        <span className="text-[10px] text-muted-foreground">tool result</span>
      </button>
      {open && output != null && (
        <pre className="text-xs text-app-muted-foreground mt-2 overflow-x-auto whitespace-pre-wrap font-mono bg-app-surface/50 p-2 rounded">
          {typeof output === 'string' ? output : JSON.stringify(output, null, 2)}
        </pre>
      )}
    </div>
  )
}

export function StatusEvent({ event }: { event: RunEvent }) {
  const status = str(event.data.status ?? event.data.new_status)
  const from = str(event.data.from_status ?? event.data.old_status)
  return (
    <div className="flex justify-center py-1">
      <span className="text-xs bg-app-surface text-app-muted-foreground px-3 py-1 rounded-full">
        {from ? `${from} → ${status}` : status}
      </span>
    </div>
  )
}

export function MetricEvent({ event }: { event: RunEvent }) {
  const entries = Object.entries(event.data).filter(([k]) => k !== 'type')
  return (
    <div className="text-xs text-muted-foreground px-3 py-1 flex gap-4 flex-wrap">
      {entries.map(([k, v]) => (
        <span key={k}><span className="text-app-muted-foreground">{k}:</span> {str(v)}</span>
      ))}
    </div>
  )
}

export function LogEvent({ event }: { event: RunEvent }) {
  const level = str(event.data.level, 'info')
  const message = str(event.data.message ?? event.data.content)
  return (
    <div className={cn(
      'font-mono text-xs px-3 py-1.5 rounded',
      level === 'error' && 'text-app-danger bg-app-danger/5',
      level === 'warn' && 'text-app-warning bg-app-warning/5',
      (level === 'info' || level !== 'error' && level !== 'warn') && 'text-app-muted-foreground',
    )}>
      {message}
    </div>
  )
}

export function ErrorEvent({ event }: { event: RunEvent }) {
  const message = str(event.data.message ?? event.data.error, 'Unknown error')
  return (
    <div className="rounded-lg border border-app-danger/30 bg-app-danger/10 p-3">
      <p className="text-sm text-app-danger font-medium">{message}</p>
    </div>
  )
}

export function GenericEvent({ event }: { event: RunEvent }) {
  return (
    <div className="text-xs text-muted-foreground px-3 py-1">
      <span className="text-app-muted-foreground">[{event.eventType}]</span>{' '}
      {JSON.stringify(event.data)}
    </div>
  )
}

// ============================================================================
// EventsDisplay Component
// ============================================================================

interface EventsDisplayProps {
  /** Run ID to fetch events for (required for self-fetching mode) */
  runId?: string
  /** When true, poll for new events every 3s */
  live?: boolean
  /** Pass events directly instead of self-fetching */
  events?: RunEvent[]
  /** Filter to specific event types */
  filterTypes?: RunEvent['eventType'][]
  /** Text search query to filter events */
  searchQuery?: string
  /** Additional CSS class */
  className?: string
  /** Error context shown when no events exist */
  errorMessage?: string
  /** Show live/header controls above the list */
  showHeader?: boolean
  /** Emits filtered events currently rendered in the list */
  onFilteredEventsChange?: (events: RunEvent[]) => void
}

export function EventsDisplay(props: EventsDisplayProps) {
  return <EventList key={props.events ? 'external' : 'run:' + (props.runId ?? '')} {...props} />
}

function EventList({
  runId,
  live,
  events: externalEvents,
  filterTypes,
  searchQuery,
  className,
  errorMessage,
  showHeader = true,
  onFilteredEventsChange,
}: EventsDisplayProps) {
  const [fetchedEvents, setFetchedEvents] = useState<RunEvent[]>([])
  const [loading, setLoading] = useState(!externalEvents)
  const [error, setError] = useState<string | null>(null)
  const [autoScroll, setAutoScroll] = useState(true)
  const listRef = useRef<HTMLDivElement>(null)
  const cursor = useRef<number | undefined>(undefined)
  const [hasMore, setMore] = useState(false)
  const [gap, setGap] = useState(false)
  const [revision, reload] = useState(0)
  const selfFetching = !externalEvents && !!runId

  // One outstanding read at a time. Reaching a page boundary pauses polling
  // until the reader requests more, including when a filter hides this page.
  useEffect(() => {
    if (!selfFetching) return
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | undefined
    async function read(id: string) {
      try {
        const page = await readHistoryPage(id, cursor.current, 100)
        if (cancelled) return
        cursor.current = page.last
        if (page.events.length) setFetchedEvents(existing => existing.concat(page.events))
        if (page.gap) setGap(true)
        setError(null)
        setMore(page.hasMore)
        if (live && !page.hasMore) timer = setTimeout(() => void read(id), 3000)
      } catch {
        if (cancelled) return
        cursor.current = undefined
        setFetchedEvents([])
        setGap(false)
        setMore(false)
        setError('Could not verify this run’s events.')
      } finally {
        if (!cancelled) setLoading(false)
      }
    }
    void read(runId)
    return () => { cancelled = true; clearTimeout(timer) }
  }, [runId, selfFetching, live, revision])

  const load = () => {
    setLoading(true)
    reload(previous => previous + 1)
  }
  const nextPage = hasMore && <button type="button" className="min-h-11 font-semibold"
    disabled={loading} onClick={load}>{loading ? 'Loading events…' : 'Load more events'}</button>

  // Auto-scroll to bottom on new events
  const allEvents = externalEvents ?? fetchedEvents
  useEffect(() => {
    if (autoScroll && listRef.current) {
      listRef.current.scrollTop = listRef.current.scrollHeight
    }
  }, [allEvents, autoScroll])

  // Pause auto-scroll if user scrolls up
  const handleScroll = useCallback(() => {
    if (!listRef.current) return
    const { scrollTop, scrollHeight, clientHeight } = listRef.current
    setAutoScroll(scrollHeight - scrollTop - clientHeight < 40)
  }, [])

  const filteredEvents = useMemo(() => {
    if (!filterTypes?.length && !searchQuery) return allEvents
    const q = searchQuery?.toLowerCase()
    return allEvents.filter(event =>
      (!filterTypes?.length || filterTypes.includes(event.eventType)) &&
      (!q || event.eventType.toLowerCase().includes(q) || JSON.stringify(event.data).toLowerCase().includes(q)))
  }, [allEvents, filterTypes, searchQuery])

  useEffect(() => {
    onFilteredEventsChange?.(filteredEvents)
  }, [filteredEvents, onFilteredEventsChange])

  if (loading && !allEvents.length) {
    return (
      <div className={cn('flex items-center justify-center py-12', className)}>
        <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
      </div>
    )
  }

  if (error) {
    return <div className={className}><p role="alert">{error}</p><button type="button" onClick={load}>Retry events</button></div>
  }

  if (!filteredEvents.length && allEvents.length) return <div className={className}>
    <p>No loaded events match these filters.</p>{nextPage}
  </div>

  if (filteredEvents.length === 0) {
    return (
      <div className={cn('py-4 space-y-3', className)}>
        <p className="text-sm text-muted-foreground">No events recorded for this run.</p>
        {errorMessage && (
          <div className="rounded-lg border border-app-danger/30 bg-app-danger/10 p-3">
            <p className="text-xs font-semibold uppercase tracking-wider text-app-danger mb-1">Execution Error</p>
            <p className="text-sm text-app-danger whitespace-pre-wrap">{errorMessage}</p>
          </div>
        )}
        {!errorMessage && !live && (
          <p className="text-xs text-muted-foreground/70">
            The run may have failed before producing events. Check the Recent Heartbeats section for error details.
          </p>
        )}
      </div>
    )
  }

  return (
    <div className={className}>
      {showHeader && (
        <div className="flex items-center justify-between mb-4">
          {live ? (
            <div className="flex items-center gap-2">
              <span className="relative flex h-2.5 w-2.5">
                <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-app-success opacity-75" />
                <span className="relative inline-flex rounded-full h-2.5 w-2.5 bg-app-success" />
              </span>
              <span className="text-xs font-medium text-app-success">Live</span>
            </div>
          ) : <div />}
          <CopyButton
            text={JSON.stringify(filteredEvents, null, 2)}
            label="Copy JSON"
            className="px-2 py-1 rounded bg-app-surface hover:bg-app-surface"
          />
        </div>
      )}

      {gap && <p role="status">Some event sequence numbers are missing.</p>}
      {/* Event list */}
      <div
        ref={listRef}
        onScroll={handleScroll}
        className="space-y-2 max-h-[65vh] overflow-y-auto pr-1"
      >
        {filteredEvents.map((event) => (
          <EventRow key={event.id || `${event.runId}-${event.sequence}`} event={event} />
        ))}
      </div>
      {nextPage}
    </div>
  )
}
