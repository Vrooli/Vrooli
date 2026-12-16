import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { Timestamp } from '@bufbuild/protobuf/wkt';
import type { MemoryPressureReading } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import type { DiskInfo, MetricValue } from '../../types';

const PLATFORM_INAPPLICABLE_REASON = /(Linux|Windows|win32|darwin|macOS).*(PSI|slab|inotify|buddy|paging|commit charge|concept|specific|unavailable|keeps no|counter)|Linux-specific|Windows-specific|is a Linux|Linux PSI|Linux slab|unavailable on darwin|vm\.loadavg has no runnable-process field/i;

/** True when a signal is unavailable because the current OS does not define it. */
export function platformInapplicableReason(reason: string | undefined): boolean {
  return typeof reason === 'string' && PLATFORM_INAPPLICABLE_REASON.test(reason);
}

export function platformInapplicableState(state: MetricValue['state'] | undefined): boolean {
  return state?.case === 'unsupportedReason' && platformInapplicableReason(String(state.value ?? ''));
}

export function observationMetadataIssue(observedAt: Timestamp | undefined, provenance: string | undefined, nowMs = Date.now()): string | undefined {
  if (typeof provenance !== 'string' || !provenance.trim()) return 'Measurement source is unavailable';
  if (!observedAt) return 'Observation time is unavailable or invalid';
  try {
    const observedMs = timestampDate(observedAt).getTime();
    if (!Number.isFinite(observedMs)) return 'Observation time is unavailable or invalid';
    if (observedMs > nowMs) return 'Observation time is in the future';
  } catch {
    return 'Observation time is unavailable or invalid';
  }
  return undefined;
}

/** Fail closed before presenting a filesystem snapshot as a measured capacity. */
type DiskUsageEvidence = Pick<DiskInfo,
  'status' | 'observedAt' | 'provenance' | 'freshnessBudgetSeconds' | 'total' | 'used' | 'available' | 'percent'
>;

export function diskUsageEvidenceIssue(diskUsage: DiskUsageEvidence | undefined, nowMs = Date.now()): string | undefined {
  if (!diskUsage || diskUsage.status !== 'measured') return undefined;
  const metadataIssue = observationMetadataIssue(diskUsage.observedAt, diskUsage.provenance, nowMs);
  if (metadataIssue) return metadataIssue;
  if (!Number.isFinite(diskUsage.freshnessBudgetSeconds) || diskUsage.freshnessBudgetSeconds <= 0) return 'Disk freshness limit is unavailable';
  const observedAt = diskUsage.observedAt;
  if (!observedAt) return 'Observation time is unavailable or invalid';
  if ((nowMs - timestampDate(observedAt).getTime()) / 1000 > diskUsage.freshnessBudgetSeconds) return 'Disk capacity observation is stale';
  if (typeof diskUsage.total !== 'bigint' || diskUsage.total <= 0n
    || typeof diskUsage.used !== 'bigint' || diskUsage.used < 0n || diskUsage.used > diskUsage.total) {
    return 'Disk capacity values are invalid';
  }
  if (diskUsage.available !== undefined
    && (typeof diskUsage.available !== 'bigint' || diskUsage.available < 0n || diskUsage.available > diskUsage.total)) {
    return 'Available disk space is invalid';
  }
  if (!Number.isFinite(diskUsage.percent) || diskUsage.percent < 0 || diskUsage.percent > 100) {
    return 'Disk utilization is outside the valid 0–100% range';
  }
  return undefined;
}

/** Return a measured value only when its identity and observation time are credible. */
export function measuredValue(metric: MetricValue | undefined, nowMs = Date.now()): number | undefined {
  if (metric?.state?.case !== 'measured' || typeof metric.state.value !== 'number' || !Number.isFinite(metric.state.value)) return undefined;
  return measuredEvidenceIssue(metric, nowMs) ? undefined : metric.state.value;
}

export interface MetricValueLabelOptions {
  nowMs?: number;
  decimals?: number;
  suffix?: string;
  missing?: string;
  waiting?: string;
  unsupported?: string;
  failed?: string;
  includeProvenance?: boolean;
  expectedUnit?: string;
}

/** Format a typed observation without turning absent, stale, or invalid evidence into a healthy number. */
export function formatMetricValueLabel(
  metric: MetricValue | undefined,
  {
    decimals = 1,
    nowMs = Date.now(),
    suffix = '',
    missing = 'not yet sampled',
    waiting = 'waiting for next sample',
    unsupported = 'unsupportedReason',
    failed = 'failedError',
    includeProvenance = true,
    expectedUnit,
  }: MetricValueLabelOptions = {},
): string {
  const state = metric?.state;
  if (!state?.case) return missing;

  if (state.case === 'measured') {
    const issue = expectedUnit
      ? measuredUnitEvidenceIssue(metric, expectedUnit, nowMs)
      : measuredEvidenceIssue(metric, nowMs);
    const value = issue ? undefined : state.value;
    return value === undefined
      ? issue ?? 'measured value unavailable'
      : `${value.toFixed(decimals)}${suffix}`;
  }

  if (state.case === 'notYetSampledReason') return `${waiting}: ${state.value}`;
  const provenance = includeProvenance && metric?.provenance ? ` (${metric.provenance})` : '';
  if (state.case === 'unsupportedReason') return `${unsupported}: ${state.value}${provenance}`;
  if (state.case === 'failedError') return `${failed}: ${state.value}${provenance}`;
  return `${state.case}: ${String(state.value || 'no value')}${provenance}`;
}

