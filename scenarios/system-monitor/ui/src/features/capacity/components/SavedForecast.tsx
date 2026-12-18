import { useState } from 'react';
import { AgentHandoff } from '../../agents/AgentHandoff';
import { Link } from 'react-router-dom';
import { Bookmark, Trash2 } from 'lucide-react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { formatAmountBytes } from '../capacityFormat';
import type { PoolUsage } from '../types';
import './SavedForecast.css';

const key = 'vega.local.ram-forecast.v1';
const hour = 3600000;
type Forecast = { runEnd?: number; issued: number; saved: number; request: number; points: { at: number; room: number | null }[] };
type Point = Pick<PoolUsage['ahead'][number], 'hour' | 'known' | 'room'>;
const label = new Intl.DateTimeFormat(undefined, {weekday:'short', hour:'numeric', minute:'2-digit', timeZoneName:'shortOffset'});
const valid = (n: number) => Number.isSafeInteger(n) && n >= 0;

function readForecast(): Forecast | null {
  try {
    const data = JSON.parse(sessionStorage.getItem(key) ?? 'null') as Forecast | null;
    if (!data || !valid(data.issued) || data.issued > 8.64e15 || !valid(data.saved) || data.saved > 8.64e15 || !valid(data.request) || !Array.isArray(data.points) ||
      !data.points.length || data.points.length > 24 || data.points.some(({at,room},i) =>
        !valid(at) || at > 8.64e15 || (room !== null && !valid(room)) ||
        at !== (data.points[0]?.at ?? NaN) + i * hour)) return null;
    const last = data.points.at(-1);
    if (data.runEnd !== undefined && (!last || !valid(data.runEnd) || data.runEnd <= last.at || data.runEnd > last.at + hour)) return null;
    return data;
  } catch { return null; }
}

export function SaveForecast({ hours, request, observedAt, runEnd }: { runEnd?: number; observedAt?: string; hours: Point[]; request: number }) {
  const [previous, setPrevious] = useState(readForecast);
  const [error, setError] = useState(false);
  function save() {
    const saved = Date.now();
    const issued = observedAt ? Date.parse(observedAt) : saved;
    if (!valid(issued)) { setError(true); return; }
    const snapshot = { issued, saved, request, runEnd, points: hours.map(h => ({at: Date.parse(h.hour), room: h.known ? Number(h.room) : null}))};
    try {
      sessionStorage.setItem(key, JSON.stringify(snapshot));
      setPrevious(snapshot);
      setError(false);
    } catch { setError(true); }
  }
  return <div className="forecast-actions">
    <ActionButton type="button" variant="secondary" onClick={save}><Bookmark size={15} aria-hidden />{previous ? 'Replace saved forecast' : runEnd ? 'Save selected run' : 'Save forecast'}</ActionButton>
    {error ? <span role="alert">Couldn’t save in this tab.</span> : previous
      ? <Link to="/history?period=day">Compare in History →</Link>
      : <small>For this tab only</small>}
  </div>;
}

export function SavedForecast({ pool, observedAt }: { pool?: PoolUsage; observedAt: string }) {
  const [saved, setSaved] = useState(readForecast);
  const [error, setError] = useState(false);
  if (!saved) return null;
  const now = Date.parse(observedAt);
  const recorded = new Map(pool?.recentHours.map(h => [Date.parse(h.hour), h]));
  const rows = saved.points.map(({at,room}) => {
    const h = recorded.get(at);
    const complete = now >= at + hour;
    // Hourly peaks cannot prove what happened inside a fractional hour.
    const partial = at < saved.issued || (saved.runEnd !== undefined && at + hour > saved.runEnd);
    const actual = !partial && complete && h && h.samples > 0n && h.total > 0n
      ? Math.max(0, Number(h.total - h.firmPeak)) : null;
    const missed = actual !== null && room !== null && saved.request > 0 && room >= saved.request && actual < saved.request;
    return {at, room, actual, missed, complete, partial};
  });
  const compared = rows.filter(r => r.actual !== null && r.room !== null).length;
  const missed = rows.filter(r => r.missed).length;
  const start = saved.points[0]?.at;
  const firstMiss = rows.find(r => r.missed);
  function forget() {
    try { sessionStorage.removeItem(key); setSaved(null); }
    catch { setError(true); }
  }
  return <details className="saved-forecast" open>
    <summary>Saved memory forecast · {compared} of {rows.length} hours compared</summary>
    <p>Local forecast from {new Date(saved.issued).toLocaleString()}{saved.request > 0 && ' · ' + formatAmountBytes(saved.request) + ' requested'}</p>
    {saved.runEnd !== undefined && start !== undefined && <div className="forecast-run">
      <span>Planned run</span>
      <bdi>{label.format(start)} – {label.format(saved.runEnd)}</bdi>
    </div>}
    {missed > 0 && <strong>{missed} {missed === 1 ? 'hour had' : 'hours had'} less room than requested despite a favorable forecast.</strong>}
    <p>Recorded room excludes peak memory that couldn’t be reclaimed. Only full hours in the last 24 hours count. Samples can miss peaks.</p>
    <div className="forecast-scroll" tabIndex={0} role="region" aria-label="Hourly forecast comparison">
      <table><thead><tr><th>Local hour</th><th>Forecast</th><th>Recorded</th></tr></thead>
        <tbody>{rows.map(r => <tr key={r.at}>
          <th scope="row">{label.format(r.at)}</th>
          <td>{r.room === null ? 'Unknown' : formatAmountBytes(r.room)}</td>
          <td>{r.actual === null ? r.partial ? 'Partial' : r.complete ? 'No sample' : 'Pending' : formatAmountBytes(r.actual)}{r.missed && <b> · Short</b>}</td>
        </tr>)}</tbody>
      </table>
    </div>
    {firstMiss && <div className="forecast-review">
      <span>First shortfall · {label.format(firstMiss.at)}</span>
      <AgentHandoff triggerLabel="Ask an agent" interval={{ start: firstMiss.at, end: firstMiss.at + hour }} />
    </div>}
    <ActionButton type="button" variant="secondary" onClick={forget}><Trash2 size={14} aria-hidden />Forget forecast</ActionButton>
    {error && <span role="alert">Couldn’t remove the saved forecast.</span>}
  </details>;
}
