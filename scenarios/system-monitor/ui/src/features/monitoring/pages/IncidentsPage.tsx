import { useState, type ComponentProps } from 'react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { SignInFirst } from '../../../shared/signIn/SignInFirst';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import { acknowledgeCondition, type AlertFeed } from '../serverAlerts';
import { Link } from 'react-router-dom';
import { ArrowRight, CalendarClock, Layers } from 'lucide-react';
import type { Alert, CardType, DetailedMetrics, MetricHistory } from '../../../types';
import { AlertPanel } from '../../../shared/components/AlertPanel';
import { IncidentTimeline } from '../components/IncidentTimeline';
import { ProcessSnapshot } from '../components/ProcessSnapshot';
import { RecoveryHistory } from '../components/RecoveryHistory';
import { trendSegments } from '../components/trendSegments';
import { TrendLine } from '../components/TrendLine';
import { getAlertInspectTarget, isAlertEvaluationCurrent, isAlertRevalidated, rankActiveAlerts } from '../../../shared/utils/alertRouting';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { AgentHandoff } from '../../agents/AgentHandoff';
import { incidentInterval, incidentLogsSearch } from '../incidentSources';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './IncidentsPage.css';

interface Props {
  panel: ComponentProps<typeof AlertPanel>;
  timeline: ComponentProps<typeof IncidentTimeline>;
  details: DetailedMetrics | null;
  stale: boolean;
}

const resources = {
  cpu: 'CPU usage', memory: 'Memory usage', disk: 'Disk usage', network: 'Inbound traffic', gpu: 'GPU usage',
};
const clock = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

function RelatedTrend({ target, history }: { target: CardType; history: MetricHistory | null }) {
  const { range } = useTimeRange();
  if (!history || history.windowSeconds !== range.seconds) return null;
  const start = Date.parse(history.windowStart ?? '');
  const end = Date.parse(history.windowEnd ?? '');
  if (!(end > start && end <= Date.now())) return null;
  const points = history[target === 'disk' ? 'diskUsage' : target === 'network' ? 'networkBandwidthIn' : target] ?? [];
  const network = target === 'network';
  const max = network ? points.reduce((peak, p) => {
    const time = Date.parse(p.timestamp);
    return time >= start && time <= end && Number.isFinite(p.value) ? Math.max(peak, p.value) : peak;
  }, 1) : 100;
  const segments = trendSegments(points, start, end, history.sampleIntervalSeconds, max);
  const latest = segments.at(-1)?.at(-1);
  if (!latest) return null;
  const value = ((100 - latest.y) * max / 100).toFixed(1) + (network ? ' Mbps' : '%');
  const at = clock.format(start + latest.x * (end - start) / 600);
  return <section className="incident-trend">
    <header><h2>{resources[target]}</h2><span>{value} at {at}</span></header>
    <TrendLine segments={segments} summary={resources[target] + ' · last sample ' + value + ' at ' + at} contours />
    <div><time>{clock.format(start)}</time><span>Local time</span><time>{clock.format(end)}</time></div>
  </section>;
}

function Contributors({ sample }: { sample: NonNullable<Alert['pressure']> }) {
  return <section className="incident-contributors">
    <h2>Pressure contributors</h2>
    <p>Observed <time dateTime={sample.observedAt}>{new Date(sample.observedAt).toLocaleString()}</time></p>
    <ul>{sample.contributors.slice(0, 5).map(({ name, owner, pid, faults, swapKiB }) =>
      <li key={pid}>
        <div><strong>{name}</strong><small>{owner} · PID {pid}</small></div>
        <div>
          {faults !== undefined && <span>{faults.toLocaleString()} major faults/s</span>}
          {swapKiB !== undefined && <small>{swapKiB.toLocaleString()} KiB in swap</small>}
        </div>
      </li>)}</ul>
    <p>Ranked by major page faults, then swap. These samples alone can’t establish the cause.</p>
  </section>;
}

