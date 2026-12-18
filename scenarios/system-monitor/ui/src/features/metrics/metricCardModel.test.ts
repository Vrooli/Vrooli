import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { MetricValueSchema, type MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { describe, expect, it } from 'vitest';
import { resolveMetricCardMeasurement } from './metricCardModel';

const now = Date.parse('2026-12-09T12:00:00Z');
const metric = (overrides: Omit<Partial<MetricValue>, '$typeName' | '$unknown'> = {}) => create(MetricValueSchema, {
  state: { case: 'measured', value: 42 },
  units: 'percent',
  provenance: 'fixture/native-counter',
  observedAt: timestampFromDate(new Date(now - 5_000)),
  freshnessSeconds: 5,
  freshnessBudgetSeconds: 20,
  ...overrides
});

describe('signal measurement presentation', () => {
  it('distinguishes an unsettled read from a settled response with no observation', () => {
    expect(resolveMetricCardMeasurement({ type: 'cpu', loading: true, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: undefined,
      isUnavailable: false,
    });
    expect(resolveMetricCardMeasurement({ type: 'cpu', loading: false, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: 'No current reading available',
      isUnavailable: true,
    });
  });

  it.each([
    ['cpu', 'percent'],
    ['memory', 'percent'],
    ['gpu', 'percent'],
    ['disk', 'MB/s'],
    ['network', 'count'],
  ] as const)('withdraws an explicitly unavailable %s observation even when a payload contains a number', (type, units) => {
    expect(resolveMetricCardMeasurement({
      type,
      metric: metric({ units, state: { case: 'measured', value: 12 } }),
      currentUnavailableReason: 'Collector disconnected',
      nowMs: now,
    })).toMatchObject({
      resolvedValue: null,
      reason: 'Collector disconnected',
      isUnavailable: true,
    });
  });

  it.each(['cpu', 'memory', 'gpu', 'disk', 'network'] as const)(
    'never treats a missing %s observation as a measured value',
    type => { expect(resolveMetricCardMeasurement({ type, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: 'No current reading available',
      isUnavailable: true,
    }); },
  );

  it('presents a number only when its source, unit, time, and freshness are credible', () => {
    expect(resolveMetricCardMeasurement({ type: 'cpu', metric: metric(), nowMs: now })).toMatchObject({
      resolvedValue: 42,
      isUnavailable: false,
      observedAtISO: new Date(now - 5_000).toISOString(),
      evidenceSource: 'fixture/native-counter'
    });
  });

  it('withdraws stale readings and reports the evidence defect', () => {
    const stale = metric({
      observedAt: timestampFromDate(new Date(now - 25_000)),
      freshnessSeconds: 5
    });
    expect(resolveMetricCardMeasurement({ type: 'cpu', metric: stale, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: 'Measurement is stale',
      isUnavailable: true
    });
  });

  it('withdraws values outside the signal contract even when metadata is fresh', () => {
    const outOfRange = metric({ state: { case: 'measured', value: 140 } });
    expect(resolveMetricCardMeasurement({ type: 'cpu', metric: outOfRange, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: 'CPU usage cannot exceed 100%',
      isUnavailable: true
    });
    expect(resolveMetricCardMeasurement({
      type: 'network', metric: metric({ state: { case: 'measured', value: 2.5 }, units: 'count' }), nowMs: now
    })).toMatchObject({ resolvedValue: null, reason: 'Measured connection count is not a whole number', isUnavailable: true });
  });

  it.each([
    ['cpu', 'percent', -1],
    ['memory', 'percent', 100.1],
    ['gpu', 'percent', 101],
    ['disk', 'MB/s', -0.01],
    ['network', 'count', -1],
  ] as const)('rejects %s measurements outside their signal contract', (type, units, value) => {
    expect(resolveMetricCardMeasurement({
      type,
      metric: metric({ state: { case: 'measured', value }, units }),
      nowMs: now,
    })).toMatchObject({
      resolvedValue: null,
      reason: value > 100 && (type === 'cpu' || type === 'memory' || type === 'gpu')
        ? `${type === 'memory' ? 'Memory' : type.toUpperCase()} usage cannot exceed 100%`
        : type === 'network' ? 'Connection count cannot be negative'
          : type === 'disk' ? 'Disk throughput cannot be negative'
            : `${type === 'memory' ? 'Memory' : type.toUpperCase()} usage cannot be negative`,
      isUnavailable: true,
    });
  });

  it('requires the canonical unit for every typed signal', () => {
    for (const [type, expectedUnit] of Object.entries({
      cpu: 'percent', memory: 'percent', gpu: 'percent', disk: 'MB/s', network: 'count',
    }) as Array<[ 'cpu' | 'memory' | 'gpu' | 'disk' | 'network', string ]>) {
      const result = resolveMetricCardMeasurement({
        type,
        metric: metric({ units: expectedUnit === 'count' ? 'percent' : 'count' }),
        nowMs: now,
      });
      expect(result.resolvedValue, type).toBeNull();
      expect(result.isUnavailable, type).toBe(true);
    }
  });

  it('rejects a negative typed connection count even when its evidence is valid', () => {
    expect(resolveMetricCardMeasurement({
      type: 'network',
      metric: metric({ state: { case: 'measured', value: -1 }, units: 'count' }),
      nowMs: now,
    })).toMatchObject({ resolvedValue: null, isUnavailable: true });
  });

  it('does not turn unsupported readings into healthy zeroes', () => {
    const unsupported = metric({ state: { case: 'unsupportedReason', value: 'Counter unavailable' } });
    expect(resolveMetricCardMeasurement({ type: 'cpu', metric: unsupported, nowMs: now })).toMatchObject({
      resolvedValue: null,
      reason: 'Counter unavailable',
      isUnavailable: true
    });
  });
});
