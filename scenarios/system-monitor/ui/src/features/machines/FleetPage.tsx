import { cleanupState, linkedTerms, providerLabel, useRentalClock } from './rentalDeadlines';
import { RentalSummary, RentalTerms } from './RentalTerms';
import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, CalendarClock, Monitor, RefreshCw, Server, ShieldCheck } from 'lucide-react';
import { ActionButton } from '../../shared/components/ActionButton';
import { isApiError, toApiError } from '../../shared/api/apiFetch';
import { useTheme } from '../../shared/theme/ThemeProvider';
import type { Machine } from '../../types';
import { trendSegments } from '../monitoring/components/trendSegments';
import { TrendLine } from '../monitoring/components/TrendLine';
import { SignalMotion } from '../monitoring/motion/SignalMotion';
import { grantMachineMonitorAccess } from './api';
import { describeMachine, readingBinding, sortMachinesForPicker } from './presence';
import { loadPage, pageSize, snapshot, windowSeconds, type Timeline } from './fleet';
import './FleetPage.css';

interface Props {
  machines: Machine[];
  discovery: 'loading' | 'ready' | 'error';
  refresh: () => void;
  link?: () => void;
  pendingRequests?: number;
  onRent?: () => void;
}
const clock = (at: number) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const pct = (value?: number) => value === undefined ? '—' : String(Math.round(value)) + '%';
const errorText = (error: unknown) => isApiError(error) ? toApiError(error).error : error instanceof Error ? error.message : 'The machine action could not be completed.';

export default function FleetPage({ machines, discovery, refresh, link, pendingRequests = 0, onRent }: Props) {
  const [index, setIndex] = useState(0);
  const [grantingID, setGrantingID] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const pages = Math.ceil(machines.length / pageSize);
  const page = Math.max(0, Math.min(index, pages - 1));
  const now = useRentalClock(machines);
  const ordered = sortMachinesForPicker(machines);
  const elsewhere = ordered.flatMap((machine, i) => {
    const target = Math.floor(i / pageSize);
    if (target === page) return [];
    const due = linkedTerms(machine)?.cleanup_due_at;
    const state = cleanupState(due, now);
    return due && (state === 'soon' || state === 'overdue')
      ? [{ name: machine.name, target, deadline: Date.parse(due), state }] : [];
  }).sort((a, b) => a.deadline - b.deadline)[0];
  const visible = ordered.slice(page * pageSize, (page + 1) * pageSize);
  const localBridgeOffline = machines.some(machine => !machine.id && machine.bridge && !(machine.bridge.online && machine.bridge.heartbeat_fresh));
  const key = JSON.stringify(visible.map(m => [m.id, readingBinding(m)]));
  const grant = async (machine: Machine) => {
    if (!machine.id) return;
    setGrantingID(machine.id);
    setActionError(null);
    try {
      await grantMachineMonitorAccess(machine.id);
      refresh();
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setGrantingID(null);
    }
  };
  return <section className="fleet" aria-label="Fleet">
    <div className="fleet-kicker">Vega / Machines</div>
    <div className="fleet-title">
      <h1>Your fleet</h1>
      <ActionButton variant="secondary" type="button" onClick={refresh} disabled={discovery === 'loading'}><span className="fleet-label"><RefreshCw size={15} />Refresh</span></ActionButton>
    </div>
    <p>10-minute RAM trends · Local time</p>
    <div className="fleet-actions fleet-tools">
      <Link to="/plan" className="fleet-primary"><CalendarClock size={16} />Find capacity</Link>
      {onRent && <ActionButton variant="secondary" type="button" onClick={onRent}>
        <span className="fleet-label"><Server size={16} />Rent a machine</span>
      </ActionButton>}
      {link && <ActionButton variant="secondary" type="button" onClick={link}>
        <span className="fleet-label">
          <Monitor size={16} />Switch or link
          {pendingRequests > 0 && <span className="fleet-pending">{pendingRequests} waiting</span>}
        </span>
      </ActionButton>}
    </div>
    {actionError && <p role="alert" className="fleet-error">{actionError}</p>}
    {localBridgeOffline && <p role="status" className="fleet-warning">Vrooli Bridge is offline. Linked machines and approvals return when it reconnects. Refresh to check again.</p>}
    {discovery === 'ready' && <RentalSummary machines={machines} />}
    {discovery === 'ready' && elsewhere && <div className="fleet-actions">
      <span role="status">{elsewhere.state === 'overdue' ? 'Cleanup overdue' : 'Cleanup within 30 minutes'} · {elsewhere.name}</span>
      <ActionButton type="button" onClick={() => { setIndex(elsewhere.target); }}>View rental</ActionButton>
    </div>}
    {discovery === 'error' && visible[0]?.remote_unavailable && <p role="status">Showing this machine only. Refresh to check linked machines and rentals.</p>}
    {(discovery === 'ready' || (discovery === 'error' && visible[0]?.remote_unavailable)) && visible.length ? <FleetSnapshot
      key={key} machines={visible} refresh={refresh} grantingID={grantingID} onGrant={grant} /> :
      <p role="status">{discovery === 'loading' ? 'Checking machines…' : 'Machine list unavailable. Refresh to try again.'}</p>}
    {pages > 1 && <div className="fleet-actions">
      <ActionButton type="button" disabled={!page} onClick={() => { setIndex(page - 1); }}>Previous</ActionButton>
      <span>Page {page + 1} of {pages}</span>
      <ActionButton type="button" disabled={page + 1 >= pages} onClick={() => { setIndex(page + 1); }}>Next</ActionButton>
    </div>}
  </section>;
}

