import { AgentHandoff } from '../../agents/AgentHandoff';
import { ownerLabel, processLabel } from '../../monitoring/processEvidence';
import { useEffect, useRef, useState } from 'react';
import { timestampMs } from '@bufbuild/protobuf/wkt';
import { Button } from '@vrooli/react-component-library/Button/2';
import { protoFetch } from '../../../shared/api/apiFetch';
import { parseProcessTimeline } from '../../../shared/api/proto-contracts/metrics-snapshot';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import { formatConsumerBytes } from '../capacityFormat';

type Rank = 'cpu_seconds' | 'rss';
type Timeline = ReturnType<typeof parseProcessTimeline>;
type Query = { rank: Rank; end: number; data?: Timeline; failed?: boolean };

const clock = (ms: number) => new Date(ms).toISOString().slice(11, 19);

async function load(start: number, end: number, rank: Rank, signal: AbortSignal) {
  const params = new URLSearchParams({
    start_utc: new Date(start).toISOString(), end_utc: new Date(end).toISOString(), rank, top: '5',
  });
  const result = await protoFetch('/api/v1/metrics/processes/timeline?' + params.toString(), parseProcessTimeline, { signal });
  // A server that ignored the absolute window must never show live processes as historical.
  if (!result.startUtc || !result.endUtc || timestampMs(result.startUtc) !== start ||
      timestampMs(result.endUtc) !== end || result.rank !== rank) throw new Error('Different sample interval');
  return result;
}

export function HourlyProcesses({ start, end }: { start: number; end: number }) {
  const [query, setQuery] = useState<Query>();
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => { pending.current?.abort(); pending.current = null; }, []);
  async function inspect(rank: Rank) {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setQuery({ rank, end });
    const result = await settleRequestWithDeadline(controller, signal => load(start, end, rank, signal));
    if (pending.current !== controller) return;
    setQuery(result.status === 'fulfilled' ? { rank, end, data: result.value } : { rank, end, failed: true });
  }

  if (end <= start) return null;
  const data = query?.data;
  const cpu = query?.rank === 'cpu_seconds';
  return <section className="hourly-processes" aria-label="Historical processes">
    <h3>Processes during this hour</h3>
    <div className="hourly-actions">
      <Button variant="outline" aria-pressed={cpu} onClick={() => { void inspect('cpu_seconds'); }}>CPU time</Button>
      <Button variant="outline" aria-pressed={query?.rank === 'rss'} onClick={() => { void inspect('rss'); }}>Memory</Button>
    </div>
    <AgentHandoff interval={{ start, end: query?.end ?? end }} />
    {query && <div role="status">
      {query.failed ? 'Couldn’t verify process readings. Select a ranking to retry.' :
        !data ? 'Reading process samples…' : !data.entries.length ? 'No retained process readings in this interval.' :
        <>{clock(start)}–{clock(query.end)} UTC · {cpu ? 'Sampled CPU time' : 'Average resident memory'}</>}
    </div>}
    {data && data.entries.length > 0 && <>
      <ol>
        {data.entries.map((row, index) => <li key={index}>
          <div><strong>{ownerLabel(row.owner)}</strong>
            <small>{processLabel(row.comm) ?? 'Unknown process'}{row.aggregated ? ' · grouped' : row.pid > 0 ? ' · PID ' + String(row.pid) : ''}</small>
          </div>
          <div><b>{cpu ? row.cpuSeconds.toLocaleString(undefined, { maximumFractionDigits: 2 }) + ' s' : formatConsumerBytes(row.rssKb * 1024n)}</b>
            <small>{String(row.sampleCount)} {row.sampleCount === 1n ? 'sample' : 'samples'}</small>
          </div>
        </li>)}
      </ol>
      {data.coveredStart && data.coveredEnd && <p>First and last readings · {clock(timestampMs(data.coveredStart))}–{clock(timestampMs(data.coveredEnd))} UTC</p>}
      <p>Samples can miss short runs. A high rank alone cannot explain a peak.</p>
    </>}
  </section>;
}
