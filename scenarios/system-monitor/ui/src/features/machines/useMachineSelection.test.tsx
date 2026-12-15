import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Machine } from '../../types';
import { useMachineSelection } from './useMachineSelection';
import { REQUEST_DEADLINE_MS } from '../../shared/asyncRequest';

const { fetchMachines } = vi.hoisted(() => ({ fetchMachines: vi.fn<() => Promise<Machine[]>>() }));
vi.mock('./api', () => ({ fetchMachines }));

const machine = (id: string): Machine => ({
  id, name: id, online: true, heartbeat_fresh: true, dispatchable: true, status: 'ready',
});
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(done => { resolve = done; });
  return { promise, resolve };
};

describe('useMachineSelection', () => {
  afterEach(() => { vi.useRealTimers(); });

  it('keeps the URL as scope and ignores inventory responses from a superseded retry', async () => {
    const first = deferred<Machine[]>();
    const second = deferred<Machine[]>();
    fetchMachines.mockReset().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={['/logs?machine=node-a&range=1h#diagnostics']}>
        {children}
      </MemoryRouter>
    );
    const { result } = renderHook(() => ({ selection: useMachineSelection(), location: useLocation() }), { wrapper });

    expect(result.current.selection.selectedMachineID).toBe('node-a');
    expect(result.current.selection.discovery).toBe('loading');
    act(() => { result.current.selection.retryDiscovery(); });
    await waitFor(() => { expect(fetchMachines).toHaveBeenCalledTimes(2); });

    await act(async () => { first.resolve([machine('stale-node')]); await first.promise; });
    expect(result.current.selection.discovery).toBe('loading');
    expect(result.current.selection.machines).toEqual([]);

    await act(async () => { second.resolve([machine('node-a')]); await second.promise; });
    expect(result.current.selection.discovery).toBe('ready');
    expect(result.current.selection.selectedMachine?.id).toBe('node-a');

    act(() => { result.current.selection.selectMachine('node-b'); });
    expect(result.current.location.pathname).toBe('/logs');
    expect(result.current.location.search).toBe('?machine=node-b&range=1h');
    expect(result.current.location.hash).toBe('#diagnostics');

    act(() => { result.current.selection.selectMachine(''); });
    expect(result.current.selection.selectedMachineID).toBe('');
    expect(result.current.location.pathname).toBe('/logs');
    expect(result.current.location.search).toBe('?range=1h');
    expect(result.current.location.hash).toBe('#diagnostics');
  });

  it('preserves an unverified requested machine when inventory lookup fails', async () => {
    fetchMachines.mockReset().mockRejectedValue(new Error('offline'));
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={['/?machine=missing-node']}>
        {children}
      </MemoryRouter>
    );
    const { result } = renderHook(() => useMachineSelection(), { wrapper });

    await waitFor(() => { expect(result.current.discovery).toBe('error'); });
    expect(result.current.selectedMachineID).toBe('missing-node');
    expect(result.current.selectedMachine).toBeUndefined();
  });

  it('ends a stalled machine inventory read instead of waiting forever', async () => {
    vi.useFakeTimers();
    fetchMachines.mockReset().mockReturnValue(new Promise(() => {}));
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={['/?machine=node-a']}>
        {children}
      </MemoryRouter>
    );
    const { result } = renderHook(() => useMachineSelection(), { wrapper });

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    expect(result.current.discovery).toBe('error');
    expect(result.current.selectedMachineID).toBe('node-a');
  });
});
