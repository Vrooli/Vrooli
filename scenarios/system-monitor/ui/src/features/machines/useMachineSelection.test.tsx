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

  it('keeps only local evidence while Bridge is unavailable and recovers on retry', async () => {
    const local = { ...machine(''), remote_unavailable: true };
    fetchMachines.mockReset().mockResolvedValueOnce([local, machine('node-a')])
      .mockResolvedValueOnce([machine(''), machine('node-a')]);
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={['/fleet?machine=node-a']}>{children}</MemoryRouter>
    );
    const { result } = renderHook(useMachineSelection, { wrapper });
    await waitFor(() => { expect(result.current.discovery).toBe('error'); });
    expect(result.current.machines).toEqual([local]);
    expect(result.current.selectedMachine).toBeUndefined();
    act(() => { result.current.retryDiscovery(); });
    await waitFor(() => { expect(result.current.selectedMachine?.id).toBe('node-a'); });
  });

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

  it.each([
    ['/metrics/disk', 'disk_mount=%2Fprivate&disk_depth=4&disk_files=true'],
    ['/logs', 'unit=a&unit=b&grep=private&boot=previous&cursor=private'],
  ])('clears host-specific requests when switching from a remote %s link', (path, query) => {
    fetchMachines.mockReset().mockReturnValue(new Promise(() => {}));
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={[`${path}?machine=node-a&${query}&range=1h&motion=off`]}>{children}</MemoryRouter>
    );
    const { result } = renderHook(() => ({ selection: useMachineSelection(), location: useLocation() }), { wrapper });
    act(() => { result.current.selection.selectMachine(''); });
    expect(result.current.location.search).toBe('?range=1h&motion=off');
    expect(result.current.location.pathname).toBe(path);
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

  it('discards late rental terms while hidden and rechecks ownership on return', async () => {
    const pending = deferred<Machine[]>();
    const old: Machine = { ...machine('vm'), rental: {
      provider: 'adopted-vps', currency: 'EUR', monthly_minor: 599,
      tax_basis: 'pre-tax', price_observed_at: '2026-10-01T00:00:00Z',
    } };
    fetchMachines.mockReset().mockResolvedValueOnce([old]).mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce([machine('vm')]);
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
    const wrapper = ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={['/fleet']}>{children}</MemoryRouter>
    );
    try {
      const { result } = renderHook(useMachineSelection, { wrapper });
      await waitFor(() => { expect(result.current.machines[0]?.rental).toBeDefined(); });
      act(() => { result.current.retryDiscovery(); });
      expect(fetchMachines).toHaveBeenCalledTimes(2);
      visibility.mockReturnValue('hidden');
      act(() => { document.dispatchEvent(new Event('visibilitychange')); });
      await act(async () => { pending.resolve([old]); await pending.promise; });
      expect(result.current.machines[0]).toEqual(machine('vm'));
      expect(fetchMachines).toHaveBeenCalledTimes(2);
      visibility.mockReturnValue('visible');
      act(() => { document.dispatchEvent(new Event('visibilitychange')); });
      await waitFor(() => { expect(result.current.discovery).toBe('ready'); });
      expect(fetchMachines).toHaveBeenCalledTimes(3);
      expect(result.current.machines[0]).toEqual(machine('vm'));
    } finally {
      visibility.mockRestore();
    }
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
