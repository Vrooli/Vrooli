import { useMemo } from 'react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { Badge } from '@vrooli/react-component-library/Badge/1';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import type { Alert, CardType } from '../../types';
import type { AlertFeed } from '../../features/monitoring/serverAlerts';
import { getAlertInspectTarget, isAlertEvaluationCurrent, isAlertRevalidated, rankActiveAlerts } from '../utils/alertRouting';
import { formatCompactAge } from '../utils/formatters';
import './AlertPanel.css';

interface AlertPanelProps {
  alerts: Alert[];
  /** Server feed state. Absent means the caller supplies alerts directly. */
  feed?: AlertFeed;
  onInspect?: (card: CardType, alert: Alert, revalidated: boolean) => void;
  viewPaused?: boolean;
  nowMs?: number;
  onInspectOther?: () => void;
  onRefresh?: () => void;
}

const unavailableMessage = (feed: AlertFeed | undefined): string => {
  return feed?.status === 'error' ? 'Alert checks unavailable' : 'Some alert checks unavailable';
};

const severityTone = {
  low: 'success',
  medium: 'warning',
  warning: 'warning',
  high: 'danger',
  critical: 'danger',
} as const;

const inspectLabel = (target: CardType): string => ({
  cpu: 'CPU',
  memory: 'memory',
  disk: 'disk',
  gpu: 'GPU',
  network: 'network',
})[target];

const degradedMessage = (feed?: AlertFeed): string => {
  if (feed?.status === 'error') return 'Alert check failed · showing last known results';
  if (feed?.ruleIssues.length) return 'Some checks unavailable · showing last known alerts';
  return 'Evaluation is stale · showing last known alerts · not revalidated';
};

function alertAge(timestamp: string | undefined, nowMs: number) {
  const observedAt = timestamp ? new Date(timestamp) : undefined;
  if (!observedAt || !Number.isFinite(observedAt.getTime()) || observedAt.getTime() > nowMs) {
    return { label: 'Time unavailable', accessibleLabel: 'Alert activation time unavailable', dateTime: undefined };
  }
  const exact = observedAt.toLocaleString();
  const age = formatCompactAge((nowMs - observedAt.getTime()) / 1000);
  return {
    label: `${age} ago`,
    accessibleLabel: `Active since ${exact} (${age} ago)`,
    dateTime: observedAt.toISOString(),
  };
}

export const AlertPanel = ({ alerts, feed, onInspect, onInspectOther, onRefresh, viewPaused = false, nowMs = Date.now() }: AlertPanelProps) => {
  const degraded = Boolean(feed && (feed.ruleIssues.length > 0 || !isAlertEvaluationCurrent(feed, nowMs)));
  const ranked = useMemo(() => rankActiveAlerts(alerts), [alerts]);
  const hasDiagnostics = Boolean(feed?.ruleIssues.length);
  const needsRecovery = feed?.status === 'error';
  if (ranked.length === 0 && !hasDiagnostics && !needsRecovery) return null;

  return (
    <section className="alert-panel" aria-label={ranked.length > 0 ? 'Active alerts' : 'Alert diagnostics'}>
      {ranked.length > 0 ? <div className="alert-panel__header">
        <h2 className="alert-panel__title" id="active-alerts-heading">Active alerts</h2>
        <Badge
          variant="danger"
          role="group"
          aria-label={degraded ? `${String(ranked.length)} last known ${ranked.length === 1 ? 'alert' : 'alerts'}; current count unavailable` : `${String(ranked.length)} active ${ranked.length === 1 ? 'alert' : 'alerts'}`}
        >
          {ranked.length}
        </Badge>
      </div> : null}

      {degraded && ranked.length > 0 ? (
        <div className="text-muted text-sm mb-sm" role="status">
          {degradedMessage(feed)}
        </div>
      ) : null}

      {feed?.status === 'error' && onRefresh ? <Button type="button" variant="secondary" size="sm" onClick={onRefresh}>Retry alerts</Button> : null}
      <div className="alert-list">
        {ranked.length > 0 ? (
          ranked.map(alert => {
            const target = getAlertInspectTarget(alert.category);
            const revalidated = !viewPaused && isAlertRevalidated(feed, alert.category, nowMs);
            const actionLabel = target ? `Inspect${revalidated ? '' : ' last known'} ${inspectLabel(target)}` : '';
            const age = alertAge(alert.timestamp, nowMs);
            return (
              <div key={alert.id} className="alert-item" tabIndex={-1} data-condition-id={alert.id} data-severity={alert.severity.toLowerCase()}>
                <StatusBadge className="alert-item__severity" tone={severityTone[alert.severity]}>
                  {alert.severity.toUpperCase()}
                </StatusBadge>
                <div className="alert-item__content">
                  <div>{alert.message}</div>
                  {alert.acknowledged && <small>{degraded || viewPaused ? 'Acknowledged · last known' : 'Acknowledged · still active'}</small>}
                </div>
                <div className="alert-item__time text-muted text-sm">
                  <time dateTime={age.dateTime} aria-label={age.accessibleLabel} title={age.accessibleLabel}>{age.label}</time>
                </div>
                {onInspect && target ? (
                  <Button type="button" variant="secondary" size="sm" aria-label={actionLabel} title={actionLabel} data-alert-id={alert.id} onClick={() => { onInspect(target, alert, revalidated); }}>
                    Inspect
                  </Button>
                ) : null}
                {alert.sourceAlertId && ranked.some(row => row.id === alert.sourceAlertId) && (
                  <Button type="button" variant="secondary" size="sm" onClick={event => {
                    const rows = event.currentTarget.closest('.alert-panel')?.querySelectorAll<HTMLElement>('[data-condition-id]');
                    const source = Array.from(rows ?? []).find(row => row.dataset.conditionId === alert.sourceAlertId);
                    source?.focus();
                    source?.scrollIntoView({ block: 'center' });
                  }}>View source alert</Button>
                )}
                {!target && alert.category !== 'owner_action_age' && onInspectOther ? <Button type="button" variant="secondary" size="sm" onClick={onInspectOther}>View investigations</Button> : null}
              </div>
            );
          })
        ) : hasDiagnostics || needsRecovery ? <div className="alert-panel__empty text-muted text-sm" role="status">{unavailableMessage(feed)}</div> : null}
      </div>

      {feed?.status === 'error' && feed.error ? (
        <details className="alert-panel__diagnostic">
          <summary>Request details</summary>
          <p>{feed.error}</p>
        </details>
      ) : null}

      {ranked.length > 0 || feed?.ruleIssues.length ? (
        <details className="alert-panel__diagnostic">
          <summary>Alert diagnostics</summary>
          {ranked.length > 0 ? (
            <ul aria-label="Alert categories and details">
              {ranked.map(alert => (
                <li key={alert.id}>
                  <strong className="alert-panel__category">{alert.category}</strong>
                  {alert.details ? <p>{alert.details}</p> : null}
                  {feed?.ruleIssues.some(issue => issue.ruleId === alert.category) ? <p>This condition was not revalidated.</p> : null}
                </li>
              ))}
            </ul>
          ) : null}
          {feed?.ruleIssues.length ? (
            <ul aria-label="Rules that cannot evaluate">
              {feed.ruleIssues.map(issue => <li key={issue.ruleId}>{issue.ruleId}: {issue.status} — {issue.reason}</li>)}
            </ul>
          ) : null}
        </details>
      ) : null}
    </section>
  );
};
