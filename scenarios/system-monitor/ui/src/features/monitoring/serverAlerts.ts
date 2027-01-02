// DOC: docs/concepts/ARCHITECTURE.md#alerting
import { pressureEvidence, processEvidence } from './processEvidence';
import { isAlertRevalidated } from '../../shared/utils/alertRouting';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { ListAlertsResponse } from '@vrooli/proto-types/system-monitor/v1/alerts/alerts_pb';
import { protoFetch } from '../../shared/api/apiFetch';
import { parseAcknowledgment, parseListAlertsResponse } from '../../shared/api/proto-contracts/alerts';
import type { Alert, AlertSeverity } from '../../types';

/**
 * Alerts are evaluated, deduplicated, and resolved by the API. The dashboard
 * only reads them; it never derives an alert from a metric value.
 */

/** Feed state, so an unreachable or idle evaluator is never shown as "no alerts". */
export type AlertFeedStatus = 'loading' | 'ready' | 'unevaluated' | 'paused' | 'error';

export interface RuleIssue {
  ruleId: string;
  status: string;
  reason: string;
}

export interface AlertFeed {
  status: AlertFeedStatus;
  error?: string;
  evaluatedAt?: string;
  sustainSeconds?: number;
  evaluationIntervalSeconds?: number;
  ruleIssues: RuleIssue[];
  warningPercent?: Record<string, number>;
}

export function warningBoundary(feed: AlertFeed, resource: 'cpu' | 'memory' | 'gpu', now = Date.now()) {
  const rule = resource + '_usage';
  return isAlertRevalidated(feed, rule, now) ? feed.warningPercent?.[rule] : undefined;
}

const knownSeverities: readonly AlertSeverity[] = ['low', 'medium', 'warning', 'high', 'critical'];

const toSeverity = (value: string): AlertSeverity =>
  knownSeverities.find(severity => severity === value) ?? 'medium';

/** Maps the server response onto the panel's alert model and feed state. */
export const toAlertFeed = (response: ListAlertsResponse): { alerts: Alert[]; feed: AlertFeed } => {
  const active = new Map(response.alerts.filter(a => !a.resolvedAt && a.ruleId !== 'owner_action_age').map(a => [a.id, a]));
  const alerts: Alert[] = response.alerts.map(alert => {
    const notice = alert.ruleId === 'owner_action_age';
    const id = alert.details?.source_alert_id;
    const source = notice && typeof id === 'string' ? active.get(id) : undefined;
    const owner = source?.details?.owner_id || source?.details?.owner;
    const linked = source && typeof owner === 'string' && owner !== '' && owner === alert.details?.owner_id &&
      source.ruleId === alert.details.source_rule_id && source.openedAt &&
      typeof alert.details.source_opened_at === 'string' &&
      timestampDate(source.openedAt).getTime() === Date.parse(alert.details.source_opened_at) ? source : undefined;
    const process = processEvidence(alert);
    const pressure = pressureEvidence(alert);
    const escalation = alert.escalated ? `Escalated to investigation (${alert.anomalyId})` : undefined;
    return {
      id: alert.id,
      timestamp: alert.openedAt ? timestampDate(alert.openedAt).toISOString() : '',
      severity: toSeverity(alert.severity),
      category: alert.ruleId || alert.type,
      acknowledged: alert.ackedAt ? true : undefined,
      operatorAck: !notice && !!alert.openedAt && !alert.ackedAt && !alert.resolvedAt && alert.type === 'condition' &&
        ![alert.details?.owner_id, alert.details?.owner].some(owner => typeof owner === 'string' && owner.startsWith('agent-scope:')) || undefined,
      sourceAlertId: linked?.id,
      message: notice
        ? linked?.ackedAt ? 'Owner responded after the deadline' : 'Owner missed the acknowledgment deadline'
        : pressure?.title ?? process?.title ?? alert.message,
      pressure: pressure?.sample,
      resolved: Boolean(alert.resolvedAt),
      details: [process?.evidence, escalation].filter(Boolean).join(' ') || undefined,
    };
  });
  const warningPercent: Record<string, number> = {};
  for (const rule of response.rules) {
    const value = rule.warningPercent;
    if (rule.status === 'supported' && value !== undefined && value > 0 && value <= 100 &&
      rule.evaluatedAt && response.evaluatedAt && rule.evaluatedAt.seconds === response.evaluatedAt.seconds &&
      rule.evaluatedAt.nanos === response.evaluatedAt.nanos) {
      warningPercent[rule.ruleId] = value;
    }
  }
  const ruleIssues = response.rules
    .filter(rule => rule.status !== 'supported')
    .map(rule => ({ ruleId: rule.ruleId, status: rule.status, reason: rule.reason }));
  let status: AlertFeedStatus = 'ready';
  if (!response.monitoringActive) {
    status = 'paused';
  } else if (!response.evaluatedAt) {
    status = 'unevaluated';
  }
  return {
    alerts,
    feed: {
      status,
      evaluatedAt: response.evaluatedAt ? timestampDate(response.evaluatedAt).toISOString() : undefined,
      sustainSeconds: response.sustainSeconds,
      evaluationIntervalSeconds: response.evaluationIntervalSeconds,
      ruleIssues,
      warningPercent,
    },
  };
};

/** Reads the active condition alerts from the API. */
export const fetchServerAlerts = (signal?: AbortSignal) =>
  protoFetch('/api/v1/alerts?status=active', parseListAlertsResponse, { signal });

/** A separate, bounded history read keeps closed alerts out of active counts. */
export const fetchResolvedAlerts = (signal: AbortSignal) =>
  protoFetch('/api/v1/alerts?status=resolved&limit=10', parseListAlertsResponse, { signal });

export async function acknowledgeCondition(alert: Alert, signal: AbortSignal) {
  if (!alert.operatorAck || !alert.id || alert.id === '.' || alert.id === '..') throw new Error('Invalid alert');
  const { alert: receipt } = await protoFetch('/api/v1/alerts/' + encodeURIComponent(alert.id) + '/acknowledge',
    parseAcknowledgment, { method: 'POST', signal });
  if (!receipt?.ackedAt || receipt.ackedBy !== 'operator' || receipt.id !== alert.id || !receipt.openedAt ||
      timestampDate(receipt.openedAt).toISOString() !== alert.timestamp) throw new Error('Unverified acknowledgment');
}
