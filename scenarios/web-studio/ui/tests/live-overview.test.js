import { expect, it, vi } from 'vitest';
import { liveOverview } from '../src/live-overview.js';

it('ignores unrelated server updates and retries after a disconnected poll', async () => {
  const apply = vi.fn();
  const read = vi.fn().mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ workOrder: ['a'], server: { uptime: 10 } })
    .mockResolvedValue({ workOrder: ['a'], reviews: [{ id: 'new' }] });
  const live = liveOverview(read, () => true, apply);
  live.remember({ workOrder: ['a'] });
  await live.poll();
  await live.poll();
  expect(apply).not.toHaveBeenCalled();
  await live.poll();
  await live.poll();
  expect(apply).toHaveBeenCalledTimes(1);
  expect(apply.mock.calls[0][0].reviews[0].id).toBe('new');
});

it('suppresses overlapping reads and stale responses after edits or navigation', async () => {
  let eligible = false;
  const read = vi.fn(async () => ({ workOrder: ['a'] }));
  const apply = vi.fn();
  const live = liveOverview(read, () => eligible, apply);
  await live.poll();
  expect(read).not.toHaveBeenCalled();
  eligible = true;
  const first = live.poll();
  const overlap = live.poll();
  await live.foreground(async () => {});
  await Promise.all([first, overlap]);
  expect(read).toHaveBeenCalledTimes(1);
  const second = live.poll();
  eligible = false;
  await second;
  expect(apply).not.toHaveBeenCalled();
  eligible = true;
  await live.poll();
  expect(apply).toHaveBeenCalledTimes(1);
});
