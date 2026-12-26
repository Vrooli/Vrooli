import type { Alert, AlertSeverity, CardType } from '../../types';
import { isRecord } from '../../shared/utils/typeGuards';

export interface ConditionNavigationState {
  alert: Alert;
  fromIncidents?: boolean;
  revalidated: boolean;
  subject: string;
  target: CardType;
  windowStart?: string;
  windowEnd?: string;
  evaluatedAt?: string;
}

export interface MetricNavigationState {
  condition?: ConditionNavigationState;
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return isRecord(value) ? value : undefined;
}

function isCardType(value: unknown): value is CardType {
  return value === 'cpu' || value === 'memory' || value === 'network' || value === 'disk' || value === 'gpu';
}

function isAlertSeverity(value: unknown): value is AlertSeverity {
  return value === 'low' || value === 'medium' || value === 'warning' || value === 'high' || value === 'critical';
}

function readAlert(value: unknown): Alert | undefined {
  const alert = asRecord(value);
  if (!alert
    || typeof alert['id'] !== 'string'
    || typeof alert['timestamp'] !== 'string'
    || !isAlertSeverity(alert['severity'])
    || typeof alert['category'] !== 'string'
    || typeof alert['message'] !== 'string'
    || typeof alert['resolved'] !== 'boolean'
    || (alert['details'] !== undefined && typeof alert['details'] !== 'string')) {
    return undefined;
  }
  return {
    id: alert['id'],
    timestamp: alert['timestamp'],
    severity: alert['severity'],
    category: alert['category'],
    message: alert['message'],
    resolved: alert['resolved'],
    ...(typeof alert['details'] === 'string' ? { details: alert['details'] } : {}),
  };
}

function readCondition(value: unknown): ConditionNavigationState | undefined {
  const condition = asRecord(value);
  const alert = condition ? readAlert(condition['alert']) : undefined;
  if (!condition || !alert || typeof condition['revalidated'] !== 'boolean'
    || typeof condition['subject'] !== 'string' || !isCardType(condition['target'])) {
    return undefined;
  }
  const optionalFields = ['windowStart', 'windowEnd', 'evaluatedAt'] as const;
  if (optionalFields.some(field => condition[field] !== undefined && typeof condition[field] !== 'string')) return undefined;
  return {
    alert,
    ...(condition['fromIncidents'] === true ? { fromIncidents: true } : {}),
    revalidated: condition['revalidated'],
    subject: condition['subject'],
    target: condition['target'],
    ...(typeof condition['windowStart'] === 'string' ? { windowStart: condition['windowStart'] } : {}),
    ...(typeof condition['windowEnd'] === 'string' ? { windowEnd: condition['windowEnd'] } : {}),
    ...(typeof condition['evaluatedAt'] === 'string' ? { evaluatedAt: condition['evaluatedAt'] } : {}),
  };
}

/** Parse untrusted React Router state into the dashboard's known navigation contract. */
export function readMetricNavigationState(value: unknown): MetricNavigationState {
  const state = asRecord(value);
  if (!state) return {};
  const condition = readCondition(state['condition']);
  return condition ? { condition } : {};
}

export function wantsPacketHistory(search: string) {
  return new URLSearchParams(search).get('packets') === '1';
}
