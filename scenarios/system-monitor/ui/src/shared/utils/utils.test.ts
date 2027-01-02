import { describe, expect, it } from 'vitest';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { buildSingleSeriesData, combineDiskSeries } from './chartData';
import { getHealthColor, getRiskLevelColor, getStatusColor } from './colors';
import { formatBytes, formatChartTime, formatDurationElapsed, formatDurationSeconds, formatInteger, formatMbPerSecond, formatMegabytes, formatOptionalNumber, formatPercentage, formatProtoTimestamp, formatTime, formatTimeLabel, formatTimestampDisplay, formatWindowLabel, getUtilizationColor, getUtilizationTone } from './formatters';
import { sortByTimestamp, toIsoString } from './timestamps';
import { bool, num, str } from './typeGuards';

describe('shared UI utility functions', () => {
  it('builds sorted and merged chart series while dropping invalid values', () => {
    expect(buildSingleSeriesData()).toEqual([]);
    expect(buildSingleSeriesData([
      { timestamp: '2026-01-02T00:00:00Z', value: 2, gapBefore: true },
      { timestamp: 'bad', value: Number.NaN },
      { timestamp: '2026-01-01T00:00:00Z', value: 1 },
    ])).toEqual([
      { timestamp: '2026-01-01T00:00:00Z', value: 1 },
      { timestamp: '2026-01-02T00:00:00Z', value: 2, gapBefore: true },
    ]);
    expect(buildSingleSeriesData([{ timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 1 }])).toEqual([
      { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 1 },
    ]);
    expect(combineDiskSeries(
      [{ timestamp: '2026-01-02T00:00:00Z', value: 3, gapBefore: true }, { timestamp: '2026-01-01T00:00:00Z', value: 1 }],
      [{ timestamp: '2026-01-02T00:00:00Z', value: 4, gapBefore: true }, { timestamp: '2026-01-03T00:00:00Z', value: 5 }],
    )).toEqual([
      { timestamp: '2026-01-01T00:00:00Z', read: 1 },
      { timestamp: '2026-01-02T00:00:00Z', read: 3, write: 4, gapBefore: true },
      { timestamp: '2026-01-03T00:00:00Z', write: 5 },
    ]);
  });

  it('keeps disk readings from distinct collection cycles separate at one timestamp', () => {
    expect(combineDiskSeries(
      [
        { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 10 },
        { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-b', value: 20 },
      ],
      [
        { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', value: 1 },
        { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-b', value: 2 },
      ],
    )).toEqual([
      { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-a', read: 10, write: 1 },
      { timestamp: '2026-01-01T00:00:00Z', cycleId: 'cycle-b', read: 20, write: 2 },
    ]);
  });

  it('maps status and utilization values to semantic colors', () => {
    expect(getRiskLevelColor('high')).toBe('var(--color-danger-foreground)');
    expect(getRiskLevelColor('medium')).toBe('var(--color-warning-foreground)');
    expect(getRiskLevelColor('low')).toBe('var(--color-success-foreground)');
    expect(getRiskLevelColor()).toBe('var(--color-text-muted)');
    expect(getRiskLevelColor('unknown')).toBe('var(--color-text-muted)');
    expect(getHealthColor(true)).toBe('var(--color-success)');
    expect(getHealthColor(false)).toBe('var(--color-danger)');
    expect(getHealthColor(undefined)).toBe('var(--color-text-muted)');
    for (const status of ['critical', 'high', 'unhealthy', 'error']) expect(getStatusColor(status)).toBe('var(--color-danger)');
    for (const status of ['medium', 'degraded', 'warning']) expect(getStatusColor(status)).toBe('var(--color-warning)');
    for (const status of ['healthy', 'low']) expect(getStatusColor(status)).toBe('var(--color-success)');
    for (const status of ['', 'unknown', 'unsupported']) expect(getStatusColor(status)).toBe('var(--color-text-muted)');
    expect(getUtilizationColor(90)).toBe('var(--color-danger)');
    expect(getUtilizationTone(90)).toBe('danger');
    expect(getUtilizationColor(75)).toBe('var(--color-warning)');
    expect(getUtilizationTone(75)).toBe('warning');
    expect(getUtilizationColor(40)).toBe('var(--color-success)');
    expect(getUtilizationTone(40)).toBe('success');
    for (const invalid of [Number.NaN, Number.POSITIVE_INFINITY, -1, 101]) {
      expect(getUtilizationColor(invalid)).toBe('var(--color-text-muted)');
      expect(getUtilizationTone(invalid)).toBeUndefined();
    }
  });

  it('formats numbers, durations, windows, timestamps, and invalid values honestly', () => {
    expect(formatBytes()).toBe('—');
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(-1)).toBe('—');
    expect(formatBytes(1024)).toBe('1.00 KiB');
    expect(formatBytes(1024 * 1024 * 100)).toBe('100 MiB');
    expect(formatMegabytes(512)).toBe('512 MB');
    expect(formatMegabytes(null)).toBe('—');
    expect(formatPercentage(12.34)).toBe('12.3%');
    expect(formatMbPerSecond(1.234)).toBe('1.23 MB/s');
    expect(formatInteger(1234.6)).toBe('1,235');
    expect(formatOptionalNumber(null)).toBe('—');
    expect(formatOptionalNumber(1.234, 2)).toBe('1.23');
    expect(formatDurationSeconds(0)).toBe('< 1s');
    expect(formatDurationSeconds(90)).toBe('1m 30s');
    expect(formatDurationSeconds(3600)).toBe('1h');
    expect(formatWindowLabel()).toBeUndefined();
    expect(formatWindowLabel(30)).toBe('Past 30s');
    expect(formatWindowLabel(300)).toBe('Past 5m');
    expect(formatWindowLabel(3600)).toBe('Past 1h');
    expect(formatWindowLabel(86400)).toBe('Past 24h');
    expect(formatWindowLabel(90)).toBe('Past 1.5m');
    expect(formatTimeLabel('bad')).toBe('bad');
    expect(formatTime('bad')).toBe('bad');
    expect(formatTimestampDisplay(undefined)).toBe('Unknown');
    expect(formatTimestampDisplay({ seconds: 0n, nanos: 0 })).toContain('1969');
    const ts = timestampFromDate(new Date('2026-01-01T00:00:00Z'));
    expect(formatProtoTimestamp(ts)).toMatch(/:00:00/);
    expect(formatDurationElapsed('bad')).toBe('unknown duration');
  });

  it('adds a date label when a history chart crosses midnight', () => {
    const beforeMidnight = new Date(2026, 11, 7, 23, 50, 0);
    const afterMidnight = new Date(2026, 11, 8, 0, 10, 0);
    const time = afterMidnight.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    const day = afterMidnight.toLocaleDateString([], { month: 'short', day: 'numeric' });

    expect(formatChartTime(afterMidnight.toISOString(), beforeMidnight.toISOString())).toBe(`${day} ${time}`);
    expect(formatChartTime(beforeMidnight.toISOString(), beforeMidnight.toISOString())).toBe(
      beforeMidnight.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
    );
  });

  it('normalizes timestamps and narrows unknown values', () => {
    expect(toIsoString()).toMatch(/T/);
    expect(toIsoString(timestampFromDate(new Date('2026-01-01T00:00:00Z')))).toBe('2026-01-01T00:00:00.000Z');
    const sorted = sortByTimestamp([{ value: 1 }, { value: 3 }, { value: 2 }], item => item.value === 2 ? Number.NaN : item.value);
    expect(sorted.map(item => item.value)).toEqual([3, 1, 2]);
    expect(str('x')).toBe('x');
    expect(str(1)).toBeUndefined();
    expect(num(1)).toBe(1);
    expect(num('1')).toBeUndefined();
    expect(bool(true)).toBe(true);
    expect(bool('true')).toBeUndefined();
  });
});