function Acknowledge({ alert, refresh, feed }: { alert: Alert; refresh: () => void; feed: AlertFeed }) {
  const readOnly = useRemoteReadOnly();
  const [state, set] = useState<'idle' | 'confirm' | 'pending' | 'saved' | 'unknown'>('idle');
  if (readOnly) return <ActionButton type="button" disabled title="Read-only access: acknowledgment requires write access to this machine">Acknowledge</ActionButton>;
  async function submit() {
    if (!isAlertRevalidated(feed, alert.category)) {
      set('idle');
      refresh();
      return;
    }
    set('pending');
    try {
      await requestValueWithDeadline(new AbortController(), signal => acknowledgeCondition(alert, signal));
      set('saved');
    } catch (error) {
      // Nothing was recorded, so the same press is there again after the sign-in.
      if (error instanceof SignInFirst) {
        set('confirm');
        return;
      }
      set('unknown');
    }
    refresh();
  }
  if (state === 'idle') return <ActionButton type="button" onClick={() => { set('confirm'); }}>Acknowledge</ActionButton>;
  return <div className="incident-ack">
    {state === 'confirm' ? <>
      <p>Record that you’ve seen this alert? It stays active until the condition clears.</p>
      <ActionButton type="button" variant="secondary" onClick={() => { void submit(); }}>Confirm acknowledgment</ActionButton>
      <ActionButton type="button" onClick={() => { set('idle'); }}>Cancel</ActionButton>
    </> : <span role="status">{state === 'pending' ? 'Recording…' : state === 'saved' ?
      'Acknowledged. Checking current status…' : 'Acknowledgment unconfirmed. Check the latest status before retrying.'}</span>}
    {state === 'unknown' && <ActionButton type="button" onClick={refresh}>Refresh status</ActionButton>}
  </div>;
}

export function IncidentsPage({ panel, timeline, details, stale }: Props) {
  const { range } = useTimeRange();
  const current = !panel.viewPaused && isAlertEvaluationCurrent(panel.feed);
  const first = rankActiveAlerts(panel.alerts)[0];
  const target = first && getAlertInspectTarget(first.category);
  const empty = !first && !panel.feed?.ruleIssues.length && panel.feed?.status !== 'error';
  const message = current ? 'No active alerts at the last check.'
    : panel.viewPaused || panel.feed?.status === 'paused' ? 'Alert checks paused.'
    : panel.feed?.status === 'loading' ? 'Checking alerts…' : 'Waiting for a current alert evaluation.';
  return <section className="incident-page">
    <header><span>This machine / Investigation</span><h1>Incidents</h1></header>
    <div className="incident-columns">
      <div>
        <section className="incident-findings">
          {empty ? <p role="status">{message}</p> : <AlertPanel {...panel} renderEvidence={(alert, revalidated) => {
            const interval = incidentInterval(alert.timestamp, range.seconds);
            return interval && <div className="incident-evidence">
              <Link className="incident-log-link" aria-label={`Logs around alert · ${alert.message}`}
                to={{ pathname: '/logs', search: incidentLogsSearch('', alert.timestamp, range) }}>
                Logs around alert
              </Link>
              <AgentHandoff interval={interval} />
              {alert.operatorAck && revalidated && panel.feed && panel.onRefresh &&
                <Acknowledge feed={panel.feed} key={alert.timestamp + alert.severity} alert={alert} refresh={panel.onRefresh} />}
            </div>;
          }} />}
        </section>
        <IncidentTimeline {...timeline} initialCount={3} />
      </div>
      <div>
        {target && !timeline.historyError && <RelatedTrend target={target} history={timeline.history} />}
        {first?.pressure ? <Contributors sample={first.pressure} /> : details && (target === 'cpu' || target === 'memory') && <div className="incident-processes">
          <ProcessSnapshot key={target} data={details} initialOrder={target === 'cpu' ? 'CPU' : 'Memory'} frozen={stale || Boolean(panel.viewPaused)} />
          <p>Snapshot taken separately from the alert. A busy process may be unrelated.</p>
        </div>}
        <section className="incident-options">
          <h2>Check capacity</h2>
          <p>Review running workloads or check whether another job fits before starting it.</p>
          <Link to="/workloads"><Layers size={17} />Inspect workloads<ArrowRight size={16} /></Link>
          <Link to="/plan"><CalendarClock size={17} />Compare capacity<ArrowRight size={16} /></Link>
        </section>
      </div>
    </div>
    <RecoveryHistory />
    <nav aria-label="Incident diagnostics" className="incident-links">
      <Link to="/logs" data-testid="nav-logs">Logs</Link>
      <Link to="/forensics" data-testid="nav-forensics">Crash forensics</Link>
      <Link to="/reports" data-testid="nav-reports">Reports</Link>
      <Link to="/scripts" data-testid="nav-scripts">Investigation scripts</Link>
    </nav>
  </section>;
}