/** Return a measurement only when its unit matches the consuming signal. */
export function measuredValueInUnit(metric: MetricValue | undefined, expectedUnit: string, nowMs = Date.now()): number | undefined {
  if (metric?.state?.case !== 'measured' || metric.units !== expectedUnit) return undefined;
  return measuredValue(metric, nowMs);
}

export function measuredUnitEvidenceIssue(metric: MetricValue | undefined, expectedUnit: string, nowMs = Date.now()): string | undefined {
  const issue = measuredEvidenceIssue(metric, nowMs);
  if (issue || metric?.state?.case !== 'measured' || metric.units === expectedUnit) return issue;
  return `Measurement unit does not match expected ${expectedUnit}`;
}

export function measuredEvidenceIssue(metric: MetricValue | undefined, nowMs = Date.now()): string | undefined {
  if (metric?.state?.case !== 'measured') return undefined;
  if (typeof metric.state.value !== 'number' || !Number.isFinite(metric.state.value)) return 'Measured value is invalid';
  if (typeof metric.units !== 'string' || !metric.units.trim()) return 'Measurement unit is unavailable';
  if (!Number.isFinite(metric.freshnessSeconds) || metric.freshnessSeconds < 0) return 'Measurement freshness is invalid';
  if (!Number.isFinite(metric.freshnessBudgetSeconds) || metric.freshnessBudgetSeconds <= 0) return 'Measurement freshness limit is unavailable';
  const metadataIssue = observationMetadataIssue(metric.observedAt, metric.provenance, nowMs);
  if (metadataIssue) return metadataIssue;
  const observedAt = metric.observedAt;
  if (!observedAt) return 'Observation time is unavailable or invalid';
  const observedMs = timestampDate(observedAt).getTime();
  if (Math.max(metric.freshnessSeconds, (nowMs - observedMs) / 1000) > metric.freshnessBudgetSeconds) return 'Measurement is stale';
  return undefined;
}

const pressureEvidenceInputs: Record<string, Record<string, readonly string[]>> = {
  linux: {
    normal: ['psi_some_avg60', 'psi_full_avg60', 'swap_in_bytes_per_second'],
    elevated: ['psi_some_avg60', 'swap_in_bytes_per_second'],
    critical: ['psi_full_avg60', 'swap_in_bytes_per_second'],
  },
  darwin: {
    normal: ['native_pressure_level'],
    elevated: ['native_pressure_level', 'swap_in_bytes_per_second'],
    critical: ['native_pressure_level', 'swap_in_bytes_per_second'],
  },
  windows: {
    normal: ['native_pressure_level'],
    elevated: [],
    critical: ['native_pressure_level'],
  },
};

const pressureEvidenceUnits: Record<string, string> = {
  psi_some_avg60: 'percent',
  psi_full_avg60: 'percent',
  swap_in_bytes_per_second: 'bytes per second',
  native_pressure_level: 'native level',
};

/** A healthy pressure verdict requires every platform input needed to establish normal. */
export function memoryPressureEvidenceIssue(
  pressure: MemoryPressureReading | undefined,
  nowMs = Date.now(),
): string | undefined {
  if (!pressure || pressure.level === 'unknown') return undefined;
  const evidenceInputs = pressureEvidenceInputs[pressure.platform]?.[pressure.level];
  if (!evidenceInputs?.length) return 'Pressure verdict is invalid for this platform';

  const metadataIssue = observationMetadataIssue(pressure.observedAt, pressure.levelSource, nowMs);
  if (metadataIssue) return metadataIssue;
  if (!pressure.levelReason?.trim()) return 'Pressure decision reason is unavailable';

  const issueForInput = (name: string): string | undefined => {
    const signal = pressure.signals?.[name];
    if (signal?.state?.case !== 'measured') return `Pressure signal ${name} is unavailable`;
    const expectedUnit = pressureEvidenceUnits[name];
    if (!expectedUnit) return `Pressure signal ${name} has no unit contract`;
    const issue = measuredUnitEvidenceIssue(signal, expectedUnit, nowMs);
    if (issue) return issue;
    const signalObservedAt = signal.observedAt;
    if (!signalObservedAt || !pressure.observedAt) return 'Pressure observation time is unavailable';
    if (Math.abs(timestampDate(signalObservedAt).getTime() - timestampDate(pressure.observedAt).getTime()) > 1_000) {
      return 'Pressure signal time does not match the verdict time';
    }
    return undefined;
  };

  if (pressure.level === 'normal') {
    for (const name of evidenceInputs) {
      const issue = issueForInput(name);
      if (issue) return issue;
      const signal = pressure.signals?.[name];
      if (signal?.state?.case !== 'measured') return `Pressure signal ${name} is unavailable`;
      const value = signal.state.value;
      if (name.startsWith('psi_') && (value < 0 || value > 100)) return 'Pressure percentage is outside the valid 0–100% range';
      if (name === 'swap_in_bytes_per_second' && value < 0) return 'Swap-in rate is invalid';
      if (name === 'native_pressure_level') {
        const expectedNormalValue = pressure.platform === 'darwin' ? 1 : pressure.platform === 'windows' ? 0 : undefined;
        if (expectedNormalValue !== undefined && value !== expectedNormalValue) return 'Native pressure signal contradicts a normal verdict';
      }
    }
    return undefined;
  }

  return evidenceInputs.some(name => issueForInput(name) === undefined)
    ? undefined
    : 'Current pressure evidence is unavailable or stale';
}
