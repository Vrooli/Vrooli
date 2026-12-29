import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { readHistoryPage } from '@/services/runHistory'
import type { RunEvent } from '@/services/heartbeatService'
import './RunTimeline.css'

type Props = { id: string; scope: string; startedAt?: string; endedAt?: string }

const labels = new Map(Object.entries({
  log: 'Log entry', message: 'Message', message_deleted: 'Message removed',
  tool_call: 'Tool request', tool_result: 'Tool result', status: 'Status change',
  metric: 'Usage metric', artifact: 'Reported artifact', error: 'Execution error',
  compaction: 'Context condensed', lifecycle: 'Runner transition',
  goal_status_changed: 'Goal status change', quota: 'Provider quota',
}))

// Keep payloads out of the view and query cache, including unrecognized events.
function summarize({ sequence, timestamp, eventType, data }: RunEvent) {
  const date = new Date(timestamp)
  const status = eventType === 'status' && typeof data.new_status === 'string'
    ? data.new_status.toLowerCase().replace(/^run_status_/, '').replace(/_/g,' ') : undefined
  const role = eventType === 'message' && typeof data.role === 'string' && ['assistant','user','system'].includes(data.role)
    ? data.role : undefined
  const tool = (eventType === 'tool_call' || eventType === 'tool_result') && typeof data.tool_name === 'string'
    && /^[a-z0-9_.:-]{1,80}$/i.test(data.tool_name) ? data.tool_name : undefined
  return {
    sequence,
    time: Number.isFinite(date.getTime()) ? date.toLocaleString() : 'Time unknown',
    label: [labels.get(eventType) ?? 'Other event', status || role || tool].filter(Boolean).join(' · '),
    path: eventType === 'artifact' && typeof data.path === 'string' ? data.path : undefined,
  }
}

async function loadPage(id: string, afterSequence?: number) {
  const { events, last, hasMore, gap } = await readHistoryPage(id, afterSequence)
  if (!events.length && afterSequence !== undefined) throw new Error('Missing event page')
  return { rows: events.map(summarize), next: hasMore ? last : undefined, gap }
}

function TimelinePages({ id, scope, startedAt, endedAt }: Props) {
  const [cursors, setCursors] = useState<number[]>([])
  const after = cursors[cursors.length - 1]
  const query = useQuery({
    queryKey: ['world', 'timeline', scope, id, after],
    queryFn: () => loadPage(id, after),
    gcTime: 0, retry: false, refetchOnWindowFocus: false,
  })
  const page = query.isError ? undefined : query.data
  const next = page?.next
  return <>
    <p>Run record · local time</p>
    <dl>
      {[['Started', startedAt], ['Ended', endedAt]].map(([label, value]) => <div key={label}>
        <dt>{label}</dt><dd>{value && Number.isFinite(Date.parse(value)) ?
          <time dateTime={value}>{new Date(value).toLocaleString()}</time> : 'Unknown'}</dd>
      </div>)}
    </dl>
    <div className="pm-timeline-controls">
      {(cursors.length > 0 || next !== undefined) && <button type="button" disabled={!cursors.length} onClick={() => setCursors(cursors.slice(0, -1))}>Previous</button>}
      <button type="button" disabled={query.isFetching} onClick={() => void query.refetch()}>
        {query.isError ? 'Retry timeline' : 'Refresh timeline'}
      </button>
      {(cursors.length > 0 || next !== undefined) && <button type="button" disabled={next === undefined}
        onClick={() => next !== undefined && setCursors([...cursors, next])}>Next</button>}
    </div>
    {query.isError ? <p role="alert">Couldn’t confirm the events for this run. Retry this page.</p>
      : <p role="status">{query.isFetching ? 'Loading events…' : !page?.rows.length ? 'No events reported. The run record may outlast its event history.'
        : `Page ${cursors.length + 1} · ${page.rows.length} ${page.rows.length === 1 ? 'event' : 'events'}`}</p>}
    {page?.gap && <p role="alert">Some sequence numbers are missing. This timeline may be incomplete.</p>}
    {page?.rows.some(row => row.path) && <p>Artifact paths come from the runner. File contents haven’t been checked.</p>}
    {!!page?.rows.length && <ol aria-label="Run events">
      {page.rows.map(row => <li key={row.sequence}>
        <span>#{row.sequence}</span>
        <div><strong>{row.label}</strong><small>{row.time}</small>
          {row.path && <code><bdi>{row.path}</bdi></code>}
        </div>
      </li>)}
    </ol>}
  </>
}

export function RunTimeline(props: Props) {
  return <TimelineDisclosure key={JSON.stringify([props.scope, props.id])} {...props} />
}

function TimelineDisclosure(props: Props) {
  const [open, setOpen] = useState(false)
  return <section className="pm-timeline">
    <h3><button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
      Timeline <span aria-hidden="true">{open ? '−' : '+'}</span>
    </button></h3>
    {open && <TimelinePages {...props} />}
  </section>
}
