import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { DiskInfoSchema, MemoryPressureReadingSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { MetricValueSchema, type MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { diskUsageEvidenceIssue, formatMetricValueLabel, measuredEvidenceIssue, measuredValue, memoryPressureEvidenceIssue } from './metricEvidence';

const now = Date.parse('2026-12-09T12:00:00Z');

function sample(overrides: Omit<Partial<MetricValue>, '$typeName' | '$unknown'> = {}) {
  return create(MetricValueSchema, {
    state: { case: 'measured', value: 42 },
    units: 'percent',
    provenance: 'fixture/native-counter',
    observedAt: timestampFromDate(new Date(now - 5_000)),
    freshnessSeconds: 5,
    freshnessBudgetSeconds: 20,
    ...overrides,
  });
}

function linuxNormalPressure(signals: Record<string, ReturnType<typeof sample>>) {
  return create(MemoryPressureReadingSchema, {
    level: 'normal',
    platform: 'linux',
    levelSource: 'linux psi + swap-in rate',
    levelReason: 'PSI and swap-in are below elevated boundaries',
    observedAt: timestampFromDate(new Date(now - 5_000)),
    signals,
  });
}

function normalLinuxSignals() {
  return {
    psi_some_avg60: sample({ units: 'percent' }),
    psi_full_avg60: sample({ units: 'percent' }),
    swap_in_bytes_per_second: sample({ units: 'bytes per second' }),
  };
}

describe('metric freshness evidence', () => {
  it('keeps a measured observation available inside its signal budget', () => {
    expect(measuredValue(sample(), now)).toBe(42);
  });

  it('ages a measured observation out even when server refresh stops', () => {
    const metric = sample({
      observedAt: timestampFromDate(new Date(now - 21_000)),
      freshnessSeconds: 5,
    });
    expect(measuredValue(metric, now)).toBeUndefined();
    expect(measuredEvidenceIssue(metric, now)).toBe('Measurement is stale');
  });

  it('fails closed when the signal has no usable freshness budget', () => {
    for (const freshnessBudgetSeconds of [undefined, 0, -1, Number.NaN]) {
      const metric = sample({ freshnessBudgetSeconds });
      expect(measuredValue(metric, now)).toBeUndefined();
      expect(measuredEvidenceIssue(metric, now)).toBe('Measurement freshness limit is unavailable');
    }
  });

  it('formats typed states without turning missing or invalid evidence into measurements', () => {
    expect(formatMetricValueLabel(undefined)).toBe('not yet sampled');
    expect(formatMetricValueLabel(sample(), { nowMs: now, suffix: ' MB/s', decimals: 2 })).toBe('42.00 MB/s');
    expect(formatMetricValueLabel(sample({
      state: { case: 'measured', value: Number.NaN },
    }), { nowMs: now })).toBe('Measured value is invalid');
    expect(formatMetricValueLabel(sample({
      observedAt: timestampFromDate(new Date(now - 21_000)),
    }), { nowMs: now })).toBe('Measurement is stale');
    expect(formatMetricValueLabel(create(MetricValueSchema, {
      state: { case: 'unsupportedReason', value: 'host API unavailable' },
    }))).toBe('unsupportedReason: host API unavailable');
  });

  it('does not attach a caller unit to a measured value with a different source unit', () => {
    const rate = sample({ units: 'Mbps' });
    expect(formatMetricValueLabel(rate, { expectedUnit: 'MB/s', suffix: ' MB/s', nowMs: now }))
      .toBe('Measurement unit does not match expected MB/s');
    expect(formatMetricValueLabel(rate, { expectedUnit: 'Mbps', suffix: ' Mbps', nowMs: now }))
      .toBe('42.0 Mbps');
  });

  it.each([
    { state: { case: 'unsupportedReason' as const, value: 'host API unavailable' }, expected: 'unsupportedReason: host API unavailable (fixture/native-counter)' },
    { state: { case: 'failedError' as const, value: 'permission denied' }, expected: 'failedError: permission denied (fixture/native-counter)' },
  ])('does not format unsupported or failed observations as numeric measurements', ({ state, expected }) => {
    const label = formatMetricValueLabel(sample({ state }), { expectedUnit: 'percent', suffix: '%', nowMs: now });
    expect(label).toBe(expected);
    expect(label).not.toContain('42.0%');
  });

  it('expires mounted-volume capacity from its own observation timestamp', () => {
    const staleDisk = create(DiskInfoSchema, {
      status: 'measured',
      used: 8n,
      total: 10n,
      available: 2n,
      percent: 80,
      provenance: 'fixture/statfs',
      observedAt: timestampFromDate(new Date(now - 21_000)),
      freshnessBudgetSeconds: 20,
    });
    expect(diskUsageEvidenceIssue(staleDisk, now)).toBe('Disk capacity observation is stale');
    expect(diskUsageEvidenceIssue(create(DiskInfoSchema, { ...staleDisk, freshnessBudgetSeconds: 0 }), now)).toBe('Disk freshness limit is unavailable');
  });

  it('requires fresh, same-time platform inputs before showing normal memory pressure', () => {
    expect(memoryPressureEvidenceIssue(linuxNormalPressure(normalLinuxSignals()), now)).toBeUndefined();
    expect(memoryPressureEvidenceIssue(linuxNormalPressure({
      psi_some_avg60: sample({ units: 'percent' }),
      swap_in_bytes_per_second: sample({ units: 'bytes per second' }),
    }), now)).toBe('Pressure signal psi_full_avg60 is unavailable');

    const staleAt = timestampFromDate(new Date(now - 21_000));
    expect(memoryPressureEvidenceIssue(linuxNormalPressure({
      ...normalLinuxSignals(),
      psi_full_avg60: sample({ units: 'percent', observedAt: staleAt }),
    }), now)).toBe('Measurement is stale');

    expect(memoryPressureEvidenceIssue(linuxNormalPressure({
      ...normalLinuxSignals(),
      swap_in_bytes_per_second: sample({ units: 'percent' }),
    }), now)).toBe('Measurement unit does not match expected bytes per second');
  });

  it('rejects pressure signals whose observation time differs from the verdict', () => {
    const pressure = create(MemoryPressureReadingSchema, {
      level: 'normal',
      platform: 'linux',
      levelSource: 'linux psi + swap-in rate',
      levelReason: 'PSI and swap-in are below elevated boundaries',
      observedAt: timestampFromDate(new Date(now - 5_000)),
      signals: {
        ...normalLinuxSignals(),
        psi_full_avg60: sample({ units: 'percent', observedAt: timestampFromDate(new Date(now - 10_000)) }),
      },
    });
    expect(memoryPressureEvidenceIssue(pressure, now)).toBe('Pressure signal time does not match the verdict time');
  });

  it('checks native pressure categories before accepting a normal verdict', () => {
    const nativePressure = (platform: 'darwin' | 'windows', value: number) => create(MemoryPressureReadingSchema, {
      level: 'normal',
      platform,
      levelSource: 'native memory pressure',
      levelReason: 'native pressure is normal',
      observedAt: timestampFromDate(new Date(now - 5_000)),
      signals: { native_pressure_level: sample({ units: 'native level', state: { case: 'measured', value } }) },
    });
    expect(memoryPressureEvidenceIssue(nativePressure('darwin', 1), now)).toBeUndefined();
    expect(memoryPressureEvidenceIssue(nativePressure('darwin', 2), now)).toBe('Native pressure signal contradicts a normal verdict');
    expect(memoryPressureEvidenceIssue(nativePressure('windows', 0), now)).toBeUndefined();
  });
});
