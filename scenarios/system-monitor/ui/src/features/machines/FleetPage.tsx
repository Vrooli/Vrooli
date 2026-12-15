import { cleanupState, linkedTerms, providerLabel, useRentalClock } from './rentalDeadlines';
import { RentalSummary, RentalTerms } from './RentalTerms';
import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, CalendarClock, ExternalLink, Plus, RefreshCw } from 'lucide-react';
import { ActionButton } from '../../shared/components/ActionButton';
import { useTheme } from '../../shared/theme/ThemeProvider';
import type { Machine } from '../../types';
import { trendSegments } from '../monitoring/components/trendSegments';
import { TrendLine } from '../monitoring/components/TrendLine';
import { SignalMotion } from '../monitoring/motion/SignalMotion';
import { describeMachine, readingBinding, sortMachinesForPicker } from './presence';
import { loadPage, pageSize, snapshot, windowSeconds, type Timeline } from './fleet';
import './FleetPage.css';

interface Props {
  machines: Machine[];
  discovery: 'loading' | 'ready' | 'error';
  refresh: () => void;
  link?: () => void;
  rentals?: string;
  rentalReview?: string;
}
const clock = (at: number) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const pct = (value?: number) => value === undefined ? '—' : String(Math.round(value)) + '%';

export default function FleetPage({ machines, discovery, refresh, link, rentals, rentalReview }: Props) {
  const [index, setIndex] = useState(0);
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
  const key = JSON.stringify(visible.map(m => [m.id, readingBinding(m)]));
  return <section className="fleet" aria-label="Fleet">
    <div className="fleet-kicker">Vega / Machines</div>
    <div className="fleet-title">
      <h1>Your fleet</h1>
      <ActionButton variant="secondary" type="button" onClick={refresh} disabled={discovery === 'loading'}><span className="fleet-label"><RefreshCw size={15} />Refresh</span></ActionButton>
    </div>
    <p>10-minute RAM trends · Local time</p>
    <div className="fleet-actions fleet-tools">
      <Link className="fleet-primary" to="/plan"><CalendarClock size={16} />Find capacity</Link>
      {link && <ActionButton variant="secondary" type="button" onClick={link}><span className="fleet-label"><Plus size={16} />Link a machine</span></ActionButton>}
      {rentalReview && <a href={rentalReview} target="_blank" rel="noopener noreferrer">Rent compute <ExternalLink aria-hidden="true" size={15} /></a>}
      {rentals && <a href={rentals} target="_blank" rel="noopener noreferrer">Manage rentals <ExternalLink aria-hidden="true" size={15} /></a>}
    </div>
    {!link && !rentals && <p>Use Vrooli Bridge to link a machine or Compute Manager to review rentals. Refresh here after making changes.</p>}
    {discovery === 'ready' && <RentalSummary machines={machines} />}
    {discovery === 'ready' && elsewhere && <div className="fleet-actions">
      <span role="status">{elsewhere.state === 'overdue' ? 'Cleanup overdue' : 'Cleanup within 30 minutes'} · {elsewhere.name}</span>
      <ActionButton type="button" onClick={() => { setIndex(elsewhere.target); }}>View rental</ActionButton>
    </div>}
    {discovery === 'error' && visible[0]?.remote_unavailable && <p role="status">Showing this machine only. Connect Vrooli Bridge and refresh to check linked machines and rentals.</p>}
    {(discovery === 'ready' || (discovery === 'error' && visible[0]?.remote_unavailable)) && visible.length ? <FleetSnapshot key={key} machines={visible} /> :
      <p role="status">{discovery === 'loading' ? 'Checking machines…' : 'Machine list unavailable. Refresh to try again. You can still check rental receipts in Compute Manager.'}</p>}
    {pages > 1 && <div className="fleet-actions">
      <ActionButton type="button" disabled={!page} onClick={() => { setIndex(page - 1); }}>Previous</ActionButton>
      <span>Page {page + 1} of {pages}</span>
      <ActionButton type="button" disabled={page + 1 >= pages} onClick={() => { setIndex(page + 1); }}>Next</ActionButton>
    </div>}
  </section>;
}

function FleetSnapshot({ machines }: { machines: Machine[] }) {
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
    <div className="fleet-grid">{cards.map(card => <FleetCard key={card.machine.id} {...card} now={now} />)}</div>
  </>;
}

function FleetCard({ machine, sample, failed, now }: {
  machine: Machine; sample?: ReturnType<typeof snapshot>; failed: boolean; now: number;
}) {
  const { motionEnabled } = useTheme();
  const presence = describeMachine(machine);
  const blocked = Boolean(machine.id && !readingBinding(machine));
  const rental = linkedTerms(machine);
  const ram = sample?.ram?.value;
  const cpu = sample?.cpu?.value;
  const oldest = Math.min(...(sample?.times ?? []));
  const stale = now - oldest > 90_000;
  const status = blocked ? !machine.dispatchable || !machine.heartbeat_fresh ? 'Offline' : 'Access needed'
    : failed ? 'Unavailable' : !sample ? 'Checking' : !sample.times.length ? 'No readings'
    : stale ? 'Older snapshot' : sample.times.length < 2 ? 'Partial' : 'Snapshot';
  const segments = sample && trendSegments(sample.series, now - windowSeconds * 1000, now, sample.interval);
  const detail = machine.id ? '/?' + new URLSearchParams({ machine: machine.id }).toString() : '/';
  return <article className="fleet-card" data-muted={stale || blocked || failed}>
    <header><h2>{machine.name}</h2><span>{status}</span></header>
    <p>{rental?.region || presence.platform} · {rental ? providerLabel[rental.provider] : machine.id ? 'Linked' : 'Local'}</p>
    <div className="fleet-reading">
      <div className="fleet-dial" aria-hidden="true">
        {motionEnabled && ram !== undefined && ram > 0 && !stale && <SignalMotion percent={ram} elevated={false} />}
        <svg viewBox="0 0 100 100" fill="none" strokeWidth="3">
          <circle cx="50" cy="50" r="48" stroke="currentColor" opacity=".22" />
          {ram !== undefined && <circle cx="50" cy="50" r="48" stroke="currentColor" pathLength="100" strokeDasharray={String(ram) + ' 100'} transform="rotate(-90 50 50)" />}
        </svg>
        <strong>{pct(ram)}</strong>
      </div>
      <div className="fleet-chart">
        {sample?.times.length ? <span>RAM {pct(ram)} · CPU {pct(cpu)}</span> :
          <span>{blocked ? status === 'Offline' ? 'No live metrics' : 'Check read access in Bridge' :
            failed ? 'Refresh to try again' : sample ? 'No verified samples' : 'Reading metrics…'}</span>}
        {segments?.length ? <TrendLine segments={segments} summary={machine.name + ' RAM usage over 10 minutes'} /> : <div className="fleet-empty" />}
      </div>
    </div>
    {rental && <RentalTerms rental={rental} now={Date.now()} />}
    <footer>
      <small>{sample?.times.length ? [...new Set(sample.times)].sort().map(clock).join(' – ') :
        presence.age ? 'Last seen ' + presence.age + ' ago' : presence.grantLabel}</small>
      <Link to={detail} aria-label={'Open ' + machine.name}>Open <ArrowRight size={16} /></Link>
    </footer>
  </article>;
}
