import type { CardType, MetricsResponse } from '../../types';
import { resolveMetricCardMeasurement } from './metricCardModel';
import { measuredUnitEvidenceIssue, measuredValueInUnit } from './metricEvidence';

export function overviewReading(type: CardType, metrics: MetricsResponse | null, now: number) {
  if (type !== 'disk' && type !== 'network') {
    return resolveMetricCardMeasurement({ type, metric: metrics?.[type], nowMs: now });
  }
  // The detail cards track I/O and connection counts. This strip tracks capacity and ingress.
  const metric = type === 'disk' ? metrics?.disk : metrics?.networkBandwidthIn;
  const units = type === 'disk' ? 'percent' : 'Mbps';
  const value = measuredValueInUnit(metric, units, now);
  if (value !== undefined && value >= 0 && (type !== 'disk' || value <= 100)) return { resolvedValue: value };
  const state = metric?.state;
  return { resolvedValue: null, reason: measuredUnitEvidenceIssue(metric, units, now)
    ?? (state?.case && state.case !== 'measured' ? state.value : 'No valid reading available') };
}

export const formatReading = (value: number) => value > 0 && value < .1 ? '<0.1' : String(Number(value.toFixed(1)));
