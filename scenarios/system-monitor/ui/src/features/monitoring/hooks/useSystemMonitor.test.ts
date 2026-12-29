import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { createElement, StrictMode, startTransition, Suspense, useLayoutEffect, useState, type ReactNode } from 'react';
import { fireEvent, renderHook, screen, waitFor, act } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { useSystemMonitor } from './useSystemMonitor';
import { deriveOverviewAssessment } from '../components/overviewAssessmentModel';
import { parseMetricsResponse } from '../../../shared/api/current-metrics-contract';

const mocks = vi.hoisted(() => ({
  protoFetch: vi.fn(),
  checkHealth: vi.fn(),
  refreshHealth: vi.fn(),
  toggleMonitoring: vi.fn(),
  usePolling: vi.fn(),
  appendGpuPoint: vi.fn(),
  appendDiskPoints: vi.fn(),
  fetchMetricsTimeline: vi.fn(),
  clearHistory: vi.fn(),
  invalidatePending: vi.fn(),
  showApiError: vi.fn(),
}));

const localSubject: { node?: string } = {};

vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  toApiError: (error: unknown) => ({ error: error instanceof Error ? error.message : 'request failed' }),
}));
vi.mock('../../../shared/hooks/usePolling', () => ({ usePolling: mocks.usePolling }));
vi.mock('./useHealthCheck', () => ({
  useHealthCheck: () => ({
    healthStatus: { status: 'healthy' },
    healthError: null,
    isCheckingHealth: false,
    checkHealth: mocks.checkHealth,
    refreshHealth: mocks.refreshHealth,
    toggleMonitoring: mocks.toggleMonitoring,
  }),
}));
vi.mock('../../../shared/notifications/useApiErrorNotification', () => ({
  useApiErrorNotification: () => mocks.showApiError,
}));
vi.mock('./useMetricHistory', () => ({
  useMetricHistory: () => ({
    metricHistory: { windowSeconds: 60, sampleIntervalSeconds: 5, cpu: [], memory: [], network: [] },
    historyLoading: false,
    fetchMetricsTimeline: mocks.fetchMetricsTimeline,
    clearHistory: mocks.clearHistory,
    invalidatePending: mocks.invalidatePending,
    appendGpuPoint: mocks.appendGpuPoint,
    appendDiskPoints: mocks.appendDiskPoints,
  }),
}));

const fixtureNow = Date.now() - 30_000;
const requestWithSignal = expect.objectContaining({ signal: expect.anything() });
const ts = timestampFromDate(new Date(fixtureNow));
const isoTimestamp = (value: typeof ts) => new Date(Number(value.seconds) * 1000 + value.nanos / 1_000_000).toISOString();
interface ReplayEvent {
  type: string;
  host: string;
  cycle?: string;
  at: string;
  observed_at?: string;
  value?: number;
}
const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value);
const isReplayEvent = (value: unknown): value is ReplayEvent => isRecord(value)
  && typeof value.type === 'string'
  && typeof value.host === 'string'
  && typeof value.at === 'string'
  && (value.cycle === undefined || typeof value.cycle === 'string')
  && (value.observed_at === undefined || typeof value.observed_at === 'string')
  && (value.value === undefined || typeof value.value === 'number');
const replayDocument: unknown = JSON.parse(readFileSync(resolve(process.cwd(), '../bas/presentation/combined-machine-replay.json'), 'utf8'));
const replayEventsValue = isRecord(replayDocument) ? replayDocument.events : undefined;
if (!Array.isArray(replayEventsValue)) throw new Error('Combined machine replay has no event list.');
const replayCandidates: unknown[] = replayEventsValue;
if (!replayCandidates.every(isReplayEvent)) throw new Error('Combined machine replay contains an invalid event.');
const replayEvents: ReplayEvent[] = replayCandidates;
const replayEvent = (type: string, host: string, cycle?: string): ReplayEvent => {
  const event = replayEvents.find(candidate => candidate.type === type && candidate.host === host && (!cycle || candidate.cycle === cycle));
  if (!event) throw new Error(`Combined machine replay is missing ${type} for ${host}${cycle ? ` (${cycle})` : ''}.`);
  return event;
};
const replayValue = (event: ReplayEvent): number => {
  if (event.value === undefined) throw new Error(`Combined machine replay ${event.type} for ${event.host} has no value.`);
  return event.value;
};
const replayObservedAt = (event: ReplayEvent): string => {
  if (event.observed_at === undefined) throw new Error(`Combined machine replay ${event.type} for ${event.host} has no observation time.`);
  return event.observed_at;
};

const successPayloads = () => ({
  metrics: { timestamp: ts, gpuUsage: 12, gpu: { observedAt: ts, provenance: 'fixture/gpu', units: 'percent', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 12 } } },
  detailed: { timestamp: ts, memoryDetails: { diskUsage: { percent: 70 } } },
  processes: { processHealth: { totalProcesses: 1 } },
  infrastructure: { timestamp: ts, storageIo: { readMbPerSec: 1, writeMbPerSec: 2, readRate: { cycleId: 'disk-cycle', observedAt: ts, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 1 } }, writeRate: { cycleId: 'disk-cycle', observedAt: ts, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 2 } } } },
  investigations: [
    { id: 'new', startTime: ts },
    { id: 'unknown', startTime: undefined },
  ],
});

