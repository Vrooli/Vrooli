import { describe, expect, it } from 'vitest';
import { alertEvaluationFreshnessIssue, isAlertEvaluationCurrent, isAlertRevalidated, rankActiveAlerts } from './alertRouting';
import type { Alert } from '../../types';

const alert = (id: string, severity: Alert['severity'], timestamp: string, resolved = false): Alert => ({
  id, severity, timestamp, resolved, category: 'cpu_usage', message: id,
});

describe('alert routing evidence', () => {
  it('orders active findings by severity, then recency, then stable identity', () => {
    const criticalOld = alert('critical-old', 'critical', '2026-12-09T10:00:00Z');
    const criticalNew = alert('critical-new', 'critical', '2026-12-09T11:00:00Z');
    const warning = alert('warning', 'warning', '2026-12-09T12:00:00Z');
    const resolved = alert('resolved', 'critical', '2026-12-09T12:30:00Z', true);

    expect(rankActiveAlerts([warning, criticalOld, resolved, criticalNew])).toEqual([criticalNew, criticalOld, warning]);
  });

  it('revalidates only a fresh, complete evaluation for this rule', () => {
    const now = Date.parse('2026-12-09T12:00:00Z');
    const current = { status: 'ready', evaluatedAt: new Date(now - 20_000).toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] };

    expect(isAlertRevalidated(current, 'cpu_usage', now)).toBe(true);
    expect(isAlertRevalidated({ ...current, evaluatedAt: new Date(now - 60_001).toISOString() }, 'cpu_usage', now)).toBe(false);
    expect(isAlertRevalidated({ ...current, evaluatedAt: new Date(now + 1).toISOString() }, 'cpu_usage', now)).toBe(false);
    expect(isAlertRevalidated({ ...current, evaluationIntervalSeconds: undefined }, 'cpu_usage', now)).toBe(false);
    expect(isAlertRevalidated({ ...current, ruleIssues: [{ ruleId: 'cpu_usage' }] }, 'cpu_usage', now)).toBe(false);
    expect(isAlertRevalidated({ ...current, status: 'error' }, 'cpu_usage', now)).toBe(false);
    expect(isAlertEvaluationCurrent({ ...current, ruleIssues: [{ ruleId: 'memory_pressure' }] }, now)).toBe(true);
  });

  it('shares one fail-closed freshness reason across status and alert presentation', () => {
    const now = Date.parse('2026-12-09T12:00:00Z');
    const current = { status: 'ready', evaluatedAt: new Date(now - 60_000).toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] };
    const stale = { ...current, evaluatedAt: new Date(now - 60_001).toISOString() };
    const future = { ...current, evaluatedAt: new Date(now + 1).toISOString() };
    const badInterval = { ...current, evaluationIntervalSeconds: 0 };
    const missingTime = { ...current, evaluatedAt: undefined };

    expect(alertEvaluationFreshnessIssue(current, now)).toBeUndefined();
    expect(alertEvaluationFreshnessIssue(stale, now)).toBe('alert evaluation is stale (60s old; expected every 20s)');
    expect(alertEvaluationFreshnessIssue(future, now)).toBe('alert evaluation time is in the future');
    expect(alertEvaluationFreshnessIssue(badInterval, now)).toBe('alert evaluation interval is unavailable');
    expect(alertEvaluationFreshnessIssue(missingTime, now)).toBe('alert evaluation time is missing or invalid');
    expect(isAlertEvaluationCurrent(stale, now)).toBe(false);
  });
});
