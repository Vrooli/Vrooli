import { renderHook, act, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useCapacityInsights, useWorkloads } from './useCapacityInsights';

const mocks = vi.hoisted(() => ({ fetchCapacityUsage: vi.fn(), fetchCapacityQueue: vi.fn(), fetchCapacityFootprints: vi.fn(), fetchCapacityConsumers: vi.fn(), usePolling: vi.fn() }));
vi.mock('../api', () => ({ fetchCapacityUsage: mocks.fetchCapacityUsage, fetchCapacityQueue: mocks.fetchCapacityQueue, fetchCapacityFootprints: mocks.fetchCapacityFootprints, fetchCapacityConsumers: mocks.fetchCapacityConsumers }));
vi.mock('../../../shared/hooks/usePolling', () => ({ usePolling: mocks.usePolling }));
vi.mock('../../../shared/api/apiFetch', () => ({
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : typeof error === 'object' && error !== null && 'error' in error ? String(error.error) : fallback,
}));

describe('useCapacityInsights', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.fetchCapacityUsage.mockResolvedValue({ quietHours: '23:00-07:00', pools: [] });
    mocks.fetchCapacityQueue.mockResolvedValue({ waiting: [], running: [], finished: [] });
    mocks.fetchCapacityFootprints.mockResolvedValue([{ resource: 'ollama', samples: 4n }]);
    mocks.fetchCapacityConsumers.mockResolvedValue({ units: 2, sort: 'memory', rankings: [], consumers: [] });
  });

  afterEach(() => { vi.useRealTimers(); });

  it('loads the usage record, queue and sizing evidence together and polls once a minute by default', async () => {
    const { result } = renderHook(() => useCapacityInsights());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(result.current.usage).toEqual({ quietHours: '23:00-07:00', pools: [] });
    expect(result.current.queue).toEqual({ waiting: [], running: [], finished: [] });
    expect(result.current.footprints).toEqual([{ resource: 'ollama', samples: 4n }]);
    expect(mocks.fetchCapacityUsage).toHaveBeenCalledWith(expect.any(AbortSignal), true);
    expect(mocks.fetchCapacityConsumers).not.toHaveBeenCalled();
    expect(mocks.usePolling).toHaveBeenCalledWith(expect.any(Function), 60_000, true);
  });

  it('keeps the last good read when a later one fails, and reports each failure on its own', async () => {
    const { result } = renderHook(() => useCapacityInsights(5_000));
    await waitFor(() => { expect(result.current.usage).not.toBeNull(); });

    mocks.fetchCapacityUsage.mockRejectedValueOnce(new Error('usage store locked'));
    await act(async () => { await result.current.refresh(); });
    expect(result.current.usageError).toBe('usage store locked');
    expect(result.current.queueError).toBeNull();
    expect(result.current.usage).toEqual({ quietHours: '23:00-07:00', pools: [] });

    mocks.fetchCapacityQueue.mockRejectedValueOnce('not an error object');
    await act(async () => { await result.current.refresh(); });
    expect(result.current.usageError).toBeNull();
    expect(result.current.queueError).toBe('Failed to read the deferred-work queue');

    mocks.fetchCapacityFootprints.mockRejectedValueOnce(new Error('store busy'));
    await act(async () => { await result.current.refresh(); });
    expect(result.current.footprintsError).toBe('store busy');
    expect(result.current.footprints).toEqual([{ resource: 'ollama', samples: 4n }]);
    expect(result.current.queueError).toBeNull();

    mocks.fetchCapacityUsage.mockRejectedValueOnce(new DOMException('cancelled', 'AbortError'));
    await act(async () => { await result.current.refresh(); });
    expect(result.current.usageError).toBeNull();
  });

  it('switches between complete server rankings without sampling again', async () => {
    mocks.fetchCapacityConsumers.mockResolvedValue({ sort: 'memory', consumers: [{ name: 'largest' }],
      rankings: [{ sort: 'cpu', consumers: [{ name: 'busiest' }] }, { sort: 'tasks', consumers: [{ name: 'most' }] }] });
    const { result } = renderHook(() => useWorkloads());
    await waitFor(() => { expect(result.current.consumers?.sort).toBe('memory'); });
    for (const order of ['cpu', 'tasks', 'memory'] as const) {
      act(() => { result.current.chooseConsumersOrder(order); });
      expect(result.current.consumersOrder).toBe(order);
      expect(result.current.consumers?.consumers[0]?.name).toBe('largest');
    }
    expect(mocks.fetchCapacityConsumers).toHaveBeenCalledTimes(1);
  });

  it('re-reads only the units, in the order chosen, and keeps polling in that order', async () => {
    const { result } = renderHook(() => useWorkloads());
    await waitFor(() => { expect(result.current.consumers).not.toBeNull(); });
    expect(result.current.consumersOrder).toBe('memory');

    mocks.fetchCapacityConsumers.mockResolvedValue({ units: 2, sort: 'cpu', rankings: [], consumers: [] });
    act(() => { result.current.chooseConsumersOrder('cpu'); });
    expect(result.current.consumersOrder).toBe('cpu');
    await waitFor(() => { expect(result.current.consumers?.sort).toBe('cpu'); });
    expect(mocks.fetchCapacityConsumers).toHaveBeenLastCalledWith('cpu', expect.any(AbortSignal));
    expect(mocks.fetchCapacityUsage).not.toHaveBeenCalled();

    await act(async () => { await result.current.refresh(); });
    expect(mocks.fetchCapacityConsumers).toHaveBeenLastCalledWith('cpu', expect.any(AbortSignal));
  });

  it('reports a failed units read on its own and keeps the last good reading', async () => {
    const { result } = renderHook(() => useWorkloads());
    await waitFor(() => { expect(result.current.consumers).not.toBeNull(); });

    mocks.fetchCapacityConsumers.mockRejectedValueOnce(new Error('host units unreadable'));
    await act(async () => { await result.current.refresh(); });
    expect(result.current.consumersError).toBe('host units unreadable');
    expect(result.current.consumers?.units).toBe(2);
    expect(result.current.isConsumersLoading).toBe(false);
    expect(mocks.fetchCapacityQueue).not.toHaveBeenCalled();

    await act(async () => { await result.current.refresh(); });
    expect(result.current.consumersError).toBeNull();
  });

  it('releases all loading states when capacity observations stall', async () => {
    vi.useFakeTimers();
    const stalled = () => new Promise(() => {});
    mocks.fetchCapacityUsage.mockImplementation(stalled);
    mocks.fetchCapacityQueue.mockImplementation(stalled);
    mocks.fetchCapacityFootprints.mockImplementation(stalled);
    mocks.fetchCapacityConsumers.mockImplementation(stalled);
    const { result } = renderHook(() => useCapacityInsights());

    const workloads = renderHook(() => useWorkloads());
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000); });

    expect(result.current.isLoading).toBe(false);
    expect(workloads.result.current.isConsumersLoading).toBe(false);
    expect(result.current.usageError).toBe('Request timed out');
    expect(result.current.queueError).toBe('Request timed out');
    expect(result.current.footprintsError).toBe('Request timed out');
    expect(workloads.result.current.consumersError).toBe('Request timed out');
  });
});
