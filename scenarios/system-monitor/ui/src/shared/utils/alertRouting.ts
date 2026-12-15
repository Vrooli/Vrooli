import type { Alert, CardType } from '../../types';

export const ALERT_EVALUATION_STALE_AFTER_INTERVALS = 3;

export interface AlertEvaluationEvidence {
  status: string;
  evaluatedAt?: string;
  evaluationIntervalSeconds?: number;
  ruleIssues: readonly { ruleId: string }[];
}

const severityRank: Record<Alert['severity'], number> = {
  critical: 0,
  high: 1,
  warning: 2,
  medium: 3,
  low: 4,
};

export function getAlertInspectTarget(category: string): CardType | undefined {
  if (category === 'sustained_process_cpu' || category.startsWith('cpu')) return 'cpu';
  if (category.startsWith('memory')) return 'memory';
  if (category.startsWith('disk')) return 'disk';
  if (category.startsWith('gpu')) return 'gpu';
  if (category.startsWith('tcp') || category.startsWith('network')) return 'network';
  return undefined;
}

/** Shared ordering keeps the alert list and Overview next step on the same finding. */
export function rankActiveAlerts(alerts: readonly Alert[]): Alert[] {
  return alerts.filter(alert => !alert.resolved).sort((a, b) =>
    severityRank[a.severity] - severityRank[b.severity]
    || (Date.parse(b.timestamp) || 0) - (Date.parse(a.timestamp) || 0)
    || a.id.localeCompare(b.id));
}

export function alertEvaluationFreshnessIssue(evaluation: AlertEvaluationEvidence | undefined, nowMs = Date.now()): string | undefined {
  if (!evaluation || evaluation.status !== 'ready') return 'alert evaluation is not ready';
  const evaluatedAt = Date.parse(evaluation.evaluatedAt ?? '');
  const interval = evaluation.evaluationIntervalSeconds;
  if (!Number.isFinite(evaluatedAt)) return 'alert evaluation time is missing or invalid';
  if (!Number.isFinite(interval) || !interval || interval <= 0) return 'alert evaluation interval is unavailable';
  const ageSeconds = (nowMs - evaluatedAt) / 1000;
  if (ageSeconds < 0) return 'alert evaluation time is in the future';
  if (ageSeconds > interval * ALERT_EVALUATION_STALE_AFTER_INTERVALS) {
    return `alert evaluation is stale (${String(Math.floor(ageSeconds))}s old; expected every ${String(interval)}s)`;
  }
  return undefined;
}

export function isAlertEvaluationCurrent(evaluation: AlertEvaluationEvidence | undefined, nowMs = Date.now()): boolean {
  return alertEvaluationFreshnessIssue(evaluation, nowMs) === undefined;
}

export function isAlertRevalidated(evaluation: AlertEvaluationEvidence | undefined, category: string, nowMs = Date.now()): boolean {
  return isAlertEvaluationCurrent(evaluation, nowMs) && !evaluation?.ruleIssues.some(issue => issue.ruleId === category);
}
