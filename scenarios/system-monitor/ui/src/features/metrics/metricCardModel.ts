import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import type { CardType } from '../../types';
import { measuredUnitEvidenceIssue } from './metricEvidence';
import { SIGNAL_MEASUREMENT_CONTRACTS } from './signalContract';
export { SIGNAL_MEASUREMENT_CONTRACTS } from './signalContract';

export interface MetricCardMeasurementInput {
  type: CardType;
  metric?: MetricValue | null;
  currentUnavailableReason?: string;
  loading?: boolean;
  nowMs?: number;
}

function invalidRangeReason(type: CardType, minimum: number, maximum: number, value: number): string {
  const signalName = SIGNAL_MEASUREMENT_CONTRACTS[type].rangeLabel;
  if (value < minimum) return `${signalName} cannot be negative`;
  if (maximum === 100) return `${signalName} cannot exceed 100%`;
  return `Measured value is outside the valid ${String(minimum)}–${String(maximum)} range`;
}

export interface MetricCardMeasurement {
  resolvedValue: number | null;
  reason?: string;
  isUnavailable: boolean;
  observedAtISO?: string;
  freshnessSeconds?: number;
  evidenceSource?: string;
}

/** Resolve whether a card may show a number, keeping evidence policy out of JSX. */
export function resolveMetricCardMeasurement(input: MetricCardMeasurementInput): MetricCardMeasurement {
  const { type, metric, currentUnavailableReason, loading = false, nowMs = Date.now() } = input;
  const contract = SIGNAL_MEASUREMENT_CONTRACTS[type];
  const [minimum, maximum] = contract.validRange;
  const state = metric?.state;
  const measured = state?.case === 'measured' ? state.value : undefined;
  let observedTime: Date | undefined;
  if (metric?.observedAt) {
    try {
      const candidate = timestampDate(metric.observedAt);
      if (Number.isFinite(candidate.getTime())) observedTime = candidate;
    } catch {
      // An invalid protobuf timestamp cannot support a current reading.
    }
  }

  const typedValueIssue = measured === undefined
    ? undefined
    : measured < minimum || measured > maximum
      ? invalidRangeReason(type, minimum, maximum, measured)
      : contract.integer && !Number.isInteger(measured)
        ? 'Measured connection count is not a whole number'
        : undefined;
  const typedEvidenceIssue = measuredUnitEvidenceIssue(metric ?? undefined, contract.unit, nowMs) ?? typedValueIssue;
  const reasonFromState = state?.case === 'unsupportedReason' || state?.case === 'failedError'
    || state?.case === 'staleReason' || state?.case === 'notYetSampledReason' ? state.value : undefined;
  const missingObservation = metric == null && !loading;
  const reason = currentUnavailableReason ?? typedEvidenceIssue ?? reasonFromState
    ?? (missingObservation ? 'No current reading available' : undefined);
  const resolvedValue = !currentUnavailableReason && !typedEvidenceIssue
    && typeof measured === 'number' && Number.isFinite(measured) ? measured : null;
  const isUnavailable = Boolean(missingObservation || currentUnavailableReason || typedEvidenceIssue || (metric && state?.case !== 'measured'));
  const observedAtISO = observedTime?.toISOString();

  return {
    resolvedValue,
    reason,
    isUnavailable,
    observedAtISO,
    freshnessSeconds: metric?.freshnessSeconds,
    evidenceSource: metric?.provenance
  };
}
