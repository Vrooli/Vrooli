import { useEffect, useState } from 'react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { ActionButton } from '../../../shared/components/ActionButton';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import { processEvidence } from '../processEvidence';
import { fetchResolvedAlerts } from '../serverAlerts';
import './RecoveryHistory.css';

type Receipt = Awaited<ReturnType<typeof fetchResolvedAlerts>>['alerts'][number];
const date = new Intl.DateTimeFormat(undefined, {
  month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'shortOffset',
});

function Moment({ at }: { at: number }) {
  return Number.isFinite(at) ? <time dateTime={new Date(at).toISOString()}>{date.format(at)}</time> : <>Unavailable</>;
}

function Recovery({ alert }: { alert: Receipt }) {
  const opened = alert.openedAt ? timestampDate(alert.openedAt).getTime() : NaN;
  const resolved = alert.resolvedAt ? timestampDate(alert.resolvedAt).getTime() : NaN;
  const since = alert.details?.clear_since;
  const clear = typeof since === 'string' ? Date.parse(since) : NaN;
  const verified = opened <= clear && clear < resolved && alert.details?.lifecycle_phase === 'resolved';
  // Never render free-form messages, process arguments or arbitrary details.
  const process = processEvidence(alert);
  const name = alert.ruleId.replaceAll('_', ' ').replace(/\b(cpu|gpu|tcp)\b/g, s => s.toUpperCase());
  return <details>
    <summary>
      <strong>{process?.title ?? (name ? name.charAt(0).toUpperCase() + name.slice(1) : 'Condition alert')}</strong>
      <span>Resolved <Moment at={resolved} /></span>
    </summary>
    {process && <p>{process.evidence}</p>}
    <dl>
      <dt>Opened</dt><dd><Moment at={opened} /></dd>
      {alert.ackedAt && <><dt>Acknowledged</dt><dd><Moment at={timestampDate(alert.ackedAt).getTime()} /></dd></>}
      <dt>Clear since</dt><dd>{verified ? <Moment at={clear} /> : 'Evidence unavailable'}</dd>
      <dt>Resolved</dt><dd><Moment at={resolved} /></dd>
    </dl>
  </details>;
}

function Records() {
  const [expanded, setExpanded] = useState(false);
  const [rows, setRows] = useState<Receipt[] | 'failed'>();
  useEffect(() => {
    const controller = new AbortController();
    let current = true;
    void settleRequestWithDeadline(controller, fetchResolvedAlerts).then(result => {
      if (current) setRows(result.status === 'fulfilled' ? result.value.alerts.filter(a => !!a.resolvedAt) : 'failed');
    });
    return () => { current = false; controller.abort(); };
  }, []);
  if (!rows) return <p role="status">Loading recovery history…</p>;
  if (rows === 'failed') return <p role="alert">Couldn’t load recovery history. Try refreshing.</p>;
  if (!rows.length) return <p>No resolved alerts recorded on this machine.</p>;
  return <>
    <p className="text-muted">Latest closures on this machine. Check active alerts for conditions that returned.</p>
    {(expanded ? rows : rows.slice(0, 4)).map(alert => <Recovery key={alert.id} alert={alert} />)}
    {rows.length > 4 && <ActionButton type="button" aria-expanded={expanded} onClick={() => { setExpanded(!expanded); }}>
      {expanded ? 'Show fewer records' : 'Show all ' + String(rows.length) + ' records'}
    </ActionButton>}
  </>;
}

export function RecoveryHistory() {
  const [revision, refresh] = useState(0);
  return <SurfaceCard className="recovery-history">
    <div className="recovery-heading">
      <h2>Recovery history</h2>
      <ActionButton type="button" variant="secondary" onClick={() => { refresh(value => value + 1); }}>Refresh history</ActionButton>
    </div>
    <Records key={revision} />
  </SurfaceCard>;
}