function FleetSnapshot({ machines, refresh, grantingID, onGrant }: {
  machines: Machine[];
  refresh: () => void;
  grantingID: string | null;
  onGrant: (machine: Machine) => Promise<void>;
}) {
  const [targets] = useState(machines);
  const [results, setResults] = useState(new Map<string, Timeline | null>());
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const cancel = loadPage(targets, (id, data) => {
      setNow(Date.now());
      setResults(previous => new Map(previous).set(id, data));
    });
    const timer = window.setInterval(() => { setNow(Date.now()); }, 15_000);
    return () => { cancel(); window.clearInterval(timer); };
  }, [targets]);
  const cards = machines.map(machine => {
    const data = results.get(machine.id);
    return { machine, failed: data === null, sample: data ? snapshot(data, now) : undefined };
  });
  const times = cards.flatMap(card => card.sample?.times ?? []);
  const skew = Math.ceil((Math.max(...times) - Math.min(...times)) / 1000);
  return <>
    {cards.filter(card => card.sample?.times.length).length > 1 && <p className="fleet-alignment" role="status">
      {skew > 60 ? 'Readings are over a minute apart. Refresh before comparing.' :
        skew ? 'Readings within ' + String(skew) + ' s of each other' : 'Same observation time'}
    </p>}
    <div className="fleet-grid">{cards.map(card => <FleetCard key={card.machine.id} {...card} now={now}
      refresh={refresh} granting={grantingID === card.machine.id} onGrant={onGrant} />)}</div>
  </>;
}