describe('useSystemMonitor', () => {
  beforeEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
    mocks.checkHealth.mockResolvedValue(true);
    mocks.refreshHealth.mockResolvedValue(undefined);
    mocks.toggleMonitoring.mockResolvedValue(undefined);
    mocks.fetchMetricsTimeline.mockResolvedValue(undefined);
    const payloads = successPayloads();
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url.includes('/metrics/current')) return Promise.resolve(payloads.metrics);
      if (url.includes('/metrics/detailed')) return Promise.resolve(payloads.detailed);
      if (url.includes('/metrics/processes')) return Promise.resolve(payloads.processes);
      if (url.includes('/metrics/infrastructure')) return Promise.resolve(payloads.infrastructure);
      if (url.includes('/investigations')) return Promise.resolve(payloads.investigations);
      if (url.includes('/maintenance/state')) return Promise.resolve({ maintenanceState: 'inactive', success: true });
      return Promise.resolve({});
    });
  });

  it.each([
    [['notYetSampledReason'], 2],
    [['measured', 'notYetSampledReason'], 1],
    [['unsupportedReason'], 1],
    [[], 1],
  ] as [string[], number][])('bounds detail warmup for CPU evidence %j', async (states, expected) => {
    const payloads = successPayloads();
    const topProcesses = states.map(kind => ({ cpuSecondsState: { state: { case: kind } } }));
    let reads = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/detailed') {
        reads++;
        return Promise.resolve({ ...payloads.detailed, cpuDetails: { topProcesses } });
      }
      return Promise.resolve(url === '/metrics/current' ? payloads.metrics : {});
    });
    const { result } = renderHook(() => useSystemMonitor(300));
    await waitFor(() => { expect(result.current.detailedMetrics).toBeTruthy(); });
    expect(reads).toBe(1);
    const tick = mocks.usePolling.mock.calls.filter(([, interval]) => interval === 5000).at(-1)?.[0] as () => Promise<unknown>;
    await act(async () => { await tick(); });
    await act(async () => { await tick(); });
    expect(reads).toBe(expected);
  });

  it('loads supplemental telemetry independently, updates history, and refreshes', async () => {
    const { result } = renderHook(() => useSystemMonitor(300));

    // The fixture's cached 60-second window does not match this 300-second
    // view. Keep the slot pending until matching history exists.
    expect(result.current.historyLoading).toBe(true);

    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(result.current.historyLoading).toBe(true);
    await waitFor(() => {
      expect(result.current.detailedMetrics).toBeTruthy();
      expect(result.current.investigations).toHaveLength(2);
    });
    expect(result.current.metrics).toBeTruthy();
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(1);
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(300, undefined, undefined);

    await act(async () => { await result.current.refresh(); });

    await waitFor(() => {
      expect(result.current.detailedMetrics).toBeTruthy();
      expect(result.current.investigations).toHaveLength(2);
    }, { timeout: 5000 });
    expect(result.current.processMonitorData).toBeTruthy();
    expect(result.current.infrastructureData).toBeTruthy();
    expect(mocks.appendGpuPoint).toHaveBeenCalled();
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/detailed', expect.anything(), requestWithSignal);
    expect(mocks.appendDiskPoints).toHaveBeenCalledWith(expect.any(String), 1, 2, false, 'disk-cycle');
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(300, undefined, undefined);
  });

  it('retries infrastructure without refetching unrelated telemetry or history', async () => {
    const { result } = renderHook(() => useSystemMonitor(300));
    await waitFor(() => { expect(result.current.infrastructureData).toBeTruthy(); });
    mocks.protoFetch.mockClear();
    mocks.fetchMetricsTimeline.mockClear();

    await act(async () => { await result.current.refreshInfrastructure(); });

    expect(mocks.protoFetch).toHaveBeenCalledTimes(1);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/infrastructure', expect.anything(), requestWithSignal);
    expect(mocks.fetchMetricsTimeline).not.toHaveBeenCalled();
  });

  it('retries device graph without refetching unrelated telemetry or history', async () => {
    const graph = { available: true, devices: [{ id: 'known-device' }], subsystems: [] };
    const originalFetch = mocks.protoFetch.getMockImplementation();
    mocks.protoFetch.mockImplementation((url: string, parser: unknown, options?: unknown) =>
      url === '/metrics/devices' ? Promise.resolve(graph) : originalFetch?.(url, parser, options));
    const { result } = renderHook(() => useSystemMonitor(300));
    await waitFor(() => { expect(result.current.deviceGraph?.devices[0]?.id).toBe('known-device'); });
    mocks.protoFetch.mockClear();
    mocks.fetchMetricsTimeline.mockClear();

    await act(async () => { await result.current.refreshDeviceGraph(); });

    expect(result.current.deviceGraph?.devices[0]?.id).toBe('known-device');
    expect(mocks.protoFetch).toHaveBeenCalledOnce();
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/devices', expect.anything(), requestWithSignal);
    expect(mocks.fetchMetricsTimeline).not.toHaveBeenCalled();

    const lastGraph = result.current.deviceGraph;
    mocks.protoFetch.mockRejectedValueOnce(new Error('collector timed out'));
    await act(async () => { await result.current.refreshDeviceGraph(); });
    expect(result.current.deviceGraph).toBe(lastGraph);
    expect(result.current.subsystemErrors.deviceGraph?.error).toBe('collector timed out');
  });

  it('collects process inventory only on CPU diagnosis and discards a late response after leaving', async () => {
    const payloads = successPayloads();
    const originalFetch = mocks.protoFetch.getMockImplementation();
    let finishProcesses!: (value: typeof payloads.processes) => void;
    mocks.protoFetch.mockImplementation((url: string, parser: unknown, options?: unknown) => {
      if (url === '/metrics/processes') return new Promise(resolve => { finishProcesses = resolve; });
      return originalFetch?.(url, parser, options);
    });
    const { result, rerender } = renderHook(({ processes }: { processes: boolean }) =>
      useSystemMonitor(300, { active: true, processes }), { initialProps: { processes: false } });

    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(mocks.protoFetch).not.toHaveBeenCalledWith('/metrics/processes', expect.anything(), expect.anything());

    rerender({ processes: true });
    await waitFor(() => { expect(finishProcesses).toBeTypeOf('function'); });
    const processRequest = mocks.protoFetch.mock.calls.find(([url]) => url === '/metrics/processes');
    const signal = (processRequest?.[2] as { signal: AbortSignal }).signal;

    rerender({ processes: false });
    expect(signal.aborted).toBe(true);
    await act(async () => { finishProcesses(payloads.processes); await Promise.resolve(); });
    expect(result.current.processMonitorData).toBeNull();
  });

  it('does not make supplemental telemetry wait for a slow current-metrics request', async () => {
    let finishCurrent!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    const payloads = successPayloads();
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current') return new Promise(resolve => { finishCurrent = resolve; });
      if (url === '/metrics/detailed') return Promise.resolve(payloads.detailed);
      if (url === '/metrics/processes') return Promise.resolve(payloads.processes);
      if (url === '/metrics/infrastructure') return Promise.resolve(payloads.infrastructure);
      if (url === '/investigations?limit=10') return Promise.resolve(payloads.investigations);
      if (url === '/metrics/devices') return Promise.resolve({ available: true, devices: [], subsystems: [] });
      return Promise.resolve({});
    });

    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => {
      expect(result.current.detailedMetrics).toBeTruthy();
      expect(result.current.processMonitorData).toBeTruthy();
      expect(result.current.infrastructureData).toBeTruthy();
      expect(result.current.investigations).toHaveLength(2);
    });
    expect(finishCurrent).toBeTypeOf('function');
    expect(result.current.metrics).toBeNull();
    expect(result.current.isLoading).toBe(true);

    await act(async () => { finishCurrent(payloads.metrics); await Promise.resolve(); });
    expect(result.current.metrics).toBeTruthy();
    expect(result.current.isLoading).toBe(false);
  });

  it('turns a stalled current-metrics request into a retryable failure instead of endless loading', async () => {
    vi.useFakeTimers();
    const payloads = successPayloads();
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/current')
      ? new Promise(() => undefined)
      : Promise.resolve(url.includes('/metrics/detailed') ? payloads.detailed
        : url.includes('/metrics/infrastructure') ? payloads.infrastructure
          : url.includes('/investigations') ? payloads.investigations : {}));

    const { result } = renderHook(() => useSystemMonitor());
    await act(async () => { await vi.advanceTimersByTimeAsync(15_000); });

    expect(result.current.isLoading).toBe(false);
    expect(result.current.subsystemErrors.metrics).toMatchObject({
      error: 'Request timed out',
      detail: { code: 'network', message: 'No response after 15 seconds.', retryable: true },
    });
    const request = mocks.protoFetch.mock.calls.find(([url]) => url.includes('/metrics/current'));
    expect(request?.[2]?.signal.aborted).toBe(true);
  });

  it('keeps the first-read state while an explicit retry meets the in-flight read', async () => {
    let finishCurrent!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? new Promise(resolve => { finishCurrent = resolve; })
      : Promise.resolve({}));

    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(finishCurrent).toBeTypeOf('function'); });
    expect(result.current.isLoading).toBe(true);

    await act(async () => { await result.current.refreshMetrics(); });
    expect(mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/current')).toHaveLength(1);
    expect(result.current.isLoading).toBe(true);

    await act(async () => { finishCurrent(successPayloads().metrics); await Promise.resolve(); });
    expect(result.current.metrics).not.toBeNull();
    expect(result.current.isLoading).toBe(false);
  });

  it('shows current readings without waiting for supplemental device inventory', async () => {
    let resolveDevices!: (value: unknown) => void;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current') return Promise.resolve(successPayloads().metrics);
      if (url === '/metrics/devices') return new Promise(resolve => { resolveDevices = resolve; });
      return Promise.resolve({});
    });

    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => {
      expect(result.current.metrics).toBeTruthy();
      expect(result.current.isLoading).toBe(false);
    });
    expect(result.current.deviceGraph).toBeNull();
    expect(result.current.deviceGraphLoading).toBe(true);

    await act(async () => {
      resolveDevices({ available: true, devices: [], subsystems: [] });
      await Promise.resolve();
    });
    await waitFor(() => { expect(result.current.deviceGraph).toBeTruthy(); });
    expect(result.current.deviceGraphLoading).toBe(false);
  });

  it('does not abort a slow initial metrics read when the first poll timer fires', async () => {
    let finishInitial!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? new Promise(resolve => { finishInitial = resolve; })
      : Promise.resolve({}));

    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(finishInitial).toBeTypeOf('function'); });
    const initialCall = mocks.protoFetch.mock.calls.find(([url]) => url === '/metrics/current');
    const initialSignal = initialCall?.[2]?.signal as AbortSignal | undefined;
    const poll = mocks.usePolling.mock.calls.find(([, interval]) => interval === 5000)?.[0] as (() => Promise<unknown> | undefined) | undefined;
    if (!poll) throw new Error('Metrics poll callback was not registered');

    await act(async () => { await poll(); });
    expect(mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/current')).toHaveLength(1);
    expect(initialSignal?.aborted).toBe(false);

    await act(async () => {
      finishInitial(successPayloads().metrics);
      await Promise.resolve();
    });
    expect(result.current.metrics).toBeTruthy();
    expect(result.current.isLoading).toBe(false);
    expect(initialSignal?.aborted).toBe(false);
  });

  it('returns a failed poll result so the shared poller can back off', async () => {
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.metrics).toBeTruthy(); });
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? Promise.reject(new Error('collector unavailable'))
      : Promise.resolve({}));
    const poll = mocks.usePolling.mock.calls.filter(([, interval]) => interval === 5000).at(-1)?.[0] as (() => Promise<unknown>) | undefined;
    if (!poll) throw new Error('Metrics poll callback was not registered');

    let outcome: unknown;
    await act(async () => { outcome = await poll(); });
    expect(outcome).toBe(false);
    expect(result.current.subsystemErrors.metrics?.error).toBe('collector unavailable');
  });

  it('keeps collector requests live when React replays effects in StrictMode', async () => {
    const { result } = renderHook(() => useSystemMonitor(), {
      wrapper: ({ children }: { children: ReactNode }) => createElement(StrictMode, null, children),
    });

    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(12); });
    expect(result.current.isLoading).toBe(false);
  });

  it('starts local history immediately without blocking the primary loading state', async () => {
    let resolveHistory!: () => void;
    mocks.fetchMetricsTimeline.mockImplementationOnce(() => new Promise<void>(resolve => { resolveHistory = resolve; }));
    const { result } = renderHook(() => useSystemMonitor(300));

    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(result.current.metrics).toBeTruthy();
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(300, undefined, undefined);

    await act(async () => { resolveHistory(); await Promise.resolve(); });
  });

  it('refreshes empty local history once when CPU collection warms up', async () => {
    let ready = false;
    const original = mocks.protoFetch.getMockImplementation();
    if (!original) throw new Error('The usual answers are missing.');
    mocks.protoFetch.mockImplementation((url: string, ...args: unknown[]) => {
      if (url !== '/metrics/current') return original(url, ...args);
      const observedAt = new Date().toISOString();
      return Promise.resolve(parseMetricsResponse({
        timestamp: observedAt,
        cpu: { units: 'percent', observedAt, freshnessBudgetSeconds: 60, provenance: 'fixture/proc-stat',
          ...(ready ? { measured: 37 } : { notYetSampledReason: 'Waiting for the first interval' }) },
      }));
    });
    const { result } = renderHook(() => useSystemMonitor(60));
    await waitFor(() => { expect(result.current.metrics?.cpu?.state.case).toBe('notYetSampledReason'); });
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(1);
    ready = true;
    await act(async () => { await result.current.refreshMetrics(); });
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(2);
    await act(async () => { await result.current.refreshMetrics(); });
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(2);
  });

  it('reloads only timeline history when the selected window changes', async () => {
    const { result, rerender } = renderHook(({ windowSeconds }: { windowSeconds: number }) => useSystemMonitor(windowSeconds), { initialProps: { windowSeconds: 120 } });
    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
      expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(1);
    });
    const currentReads = mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/current').length;
    const deviceReads = mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/devices').length;

    rerender({ windowSeconds: 3600 });

    await waitFor(() => { expect(mocks.fetchMetricsTimeline).toHaveBeenCalledTimes(2); });
    expect(mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/current')).toHaveLength(currentReads);
    expect(mocks.protoFetch.mock.calls.filter(([url]) => url === '/metrics/devices')).toHaveLength(deviceReads);
  });

  it('keeps the fast polling pass limited to current readings', async () => {
    const { result } = renderHook(() => useSystemMonitor(300));
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    const before = mocks.protoFetch.mock.calls.length;

    await act(async () => { void result.current.refreshMetrics(); await Promise.resolve(); });

    const urls = mocks.protoFetch.mock.calls.slice(before).map(([url]) => url);
    expect(urls).toContain('/metrics/current');
    expect(urls).not.toContain('/metrics/devices');
    expect(urls.some(url => ['/metrics/detailed', '/metrics/infrastructure'].includes(url) || url.startsWith('/metrics/timeline'))).toBe(false);
    expect(mocks.usePolling).toHaveBeenCalledWith(expect.any(Function), 5000, true, { enabled: true, maxIntervalMs: 60000 }, undefined);
    expect(mocks.usePolling).toHaveBeenCalledWith(expect.any(Function), 60000, true, { enabled: true, maxIntervalMs: 300000 });
  });

  it('keeps the last usable readings visible while a full refresh is pending', async () => {
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.metrics).toBeTruthy(); });

    let finishCurrent!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? new Promise(resolve => { finishCurrent = resolve; })
      : Promise.resolve({}));
    act(() => { void result.current.refresh(); });

    await waitFor(() => { expect(finishCurrent).toBeTypeOf('function'); });
    expect(result.current.isLoading).toBe(false);
    expect(result.current.metrics).toBeTruthy();

    await act(async () => {
      finishCurrent(successPayloads().metrics);
      await Promise.resolve();
    });
    expect(result.current.isLoading).toBe(false);
  });

  it('does not replay first-load skeletons when retrying after an empty first attempt', async () => {
    const defaultFetch = mocks.protoFetch.getMockImplementation();
    let firstMetricsRequest = true;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current' && firstMetricsRequest) {
        firstMetricsRequest = false;
        return Promise.reject(new Error('collector unavailable'));
      }
      return defaultFetch?.(url) ?? Promise.resolve({});
    });
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(result.current.metrics).toBeNull();

    let finishRetry!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? new Promise(resolve => { finishRetry = resolve; })
      : Promise.resolve({}));
    act(() => { void result.current.refresh(); });

    await waitFor(() => { expect(finishRetry).toBeTypeOf('function'); });
    expect(result.current.isLoading).toBe(false);

    await act(async () => { finishRetry(successPayloads().metrics); await Promise.resolve(); });
    expect(result.current.metrics).toBeTruthy();
  });

  it('suspends telemetry off diagnostic routes and reloads a fresh subject on return', async () => {
    const { result, rerender } = renderHook(({ active }: { active: boolean }) => useSystemMonitor(300, { active }), { initialProps: { active: false } });

    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(mocks.checkHealth).toHaveBeenCalledTimes(1);
    expect(mocks.protoFetch).not.toHaveBeenCalled();
    expect(mocks.fetchMetricsTimeline).not.toHaveBeenCalled();
    expect(mocks.usePolling).toHaveBeenCalledWith(expect.any(Function), 5000, false, { enabled: true, maxIntervalMs: 60000 }, undefined);

    const backgroundTick = mocks.usePolling.mock.calls.find(([, interval]) => interval === 60000)?.[0] as (() => Promise<void>) | undefined;
    await act(async () => { await backgroundTick?.(); });
    expect(mocks.protoFetch).not.toHaveBeenCalled();

    rerender({ active: true });
    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(12); });
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/current', expect.anything(), requestWithSignal);
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(300, undefined, undefined);
  });

  it('clears investigations while suspended so old results cannot flash on route return', async () => {
    const { result, rerender } = renderHook(({ active }: { active: boolean }) => useSystemMonitor(300, { active }), { initialProps: { active: true } });
    await waitFor(() => { expect(result.current.investigations).toHaveLength(2); });

    rerender({ active: false });
    expect(result.current.investigations).toEqual([]);

    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/investigations?limit=10') return new Promise(() => {});
      if (url === '/metrics/current') return Promise.resolve(successPayloads().metrics);
      return Promise.resolve({});
    });
    rerender({ active: true });

    expect(result.current.investigations).toEqual([]);
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledWith('/investigations?limit=10', expect.anything(), requestWithSignal); });
    expect(result.current.investigations).toEqual([]);
  });

  it('hides retained telemetry in the route transition commit before cleanup effects run', async () => {
    const { result, rerender } = renderHook(({ active }: { active: boolean }) => useSystemMonitor(300, { active }), { initialProps: { active: true } });
    await waitFor(() => { expect(result.current.metrics).not.toBeNull(); });

    rerender({ active: false });

    expect(result.current.metrics).toBeNull();
    expect(result.current.metricHistory).toBeNull();
    expect(result.current.deviceGraph).toBeNull();
    expect(result.current.isLoading).toBe(false);
  });

  it('returns the last snapshot immediately and marks it stale while the new sample is pending', async () => {
    const { result, rerender } = renderHook(({ active }: { active: boolean }) => useSystemMonitor(300, { active }), { initialProps: { active: true } });
    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(12); });
    const lastSuccess = result.current.lastSuccessfulFetch;
    expect(lastSuccess).not.toBeNull();

    rerender({ active: false });
    expect(result.current.metrics).toBeNull();
    expect(result.current.detailedMetrics).toBeNull();
    expect(result.current.infrastructureData).toBeNull();
    vi.useFakeTimers();
    vi.setSystemTime(new Date((lastSuccess?.getTime() ?? Date.now()) + 16_000));

    let finishCurrent!: (value: ReturnType<typeof successPayloads>['metrics']) => void;
    mocks.protoFetch.mockImplementation((url: string) => url === '/metrics/current'
      ? new Promise(resolve => { finishCurrent = resolve; })
      : ['/metrics/devices', '/metrics/detailed', '/metrics/processes', '/metrics/infrastructure', '/investigations?limit=10'].includes(url)
        ? new Promise(() => {})
        : Promise.resolve({}));
    await act(async () => {
      rerender({ active: true });
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(result.current.metrics?.gpuUsage).toBe(12);
    expect(result.current.metricHistory).not.toBeNull();
    expect(result.current.detailedMetrics).toBeNull();
    expect(result.current.infrastructureData).toBeNull();
    expect(result.current.isLoading).toBe(false);
    expect(result.current.isStale).toBe(true);
    expect(finishCurrent).toBeTypeOf('function');

    await act(async () => {
      finishCurrent(successPayloads().metrics);
      await Promise.resolve();
    });
    expect(result.current.isStale).toBe(false);
    vi.useRealTimers();
  });

  it('keeps telemetry loading independent from API health checks', async () => {
    let resolveHealth!: (healthy: boolean) => void;
    mocks.checkHealth.mockImplementationOnce(() => new Promise(resolve => { resolveHealth = resolve; }));
    const { result } = renderHook(() => useSystemMonitor());

    await waitFor(() => { expect(result.current.metrics).toBeTruthy(); });
    expect(result.current.isLoading).toBe(false);
    expect(result.current.error).toBeNull();
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/current', expect.anything(), requestWithSignal);
    await waitFor(() => { expect(result.current.detailedMetrics).toBeTruthy(); });
    await act(async () => { resolveHealth(false); await Promise.resolve(); });

    mocks.checkHealth.mockResolvedValue(true);
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url.includes('/metrics/current')) return Promise.reject(new Error('metrics unavailable'));
      return Promise.resolve({});
    });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(result.current.error?.error).toBe('metrics unavailable'); });
    expect(result.current.subsystemErrors.metrics?.error).toBe('metrics unavailable');
    expect(mocks.showApiError).not.toHaveBeenCalled();
  });

  it('does not change collection state on entry or exit', async () => {
    vi.useFakeTimers();
    const fetchSpy = vi.spyOn(globalThis, 'fetch');
    const { unmount } = renderHook(() => useSystemMonitor());
    await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
    unmount();
    expect(mocks.protoFetch.mock.calls.some(([url, , options]) =>
      url === '/maintenance/state' && options?.method === 'POST')).toBe(false);
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(mocks.toggleMonitoring).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
  });

  it('tracks independent deferred failures, stale metrics, and polling', async () => {
    let metricsCalls = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url.includes('/metrics/current')) {
        metricsCalls += 1;
        return metricsCalls <= 1 ? Promise.resolve({ metrics: { timestamp: ts } }) : Promise.reject(new Error('metrics down'));
      }
      if (url.includes('/maintenance/state')) return Promise.resolve({ maintenanceState: 'active', success: true });
      if (url.includes('/metrics/detailed')) return Promise.reject(new Error('detailed down'));
      if (url.includes('/metrics/processes')) return Promise.reject(new Error('processes down'));
      if (url.includes('/metrics/infrastructure')) return Promise.resolve({ timestamp: ts, storageIo: { readMbPerSec: Number.NaN, writeMbPerSec: Number.NaN } });
      if (url.includes('/investigations')) return Promise.resolve([{ id: 'no-time' }, { id: 'newer', startTime: ts }]);
      return Promise.resolve({});
    });
    const { result } = renderHook(() => useSystemMonitor(60, { enabled: false }));
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(result.current.subsystemErrors.detailedMetrics).toBeTruthy(); });
    expect(result.current.subsystemErrors.processes).toBeTruthy();
    expect(result.current.subsystemErrors.investigations).toBeUndefined();

    await act(async () => { void result.current.refreshMetrics(); await Promise.resolve(); });
    await act(async () => { void result.current.refreshMetrics(); await Promise.resolve(); });
    await act(async () => { void result.current.refreshMetrics(); await Promise.resolve(); });
    await waitFor(() => { expect(result.current.isStale).toBe(true); });
    expect(result.current.retryIntervalSeconds).toBe(5);
    expect(mocks.usePolling).toHaveBeenCalledWith(expect.any(Function), 5000, false, { enabled: true, maxIntervalMs: 60000 }, undefined);
  });

  it('clears subsystem errors and preserves honest empty optional telemetry', async () => {
    mocks.protoFetch.mockImplementation((url: string, _parser: unknown, options?: RequestInit) => {
      if (url.includes('/metrics/current')) return Promise.resolve({ timestamp: ts, gpuUsage: 12 });
      if (url === '/maintenance/state' && options?.method === 'POST') return Promise.resolve({ success: false });
      if (url === '/maintenance/state') return Promise.resolve({ maintenanceState: 'inactive' });
      if (url.includes('/metrics/detailed')) return Promise.resolve({ timestamp: ts });
      if (url.includes('/metrics/processes')) return Promise.resolve({});
      if (url.includes('/metrics/infrastructure')) return Promise.resolve({ timestamp: ts });
      if (url.includes('/investigations')) return Promise.resolve([{ id: 'a' }, { id: 'b' }]);
      return Promise.resolve({});
    });
    const { result } = renderHook(() => useSystemMonitor(60));
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(result.current.detailedMetrics).toBeTruthy(); });
    await waitFor(() => { expect(result.current.error).toBeNull(); });
    expect(result.current.metrics).toBeTruthy();
    expect(result.current.subsystemErrors).toEqual({});
    expect(mocks.appendDiskPoints).not.toHaveBeenCalled();
  });

  it('does not append legacy placeholder disk scalars without measured rate states', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/infrastructure')
      ? Promise.resolve({ timestamp: ts, storageIo: { readMbPerSec: 15, writeMbPerSec: 8 } })
      : Promise.resolve({ timestamp: ts }));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(result.current.infrastructureData).toBeTruthy(); });
    expect(mocks.appendDiskPoints).not.toHaveBeenCalled();
  });

  it('does not invent a timestamp for measured disk rates', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/infrastructure')
      ? Promise.resolve({ storageIo: { readRate: { state: { case: 'measured', value: 1 } }, writeRate: { state: { case: 'measured', value: 2 } } } })
      : Promise.resolve({ timestamp: ts }));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(result.current.infrastructureData).toBeTruthy(); });
    expect(mocks.appendDiskPoints).not.toHaveBeenCalled();
  });

  it('does not combine disk rates whose observation timestamps differ within a millisecond', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/infrastructure')
      ? Promise.resolve({ timestamp: ts, storageIo: { readRate: { observedAt: ts, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 1 } }, writeRate: { observedAt: { ...ts, nanos: ts.nanos + 1 }, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 2 } } } })
      : Promise.resolve({ timestamp: ts }));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    await act(async () => { void result.current.refresh(); await Promise.resolve(); });
    expect(mocks.appendDiskPoints).not.toHaveBeenCalled();
  });

  it('does not infer a shared disk cycle from matching timestamps alone', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/infrastructure')
      ? Promise.resolve({ timestamp: ts, storageIo: { readRate: { cycleId: 'cycle-a', observedAt: ts, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 1 } }, writeRate: { cycleId: 'cycle-b', observedAt: ts, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: 2 } } } })
      : Promise.resolve({ timestamp: ts }));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    await act(async () => { void result.current.refresh(); await Promise.resolve(); });
    expect(mocks.appendDiskPoints).not.toHaveBeenCalled();
  });

  it('retains the disk gap through a repeated old observation after a failed refresh', async () => {
    let diskCalls = 0;
    const later = timestampFromDate(new Date(fixtureNow + 10_000));
    const older = timestampFromDate(new Date(fixtureNow - 5_000));
    const rate = (observedAt: typeof ts, value: number) => ({ cycleId: `disk-${observedAt.seconds}-${observedAt.nanos}`, observedAt, provenance: 'fixture/disk-io', units: 'MB/s', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value } });
    mocks.protoFetch.mockImplementation((url: string) => {
      if (!url.includes('/metrics/infrastructure')) return Promise.resolve({ timestamp: ts });
      diskCalls += 1;
      const observedAt = diskCalls >= 5 ? later : diskCalls === 3 ? older : ts;
      return diskCalls === 2 ? Promise.reject(new Error('disk refresh failed')) : Promise.resolve({ timestamp: ts, storageIo: { readRate: rate(observedAt, 1), writeRate: rate(observedAt, 2) } });
    });
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    for (let n = 1; n <= 5; n += 1) {
      act(() => { void result.current.refresh(); });
      await waitFor(() => { expect(diskCalls).toBe(n); });
    }
    expect(mocks.appendDiskPoints).toHaveBeenCalledTimes(2);
    expect(mocks.appendDiskPoints).toHaveBeenLastCalledWith(isoTimestamp(later), 1, 2, true, `disk-${later.seconds}-${later.nanos}`);
  });

  it('allows a disk observation again after the subject changes away and back', async () => {
    const { result, rerender } = renderHook(({ node }: { node?: string }) => useSystemMonitor(120, { node }), { initialProps: localSubject });
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(mocks.appendDiskPoints).toHaveBeenCalledTimes(1); });
    rerender({ node: 'remote' });
    rerender(localSubject);
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });
    await waitFor(() => { expect(mocks.appendDiskPoints).toHaveBeenCalledTimes(2); });
  });

  it('uses GPU observation time, deduplicates repeated readings and breaks history after a failed sample', async () => {
    const later = timestampFromDate(new Date(fixtureNow + 10_000));
    const older = timestampFromDate(new Date(fixtureNow - 5_000));
    let reads = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (!url.includes('/metrics/current')) return Promise.resolve({});
      reads += 1;
      if (reads === 3) return Promise.reject(new Error('metrics unavailable'));
      const observedAt = reads >= 6 ? later : reads === 4 ? older : ts;
      return Promise.resolve({ timestamp: later, gpu: { observedAt, provenance: 'fixture/gpu', units: 'percent', freshnessSeconds: 0, freshnessBudgetSeconds: 300, state: { case: 'measured', value: reads >= 6 ? 0 : 12 } } });
    });
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(mocks.appendGpuPoint).toHaveBeenCalledTimes(1); });
    expect(mocks.appendGpuPoint).toHaveBeenNthCalledWith(1, isoTimestamp(ts), 12, false, undefined);
    for (let n = 2; n <= 6; n += 1) {
      act(() => { void result.current.refreshMetrics(); });
      await waitFor(() => { expect(reads).toBeGreaterThanOrEqual(n); });
    }
    await waitFor(() => { expect(mocks.appendGpuPoint).toHaveBeenCalledTimes(2); });
    expect(mocks.appendGpuPoint).toHaveBeenNthCalledWith(2, isoTimestamp(later), 0, true, undefined);
  });

  it('does not invent a GPU sample time when observation time is missing', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/current')
      ? Promise.resolve({ timestamp: ts, gpu: { state: { case: 'measured', value: 12 } } })
      : Promise.resolve({}));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(mocks.appendGpuPoint).not.toHaveBeenCalled();
  });

  it('does not append a legacy GPU scalar when the measurement is unsupported', async () => {
    mocks.protoFetch.mockImplementation((url: string) => url.includes('/metrics/current')
      ? Promise.resolve({ timestamp: ts, gpuUsage: 0, gpu: { state: { case: 'unsupportedReason', value: 'no GPU' } } })
      : Promise.resolve({}));
    const { result } = renderHook(() => useSystemMonitor());
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    expect(mocks.appendGpuPoint).not.toHaveBeenCalled();
  });

  it('clears the previous subject evidence in both directions', async () => {
    const localGraph = { available: true, devices: [{ id: 'local-device' }], subsystems: [] };
    const remoteGraph = { available: true, devices: [{ id: 'remote-device' }], subsystems: [] };
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/devices?node=remote') return Promise.resolve(remoteGraph);
      if (url === '/metrics/current?node=remote') return Promise.resolve(successPayloads().metrics);
      if (url === '/metrics/devices') return Promise.resolve(localGraph);
      if (url === '/metrics/current') return Promise.resolve(successPayloads().metrics);
      return Promise.resolve({});
    });
    const renders: Array<{ node?: string; graph: unknown; metrics: unknown; history: unknown }> = [];
    const { result, rerender } = renderHook(({ node }: { node?: string }) => {
      const value = useSystemMonitor(120, { node });
      renders.push({ node, graph: value.deviceGraph, metrics: value.metrics, history: value.metricHistory });
      return value;
    }, { initialProps: localSubject });
    await waitFor(() => { expect(result.current.deviceGraph).toBe(localGraph); });
    const remoteStart = renders.length;
    act(() => { rerender({ node: 'remote' }); });
    const firstRemote = renders[remoteStart];
    expect(firstRemote).toEqual({ node: 'remote', graph: null, metrics: null, history: null });
    expect(renders.filter(render => render.node === 'remote').every(render => render.graph !== localGraph)).toBe(true);
    await waitFor(() => { expect(result.current.deviceGraph).toBe(remoteGraph); });
    const localStart = renders.length;
    act(() => { rerender(localSubject); });
    const firstLocal = renders[localStart];
    expect(firstLocal).toEqual({ node: undefined, graph: null, metrics: null, history: null });
    expect(renders.filter(render => render.node === undefined).every(render => render.graph !== remoteGraph)).toBe(true);
    await waitFor(() => { expect(result.current.deviceGraph).toBe(localGraph); });
  });

  it('does not apply an in-flight metric response after view pause and resumes with a new read', async () => {
    let finish!: (value: unknown) => void;
    let reads = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (!url.includes('/metrics/current')) return Promise.resolve({});
      reads += 1;
      if (reads === 2) return new Promise(resolve => { finish = resolve; });
      return Promise.resolve({ timestamp: ts, gpuUsage: reads === 1 ? 12 : 33 });
    });
    const { result, rerender } = renderHook(({ enabled }) => useSystemMonitor(120, { enabled }), { initialProps: { enabled: true } });
    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(12); });
    act(() => { void result.current.refreshMetrics(); });
    await waitFor(() => { expect(finish).toBeDefined(); });
    rerender({ enabled: false });
    await act(async () => { finish({ timestamp: ts, gpuUsage: 99 }); await Promise.resolve(); });
    expect(result.current.metrics?.gpuUsage).toBe(12);
    expect(mocks.invalidatePending).toHaveBeenCalled();
    rerender({ enabled: true });
    act(() => { void result.current.refreshMetrics(); });
    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(33); });
  });

  it('discards a late local metric response after changing subjects', async () => {
    let resolveLocal!: (value: unknown) => void;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current') return new Promise(resolve => { resolveLocal = resolve; });
      if (url === '/metrics/current?node=remote') return Promise.resolve({ timestamp: ts, gpuUsage: 7 });
      return Promise.resolve({});
    });
    const { result, rerender } = renderHook(({ node }: { node?: string }) => useSystemMonitor(120, { node }), { initialProps: localSubject });
    await waitFor(() => { expect(resolveLocal).toBeDefined(); });
    const localSignal = mocks.protoFetch.mock.calls.find(([url]) => url === '/metrics/current')?.[2]?.signal;
    rerender({ node: 'remote' });
    expect(localSignal?.aborted).toBe(true);
    await waitFor(() => { expect(result.current.metrics?.gpuUsage).toBe(7); });
    await act(async () => { resolveLocal({ timestamp: ts, gpuUsage: 99 }); await Promise.resolve(); });
    expect(result.current.metrics?.gpuUsage).toBe(7);
  });

  it('keeps committed-subject requests valid when a switched render suspends', async () => {
    let resolveRefresh!: (value: unknown) => void;
    let releaseRemoteRender!: () => void;
    let remoteRenderPending = true;
    let localReads = 0;
    const remoteRender = new Promise<void>(resolve => {
      releaseRemoteRender = () => { remoteRenderPending = false; resolve(); };
    });
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current') {
        localReads += 1;
        if (localReads === 1) return Promise.resolve({ timestamp: ts, gpuUsage: 12 });
        return new Promise(resolve => { resolveRefresh = resolve; });
      }
      return Promise.resolve({});
    });

    function Harness() {
      const [node, setNode] = useState<string | undefined>();
      const monitor = useSystemMonitor(120, { node });
      if (node === 'remote' && remoteRenderPending) {
        // React Suspense uses a thenable to keep the prior committed subject visible.
        // eslint-disable-next-line @typescript-eslint/only-throw-error
        throw remoteRender;
      }
      return createElement('div', null,
        createElement('output', null, String(monitor.metrics?.gpuUsage ?? 'loading')),
        createElement('button', { type: 'button', onClick: () => { void monitor.refreshMetrics(); } }, 'Refresh'),
        createElement('button', { type: 'button', onClick: () => { startTransition(() => { setNode('remote'); }); } }, 'Switch'),
      );
    }

    render(createElement(Suspense, { fallback: createElement('p', null, 'Transition fallback') }, createElement(Harness)));
    await waitFor(() => { expect(screen.getByText('12')).toBeInTheDocument(); });
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => { expect(resolveRefresh).toBeDefined(); });
    fireEvent.click(screen.getByRole('button', { name: 'Switch' }));
    expect(screen.queryByText('Transition fallback')).not.toBeInTheDocument();

    await act(async () => { resolveRefresh({ timestamp: ts, gpuUsage: 33 }); await Promise.resolve(); });
    expect(screen.getByText('33')).toBeInTheDocument();
    await act(async () => { releaseRemoteRender(); await remoteRender; });
  });

  it('keeps the newest same-subject metric response when requests finish out of order', async () => {
    let resolveOlder!: (value: unknown) => void;
    let currentReads = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (!url.includes('/metrics/current')) return Promise.resolve({});
      currentReads += 1;
      if (currentReads === 2) return new Promise(resolve => { resolveOlder = resolve; });
      return Promise.resolve({ timestamp: ts, cpuUsage: currentReads === 1 ? 10 : 42 });
    });
    const { result } = renderHook(() => useSystemMonitor(120));
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(10); });
    act(() => { void result.current.refreshMetrics(); });
    await waitFor(() => { expect(resolveOlder).toBeDefined(); });
    const olderCall = mocks.protoFetch.mock.calls.filter(([url]) => url.includes('/metrics/current')).at(-1);
    const olderSignal = olderCall?.[2]?.signal;
    act(() => { void result.current.refreshMetrics(); });
    expect(olderSignal?.aborted).toBe(true);
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(42); });
    await act(async () => { resolveOlder({ timestamp: ts, cpuUsage: 99 }); await Promise.resolve(); });
    expect(result.current.metrics?.cpuUsage).toBe(42);
  });

  it('isolates in-flight telemetry and failures when switching between remote machines', async () => {
    let resolveA!: (value: unknown) => void;
    let rejectAGraph!: (error: Error) => void;
    const committedReadings: Array<{ node: string; value: number | null; loading: boolean }> = [];
    const graphB = { available: true, devices: [{ id: 'machine-b-device' }], subsystems: [] };
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current?node=machine-a') return new Promise(resolve => { resolveA = resolve; });
      if (url === '/metrics/devices?node=machine-a') return new Promise((_resolve, reject) => { rejectAGraph = reject; });
      if (url === '/metrics/current?node=machine-b') return Promise.resolve({ timestamp: ts, gpuUsage: 22 });
      if (url === '/metrics/devices?node=machine-b') return Promise.resolve(graphB);
      return Promise.resolve({});
    });
    const { result, rerender } = renderHook(({ node }: { node: string }) => {
      const monitor = useSystemMonitor(120, { node });
      useLayoutEffect(() => {
        committedReadings.push({ node, value: monitor.metrics?.gpuUsage ?? null, loading: monitor.isLoading });
      }, [node, monitor.isLoading, monitor.metrics]);
      return monitor;
    }, { initialProps: { node: 'machine-a' } });
    await waitFor(() => { expect(resolveA).toBeDefined(); expect(rejectAGraph).toBeDefined(); });

    rerender({ node: 'machine-b' });
    expect(committedReadings).toContainEqual({ node: 'machine-b', value: null, loading: true });
    await waitFor(() => {
      expect(result.current.metrics?.gpuUsage).toBe(22);
      expect(result.current.deviceGraph).toBe(graphB);
    });

    await act(async () => {
      resolveA({ timestamp: ts, gpuUsage: 99 });
      rejectAGraph(new Error('machine A relay timed out'));
      await Promise.resolve();
    });
    expect(result.current.metrics?.gpuUsage).toBe(22);
    expect(result.current.deviceGraph).toBe(graphB);
    expect(result.current.error?.error).not.toBe('machine A relay timed out');
  });

  it('clears the old enrollment and ignores late reads when a node ID is reused', async () => {
    let finishOld!: (value: unknown) => void;
    let finishNew!: (value: unknown) => void;
    let reads = 0;
    mocks.protoFetch.mockImplementation((url: string) => {
      if (!url.startsWith('/metrics/current?node=mini&binding=')) return Promise.resolve({});
      reads++;
      if (reads === 1) return Promise.resolve({ timestamp: ts, cpuUsage: 82 });
      if (reads === 2) return new Promise(resolve => { finishOld = resolve; });
      return new Promise(resolve => { finishNew = resolve; });
    });
    const { result, rerender } = renderHook((binding: string) =>
      useSystemMonitor(120, { node: 'mini', binding }), { initialProps: 'mini/1/1' });
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(82); });
    act(() => { void result.current.refreshMetrics(); });
    await waitFor(() => { expect(finishOld).toBeDefined(); });
    rerender('mini/2/1');
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(120, "mini", "mini/2/1");
    expect(result.current.metrics).toBeNull();
    await waitFor(() => { expect(finishNew).toBeDefined(); });
    await act(async () => { finishNew({ timestamp: ts, cpuUsage: 12 }); await Promise.resolve(); });
    await act(async () => { finishOld({ timestamp: ts, cpuUsage: 94 }); await Promise.resolve(); });
    expect(result.current.metrics?.cpuUsage).toBe(12);
  });

  it('clears remote detail snapshots before the local host finishes loading', async () => {
    let resolveLocalDetail!: (value: unknown) => void;
    let resolveLocalProcesses!: (value: unknown) => void;
    const remoteDetail = { cpuDetails: { usage: 88 } };
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current?node=remote-a') return Promise.resolve({ timestamp: ts, cpuUsage: 88 });
      if (url === '/metrics/current') return Promise.resolve({ timestamp: ts, cpuUsage: 12 });
      if (url.startsWith('/metrics/devices')) return Promise.resolve({ available: true, devices: [], subsystems: [] });
      if (url === '/metrics/detailed?node=remote-a') return Promise.resolve(remoteDetail);
      if (url === '/metrics/detailed') return new Promise(resolve => { resolveLocalDetail = resolve; });
      if (url === '/metrics/processes?node=remote-a') return Promise.resolve({ processHealth: { totalProcesses: 8 }, resourceMatrix: [] });
      if (url === '/metrics/processes') return new Promise(resolve => { resolveLocalProcesses = resolve; });
      if (url === '/investigations?limit=10') return Promise.resolve([]);
      return Promise.resolve({});
    });

    const remoteSubject: { node?: string } = { node: 'remote-a' };
    const { result, rerender } = renderHook(({ node }: { node?: string }) => useSystemMonitor(120, { node }), {
      initialProps: remoteSubject,
    });
    await waitFor(() => { expect(result.current.detailedMetrics).toEqual(remoteDetail); });

    rerender(localSubject);
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(12); });
    expect(result.current.detailedMetrics).toBeNull();
    expect(result.current.processMonitorData).toBeNull();
    expect(resolveLocalDetail).toBeDefined();
    expect(resolveLocalProcesses).toBeDefined();
  });

  it('discards late detail and process snapshots after a remote machine switch', async () => {
    let resolveADetail!: (value: unknown) => void;
    let resolveAProcesses!: (value: unknown) => void;
    const detailB = { cpuDetails: { usage: 28 }, memoryDetails: { memoryUsage: 61 } };
    const processesB = { processHealth: { totalProcesses: 23, totalProcessCount: { state: { case: 'measured', value: 23 } } }, resourceMatrix: [] };
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current?node=machine-a') return Promise.resolve({ timestamp: ts, cpuUsage: 91 });
      if (url === '/metrics/current?node=machine-b') return Promise.resolve({ timestamp: ts, cpuUsage: 28 });
      if (url === '/metrics/devices?node=machine-a' || url === '/metrics/devices?node=machine-b') return Promise.resolve({ available: true, devices: [], subsystems: [] });
      if (url === '/metrics/detailed?node=machine-a') return new Promise(resolve => { resolveADetail = resolve; });
      if (url === '/metrics/detailed?node=machine-b') return Promise.resolve(detailB);
      if (url === '/metrics/processes?node=machine-a') return new Promise(resolve => { resolveAProcesses = resolve; });
      if (url === '/metrics/processes?node=machine-b') return Promise.resolve(processesB);
      return Promise.resolve({});
    });
    const { result, rerender } = renderHook(({ node }: { node: string }) => useSystemMonitor(120, { node }), { initialProps: { node: 'machine-a' } });
    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    await act(async () => { void result.current.refresh(); await Promise.resolve(); });
    await waitFor(() => { expect(resolveADetail).toBeDefined(); expect(resolveAProcesses).toBeDefined(); });

    rerender({ node: 'machine-b' });
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(28); });
    await act(async () => { void result.current.refresh(); await Promise.resolve(); });
    await waitFor(() => {
      expect(result.current.detailedMetrics).toEqual(detailB);
      expect(result.current.processMonitorData).toEqual(processesB);
    });
    await act(async () => {
      resolveADetail({ cpuDetails: { usage: 99 } });
      resolveAProcesses({ processHealth: { totalProcesses: 999 }, resourceMatrix: [] });
      await Promise.resolve();
    });
    expect(result.current.detailedMetrics).toEqual(detailB);
    expect(result.current.processMonitorData).toEqual(processesB);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/detailed?node=machine-a', expect.anything(), requestWithSignal);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/detailed?node=machine-b', expect.anything(), requestWithSignal);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/processes?node=machine-a', expect.anything(), requestWithSignal);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/processes?node=machine-b', expect.anything(), requestWithSignal);
  });

  it('keeps the replay incident scoped through machine switches, collector loss, and recovery', async () => {
    let resolveDelayedA!: (value: unknown) => void;
    let rejectLostA!: (error: Error) => void;
    let aReads = 0;
    const incident = replayEvent('sample', 'machine-a', 'a-1');
    const healthyControl = replayEvent('sample', 'machine-b', 'b-1');
    const discarded = replayEvent('late_response', 'machine-a');
    const recovery = replayEvent('sample', 'machine-a', 'a-5');
    // Rebase the fixed replay clock so evidence remains fresh whenever this
    // test runs, without changing the incident's relative ordering.
    const replayOffset = Date.now() - 1_000 - Date.parse(replayObservedAt(recovery));
    const replayTime = (value: string) => new Date(Date.parse(value) + replayOffset);
    const sample = (event: ReplayEvent) => {
      const observedAt = replayTime(replayObservedAt(event)).toISOString();
      const value = replayValue(event);
      return parseMetricsResponse({
        timestamp: observedAt,
        ...(event.cycle ? { cycleId: event.cycle } : {}),
        cpuUsage: value,
        cpu: {
          observedAt,
          ...(event.cycle ? { cycleId: event.cycle } : {}),
          provenance: 'fixture/proc-stat',
          units: 'percent',
          freshnessSeconds: 0,
          freshnessBudgetSeconds: 60,
          measured: value,
        },
      });
    };
    const assess = (
      metrics: Parameters<typeof deriveOverviewAssessment>[0]['metrics'],
      alerts: Parameters<typeof deriveOverviewAssessment>[0]['alerts'] = [],
    ) => deriveOverviewAssessment({
      metrics,
      alerts,
      feed: { status: 'ready', evaluatedAt: new Date().toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] },
      processorActive: true,
      remoteSubject: false,
      viewPaused: false,
    });
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/metrics/current?node=machine-a') {
        aReads += 1;
        if (aReads === 1) return Promise.resolve(sample(incident));
        if (aReads === 2) return new Promise(resolve => { resolveDelayedA = resolve; });
        if (aReads === 3) return new Promise((_resolve, reject) => { rejectLostA = reject; });
        if (aReads === 4) return Promise.reject(new Error('machine A collector unavailable'));
        return Promise.resolve(sample(recovery));
      }
      if (url === '/metrics/current?node=machine-b') return Promise.resolve(sample(healthyControl));
      if (url.startsWith('/metrics/devices?node=')) return Promise.resolve({ available: true, devices: [], subsystems: [] });
      if (url.startsWith('/investigations')) return Promise.resolve([]);
      return Promise.resolve({});
    });

    const { result, rerender } = renderHook(({ node }: { node: string }) => useSystemMonitor(120, { node }), { initialProps: { node: 'machine-a' } });
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(replayValue(incident)); });
    expect(assess(result.current.metrics, [{
      id: 'cpu-incident', timestamp: replayTime(incident.at).toISOString(), severity: 'warning',
      category: 'cpu_usage', message: 'CPU usage is elevated', resolved: false,
    }])).toMatchObject({ state: 'attention', severity: 'warning' });
    act(() => { void result.current.refreshMetrics(); });
    act(() => { void result.current.refreshMetrics(); });
    await waitFor(() => { expect(resolveDelayedA).toBeDefined(); expect(rejectLostA).toBeDefined(); });

    rerender({ node: 'machine-b' });
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(replayValue(healthyControl)); });
    expect(assess(result.current.metrics).state).toBe('unknown');
    await act(async () => {
      rejectLostA(new Error('machine A collector disappeared during the incident'));
      resolveDelayedA(sample(discarded));
      await Promise.resolve();
    });
    expect(result.current.metrics?.cpuUsage).toBe(replayValue(healthyControl));
    expect(result.current.error).toBeNull();
    expect(mocks.showApiError).not.toHaveBeenCalled();
    expect(mocks.protoFetch).toHaveBeenCalledWith('/metrics/current?node=machine-b', expect.anything(), requestWithSignal);

    rerender({ node: 'machine-a' });
    await waitFor(() => { expect(result.current.error?.error).toBe('machine A collector unavailable'); });
    expect(result.current.metrics).toBeNull();
    expect(assess(result.current.metrics)).toMatchObject({ state: 'unknown', title: 'Checks incomplete' });

    await act(async () => { void result.current.refreshMetrics(); await Promise.resolve(); });
    await waitFor(() => { expect(result.current.metrics?.cpuUsage).toBe(replayValue(recovery)); });
    expect(result.current.metrics?.cpu?.state).toEqual({ case: 'measured', value: replayValue(recovery) });
    expect(result.current.metrics?.cpu?.observedAt).toEqual(timestampFromDate(replayTime(replayObservedAt(recovery))));
    expect(result.current.error).toBeNull();
    expect(assess(result.current.metrics).state).toBe('unknown');
  });

  it('clears remote history when deliberately returning to the local subject', async () => {
    const remoteSubject: { node?: string } = { node: 'remote' };
    const { rerender } = renderHook(({ node }: { node?: string }) => useSystemMonitor(120, { node }), { initialProps: remoteSubject });
    await waitFor(() => { expect(mocks.clearHistory).toHaveBeenCalled(); });
    mocks.clearHistory.mockClear();
    rerender(localSubject);
    await waitFor(() => { expect(mocks.clearHistory).toHaveBeenCalled(); });
  });

  it('reads remote current, detailed values and history while skipping host-local readings', async () => {
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url.includes('/metrics/current')) return Promise.reject(new Error('relay unavailable'));
      if (url === '/metrics/detailed?node=minimouse') return Promise.resolve(successPayloads().detailed);
      if (url === '/metrics/processes?node=minimouse') return Promise.resolve(successPayloads().processes);
      return Promise.resolve({});
    });
    const { result } = renderHook(() => useSystemMonitor(120, { node: 'minimouse' }));

    await waitFor(() => { expect(result.current.isLoading).toBe(false); });
    act(() => { void result.current.refresh(); });

    await waitFor(() => {
      expect(mocks.protoFetch.mock.calls.some(([url]) => url === '/metrics/current?node=minimouse')).toBe(true);
    });
    expect(mocks.fetchMetricsTimeline).toHaveBeenCalledWith(120, 'minimouse', undefined);
    const requested = mocks.protoFetch.mock.calls.map(([url]) => String(url));
    expect(requested).toContain('/metrics/detailed?node=minimouse');
    expect(requested).toContain('/metrics/processes?node=minimouse');
    expect(requested).toContain('/investigations?limit=10&node=minimouse');
    for (const localOnly of ['/metrics/detailed', '/metrics/processes', '/metrics/infrastructure', '/investigations?limit=10']) {
      expect(requested).not.toContain(localOnly);
    }
    // The remote identity strip reports the failure persistently; no toast repeats it.
    await waitFor(() => { expect(result.current.error?.error).toBe('relay unavailable'); });
    expect(mocks.showApiError).not.toHaveBeenCalled();
    expect(mocks.clearHistory).toHaveBeenCalled();
  });
});

