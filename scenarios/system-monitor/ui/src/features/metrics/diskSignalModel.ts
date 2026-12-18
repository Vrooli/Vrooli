import { create } from '@bufbuild/protobuf';
import { MetricValueSchema, type MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import type { StorageIOInfo } from '../../types';
import { measuredEvidenceIssue, measuredValueInUnit } from './metricEvidence';
import { SIGNAL_MEASUREMENT_CONTRACTS } from './metricCardModel';

const diskRateUnit = SIGNAL_MEASUREMENT_CONTRACTS.disk.unit;

export interface DiskSignal {
  metric?: MetricValue;
  unavailableReason?: string;
}

export function buildDiskSignal({
  storageIO,
  infrastructureUnavailable = false,
  nowMs = Date.now(),
}: {
  storageIO?: StorageIOInfo | null;
  infrastructureUnavailable?: boolean;
  nowMs?: number;
}): DiskSignal {
  const read = storageIO?.readRate;
  const write = storageIO?.writeRate;
  const readState = read?.state;
  const writeState = write?.state;
  const readValue = measuredValueInUnit(read, diskRateUnit, nowMs);
  const writeValue = measuredValueInUnit(write, diskRateUnit, nowMs);
  const sameCycle = !read?.cycleId && !write?.cycleId
    ? true
    : Boolean(read?.cycleId && write?.cycleId && read.cycleId === write.cycleId);
  const readAt = read?.observedAt;
  const writeAt = write?.observedAt;
  const sameObservation = Boolean(sameCycle && readAt && writeAt
    && readAt.seconds === writeAt.seconds && readAt.nanos === writeAt.nanos);
  const value = !infrastructureUnavailable && sameObservation
    && readValue !== undefined && writeValue !== undefined && readValue >= 0 && writeValue >= 0
    ? readValue + writeValue
    : undefined;
  const invalidMeasuredRate = [read, write].some(metric => metric?.state?.case === 'measured'
    && (measuredEvidenceIssue(metric, nowMs) !== undefined || metric.units !== diskRateUnit || metric.state.value < 0));
  const rateReason = [readState, writeState].find(state => state?.case !== 'measured' && typeof state?.value === 'string');
  const pairMeasured = readState?.case === 'measured' && writeState?.case === 'measured';
  const pairIssue = pairMeasured && !sameCycle
    ? 'Read and write rates do not share a collection cycle'
    : pairMeasured && !sameObservation
      ? 'Read and write rates do not share a valid observation time'
      : undefined;
  const unavailableReason = infrastructureUnavailable
    ? 'Disk throughput refresh failed'
    : value !== undefined
      ? undefined
      : rateReason?.value
        ?? pairIssue
        ?? (invalidMeasuredRate
          ? 'Disk throughput evidence is invalid; expected nonnegative MB/s rates with current source and time'
          : 'Disk throughput is not currently measured');

  const metric = value === undefined || !read?.observedAt
    ? undefined
    : create(MetricValueSchema, {
        state: { case: 'measured', value },
        units: diskRateUnit,
        provenance: [read.provenance, write?.provenance].filter((source): source is string => Boolean(source)).join(' + '),
        cycleId: read.cycleId,
        observedAt: read.observedAt,
        freshnessSeconds: Math.max(read.freshnessSeconds, write?.freshnessSeconds ?? 0),
        freshnessBudgetSeconds: Math.min(read.freshnessBudgetSeconds, write?.freshnessBudgetSeconds ?? 0),
      });

  return { metric, unavailableReason };
}