function FleetCard({ machine, sample, failed, now, refresh, granting, onGrant }: {
  machine: Machine; sample?: ReturnType<typeof snapshot>; failed: boolean; now: number;
  refresh: () => void; granting: boolean; onGrant: (machine: Machine) => Promise<void>;
}) {
  const { motionEnabled } = useTheme();
  const presence = describeMachine(machine);
  const blocked = Boolean(machine.id && !readingBinding(machine));
  const needsAccess = Boolean(machine.id && machine.dispatchable && machine.heartbeat_fresh &&
    (machine.read_access === false || (machine.read_access === undefined && !readingBinding(machine))));
  const unreachable = Boolean(machine.id && (!machine.dispatchable || !machine.heartbeat_fresh));
  const rental = linkedTerms(machine);
  const ram = sample?.ram?.value;
  const cpu = sample?.cpu?.value;
  const oldest = Math.min(...(sample?.times ?? []));
  const stale = now - oldest > 90_000;
  const status = blocked
    ? unreachable ? (machine.status.includes('REVOKED') ? 'Revoked' : 'Offline') : 'Access needed'
    : failed ? 'Unavailable' : !sample ? 'Checking' : !sample.times.length ? 'No readings'
    : stale ? 'Older snapshot' : sample.times.length < 2 ? 'Partial'
    : ram !== undefined && ram >= 85 ? 'Memory high'
    : cpu !== undefined && cpu >= 85 ? 'CPU high' : 'Healthy';
  const segments = sample && trendSegments(sample.series, now - windowSeconds * 1000, now, sample.interval);
  const readable = Boolean(sample?.times.length) && !blocked;
  const series = sample?.series ?? [];
  const first = series[0];
  const last = series.at(-1);
  const spanMinutes = first && last ? Math.max(0, Math.round((Date.parse(last.timestamp) - Date.parse(first.timestamp)) / 60_000)) : 0;
  const hasGap = series.slice(1).some(point => point.gapBefore);
  const delta = first && last ? Math.round(last.value - first.value) : 0;
  const trend = readable && series.length >= 2 && spanMinutes >= 1 && !hasGap
    ? delta >= 2 ? `Up ${delta} pts in ${spanMinutes} min`
      : delta <= -2 ? `Down ${Math.abs(delta)} pts in ${spanMinutes} min`
        : `Stable over ${spanMinutes} min`
    : undefined;
  const observationTimes = readable ? [...new Set(sample?.times ?? [])].sort().map(clock).join(' – ') : '';
  const unreachableText = unreachable
    ? [presence.unreachableReason ?? 'not responding', presence.age ? 'last seen ' + presence.age + ' ago' : 'never seen'].join(' · ')
    : '';
  const detail = machine.id ? '/?' + new URLSearchParams({ machine: machine.id }).toString() : '/';
  const localBridge = !machine.id && machine.bridge
    ? (machine.bridge.online && machine.bridge.heartbeat_fresh ? ' · Bridge connected' : ' · Bridge offline')
    : '';
  const subtitle = `${rental?.region || presence.platform} · ${rental ? providerLabel[rental.provider] : machine.id ? 'Linked' : 'Local'}${localBridge}`;
  const statusTone = status === 'Memory high' || status === 'CPU high' || status === 'Access needed' ? 'warn' : status === 'Healthy' ? 'ok' : 'muted';
  return <article className="fleet-card" data-muted={stale || blocked || failed} data-health={statusTone}>
    <header><h2>{machine.name}</h2><span>{status}</span></header>
    <p>{subtitle}</p>
    <div className="fleet-reading">
      <div className="fleet-dial" aria-hidden="true">
        {motionEnabled && ram !== undefined && ram > 0 && !stale && !blocked && <SignalMotion percent={ram} elevated={false} />}
        <svg viewBox="0 0 100 100" fill="none" strokeWidth="3">
          <circle cx="50" cy="50" r="48" stroke="currentColor" opacity=".22" />
          {ram !== undefined && !blocked && <circle cx="50" cy="50" r="48" stroke="currentColor" pathLength="100" strokeDasharray={String(ram) + ' 100'} transform="rotate(-90 50 50)" />}
        </svg>
        <strong>{pct(ram)}</strong>
      </div>
      <div className="fleet-chart">
        {sample?.times.length && !blocked ? <span>RAM {pct(ram)} · CPU {pct(cpu)}</span> :
          <span>{blocked ? needsAccess ? 'Grant read access to view live metrics' : status === 'Revoked' ? 'Revoked in Bridge · relink to reconnect' : 'No live metrics' :
            failed ? 'Refresh to try again' : sample ? 'No verified samples' : 'Reading metrics…'}</span>}
        {segments?.length ? <TrendLine segments={segments} summary={machine.name + ' RAM usage over 10 minutes'} /> : <div className="fleet-empty" />}
      </div>
    </div>
    {rental && <RentalTerms rental={rental} now={Date.now()} />}
    <footer>
      <small title={observationTimes || unreachableText || undefined}>{readable ? (trend ?? observationTimes) :
        unreachable ? unreachableText :
        presence.age ? 'Last seen ' + presence.age + ' ago' : presence.grantLabel}</small>
      <div className="fleet-card-actions">
        {needsAccess ? (
          <ActionButton type="button" variant="secondary" disabled={granting} pending={granting} pendingLabel="Granting…" onClick={() => { void onGrant(machine); }}>
            <span className="fleet-label"><ShieldCheck size={15} aria-hidden="true" />Grant access</span>
          </ActionButton>
        ) : unreachable || failed ? (
          <ActionButton type="button" variant="secondary" onClick={refresh}>
            <span className="fleet-label"><RefreshCw size={15} aria-hidden="true" />Retry</span>
          </ActionButton>
        ) : (
          <Link to={detail} aria-label={'Open ' + machine.name}>{machine.id ? 'Open' : 'Investigate'} <ArrowRight size={16} /></Link>
        )}
      </div>
    </footer>
  </article>;
}
