import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import type { StorageIOInfo } from '../../types';
import { buildDiskSignal } from './diskSignalModel';

const now = new Date('2026-01-01T00:00:00Z');
const timestamp = timestampFromDate(now);
const measured = (value: number, units = 'MB/s', observedAt = timestamp, cycleId = 'disk-cycle') => ({
  state: { case: 'measured', value },
  units,
  cycleId,
  provenance: 'fixture/native',
  observedAt,
  freshnessSeconds: 0,
  freshnessBudgetSeconds: 30,
});
const storage = (readRate: unknown, writeRate: unknown) => ({ readRate, writeRate }) as StorageIOInfo;
describe('disk signal model', () => {
  it('adds rates only when both measured values share a fresh observation and unit', () => {
    const result = buildDiskSignal({
      storageIO: storage(measured(1), measured(3)),
      nowMs: now.getTime(),
    });
    expect(result.metric).toMatchObject({
      state: { case: 'measured', value: 4 },
      units: 'MB/s',
      cycleId: 'disk-cycle',
      observedAt: timestamp,
      provenance: 'fixture/native + fixture/native',
      freshnessSeconds: 0,
      freshnessBudgetSeconds: 30,
    });
  });

  it('withholds a total when read and write observations differ', () => {
    const later = timestampFromDate(new Date(now.getTime() + 1000));
    const result = buildDiskSignal({
      storageIO: storage(measured(1), measured(3, 'MB/s', later)),
      nowMs: now.getTime(),
    });
    expect(result.metric).toBeUndefined();
    expect(result.unavailableReason).toBe('Read and write rates do not share a valid observation time');
  });

  it('requires both current disk rates to belong to the same collection cycle', () => {
    const result = buildDiskSignal({
      storageIO: storage(measured(1), measured(3, 'MB/s', timestamp, 'another-cycle')),
      nowMs: now.getTime(),
    });
    expect(result.metric).toBeUndefined();
    expect(result.unavailableReason).toBe('Read and write rates do not share a collection cycle');
  });

  it('accepts paired rates when the collector omits optional cycle ids but shares observation time', () => {
    const result = buildDiskSignal({
      storageIO: storage(measured(1, 'MB/s', timestamp, ''), measured(3, 'MB/s', timestamp, '')),
      nowMs: now.getTime(),
    });
    expect(result.metric).toMatchObject({ state: { case: 'measured', value: 4 } });
    expect(result.unavailableReason).toBeUndefined();
  });

  it('does not surface cached or invalid rates as current after refresh failure', () => {
    const result = buildDiskSignal({
      storageIO: storage(measured(1), measured(3)),
      infrastructureUnavailable: true,
      nowMs: now.getTime(),
    });
    expect(result.metric).toBeUndefined();
    expect(result.unavailableReason).toBe('Disk throughput refresh failed');
  });

  it('rejects negative, wrong-unit, and stale measured rates', () => {
    const stale = { ...measured(3), freshnessSeconds: 31 };
    for (const [read, write] of [
      [measured(-1), measured(3)],
      [measured(1, 'bytes/s'), measured(3)],
      [measured(1), stale],
    ]) {
      const result = buildDiskSignal({ storageIO: storage(read, write), nowMs: now.getTime() });
      expect(result.metric).toBeUndefined();
      expect(result.unavailableReason).toContain('evidence is invalid');
    }
  });

  it('preserves a collector reason instead of replacing it with a generic empty state', () => {
    const reason = 'A second disk counter sample is required';
    const result = buildDiskSignal({
      storageIO: storage({ state: { case: 'notYetSampledReason', value: reason } }, { state: { case: 'notYetSampledReason', value: reason } }),
      nowMs: now.getTime(),
    });
    expect(result.unavailableReason).toBe(reason);
  });

});
