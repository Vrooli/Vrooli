import { expect, it, vi } from 'vitest';
import { parseMetricsTimelineResponse } from '../../shared/api/proto-contracts/metrics-snapshot';
import { protoFetch } from '../../shared/api/apiFetch';
import { loadPage, snapshot } from './fleet';

vi.mock('../../shared/api/apiFetch', () => ({ protoFetch: vi.fn() }));

it('keeps measured zero, never backfills a missing or future observation from a scalar', () => {
  const now = Date.now();
  const timestamp = new Date(now).toISOString();
  const measured = { observedAt: timestamp, units: 'percent', cycleId: 'a', measured: 0, provenance: 'test' };
  const data = parseMetricsTimelineResponse({ samples: [
    { timestamp, cycleId: 'a', memoryUsage: 98, cpu: measured, memory: { ...measured, observedAt: new Date(now + 100).toISOString() } },
  ] });
  const result = snapshot(data, now);
  expect(result.cpu?.value).toBe(0);
  expect(result.ram).toBeUndefined();
  expect(result.series).toEqual([]);
});

it('bounds fanout and cancels outstanding reads on a page change', async () => {
  const machines = ['a','b','c','d','e'].map(id => ({
    id, name: id, online: true, status: 'online', comparison_binding: id + '/1/1', dispatchable: true, heartbeat_fresh: true,
  }));
  const pending: (() => void)[] = [];
  const publish = vi.fn();
  vi.mocked(protoFetch).mockImplementation(() => new Promise(resolve => { pending.push(() => {
    resolve({ windowSeconds: 600, sampleIntervalSeconds: 30, samples: [] });
  }); }));
  const stop = loadPage(machines, publish);
  expect(pending).toHaveLength(2);
  pending[0]?.();
  await vi.waitFor(() => { expect(pending).toHaveLength(3); });
  pending[1]?.();
  await vi.waitFor(() => { expect(pending).toHaveLength(4); });
  pending[2]?.();
  await vi.waitFor(() => { expect(publish).toHaveBeenCalledTimes(3); });
  stop();
  expect(vi.mocked(protoFetch).mock.calls[3]?.[2]?.signal?.aborted).toBe(true);
  expect(pending).toHaveLength(4);
  expect(vi.mocked(protoFetch).mock.calls[0]?.[0]).toContain('node=a&binding=a%2F1%2F1');
});
