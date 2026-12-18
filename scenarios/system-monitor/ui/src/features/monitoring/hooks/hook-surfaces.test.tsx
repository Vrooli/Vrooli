import { renderHook, waitFor, act } from '@testing-library/react';
import { StrictMode, type ReactNode } from 'react';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useMetricHistory } from './useMetricHistory';
import { useHealthCheck } from './useHealthCheck';
import { HEALTH_FRESHNESS_MS } from '../healthPresentation';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';

const mocks = vi.hoisted(() => ({
  apiFetch: vi.fn<(path: string, parser: (data: unknown) => unknown, options?: RequestInit) => Promise<unknown>>(),
  protoFetch: vi.fn(),
}));

vi.mock('../../../shared/api/apiFetch', () => ({
  apiFetch: mocks.apiFetch,
  protoFetch: mocks.protoFetch,
  toApiError: (error: unknown) => ({ error: error instanceof Error ? error.message : 'request failed' }),
}));

const pointTime = timestampFromDate(new Date('2026-02-02T00:00:00Z'));

describe('monitoring hook surfaces', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.apiFetch.mockResolvedValue({ status: 'healthy', timestamp: new Date().toISOString(), processor_active: true, maintenance_state: 'active' });
    mocks.protoFetch.mockResolvedValue({ success: true, maintenanceState: 'inactive' });
  });

  it('keeps health and history writes active after StrictMode replays effects', async () => {
    const wrapper = ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode>;
    const health = renderHook(() => useHealthCheck(), { wrapper });
    await act(async () => { expect(await health.result.current.checkHealth()).toBe(true); });
    expect(health.result.current.healthStatus?.processor_active).toBe(true);

    mocks.protoFetch.mockResolvedValue({
      windowSeconds: 120,
      samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 12 } } }],
    });
    const history = renderHook(() => useMetricHistory(vi.fn()), { wrapper });
    await act(async () => { await history.result.current.fetchMetricsTimeline(120); });
    expect(history.result.current.metricHistory?.cpu).toEqual([{ timestamp: '2026-02-02T00:00:00.000Z', value: 12 }]);
  });

  it('builds and appends metric history while filtering unsupported GPU samples', async () => {
    mocks.protoFetch.mockResolvedValue({
      windowSeconds: 120,
      sampleIntervalSeconds: 5,
      samples: [
        {
          timestamp: pointTime,
          cycleId: 'cycle-history',
          cpu: { units: 'percent', state: { case: 'measured', value: 1 } },
          memory: { units: 'percent', state: { case: 'measured', value: 2 } },
          connections: { units: 'count', state: { case: 'measured', value: 3 } },
          diskUsage: { units: 'percent', state: { case: 'measured', value: 77 } },
          gpu: { units: 'percent', observedAt: pointTime, state: { case: 'measured', value: 4 } }
        },
        {
          timestamp: undefined,
          cpu: { units: 'percent', state: { case: 'measured', value: 5 } },
          memory: { units: 'percent', state: { case: 'measured', value: 6 } },
          connections: { units: 'count', state: { case: 'measured', value: 7 } },
          gpu: { units: 'percent', state: { case: 'unsupported', value: 'no GPU' } }
        },
      ],
    });
    const setError = vi.fn();
    const { result } = renderHook(() => useMetricHistory(setError));

    await act(async () => { await result.current.fetchMetricsTimeline(120); });
    expect(result.current.metricHistory?.cpu).toHaveLength(1);
    expect(result.current.metricHistory?.gpu).toHaveLength(1);
    expect(result.current.metricHistory?.diskUsage).toEqual([{ timestamp: '2026-02-02T00:00:00.000Z', cycleId: 'cycle-history', value: 77 }]);

    act(() => {
      result.current.appendGpuPoint('2026-02-02T00:00:05.000Z', 9);
      result.current.appendDiskPoints('2026-02-02T00:00:05.000Z', 4, 5);
      result.current.appendDiskPoints('2026-02-02T00:00:05.000Z', 4, 5);
      result.current.appendDiskPoints('2026-02-02T00:00:10.000Z', -1, Number.NaN);
    });
    expect(result.current.metricHistory?.gpu?.at(-1)?.value).toBe(9);
    expect(result.current.metricHistory?.diskRead?.at(-1)?.value).toBe(4);
    expect(result.current.metricHistory?.diskRead?.filter(point => point.timestamp === '2026-02-02T00:00:05.000Z')).toHaveLength(1);
    expect(result.current.metricHistory?.diskWrite?.some(point => point.timestamp === '2026-02-02T00:00:10.000Z')).toBe(false);
    expect(result.current.metricHistory?.diskWrite?.filter(point => point.timestamp === '2026-02-02T00:00:05.000Z')).toHaveLength(1);
    expect(result.current.metricHistory?.diskUsage).toEqual([{ timestamp: '2026-02-02T00:00:00.000Z', cycleId: 'cycle-history', value: 77 }]);
  });

  it('requests history from the selected remote machine with encoded identity', async () => {
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(3600, 'machine / west'); });
    expect(mocks.protoFetch).toHaveBeenCalledWith(
      '/metrics/timeline?window=3600&node=machine+%2F+west&view=chart',
      expect.anything(),
      expect.objectContaining({ signal: expect.any(AbortSignal) }),
    );
  });

  it('keeps the switched machine timeline and discards a cleared subject', async () => {
    const pending: Array<(value: unknown) => void> = [];
    mocks.protoFetch.mockImplementation(() => new Promise(resolve => { pending.push(resolve); }));
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    let first!: Promise<void>;
    let second!: Promise<void>;
    await act(async () => {
      first = result.current.fetchMetricsTimeline(3600, 'machine-a');
      second = result.current.fetchMetricsTimeline(900, 'machine-b');
      await vi.waitFor(() => { expect(pending).toHaveLength(2); });
      const firstRequest = mocks.protoFetch.mock.calls[0]?.[2] as RequestInit | undefined;
      expect(firstRequest?.signal?.aborted).toBe(true);
      const resolveSecond = pending[1];
      if (!resolveSecond) throw new Error('Second history request was not registered');
      resolveSecond({ windowSeconds: 900, sampleIntervalSeconds: 5, samples: [] });
      await second;
      const resolveFirst = pending[0];
      if (!resolveFirst) throw new Error('First history request was not registered');
      resolveFirst({ windowSeconds: 3600, sampleIntervalSeconds: 5, samples: [] });
      await first;
    });
    expect(result.current.metricHistory?.windowSeconds).toBe(900);
    let third!: Promise<void>;
    await act(async () => {
      third = result.current.fetchMetricsTimeline(3600, 'machine-b');
      await vi.waitFor(() => { expect(pending).toHaveLength(3); });
      const thirdRequest = mocks.protoFetch.mock.calls[2]?.[2] as RequestInit | undefined;
      result.current.clearHistory();
      expect(thirdRequest?.signal?.aborted).toBe(true);
      const resolveThird = pending[2];
      if (!resolveThird) throw new Error('Third history request was not registered');
      resolveThird({ windowSeconds: 3600, sampleIntervalSeconds: 5, samples: [] });
      await third;
    });
    expect(result.current.metricHistory).toBeNull();
  });

  it('retains exact server window bounds independently of observation coverage', async () => {
    const start = timestampFromDate(new Date('2026-01-01T00:00:00Z'));
    const end = timestampFromDate(new Date('2026-01-01T01:00:00Z'));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 3600, sampleIntervalSeconds: 5, windowStart: start, windowEnd: end, samples: [] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(3600); });
    expect(result.current.metricHistory?.windowStart).toBe('2026-01-01T00:00:00.000Z');
    expect(result.current.metricHistory?.windowEnd).toBe('2026-01-01T01:00:00.000Z');
  });

  it('uses cycle cadence and marks unavailable samples as gaps', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, sampleIntervalSeconds: 5, samples: [
      { timestamp: at(0), cpu: { units: 'percent', state: { case: 'measured', value: 1 } } },
      { timestamp: at(10), cpu: { units: 'percent', state: { case: 'measured', value: 2 } } },
      { timestamp: at(20), cpu: { units: 'percent', state: { case: 'unsupportedReason', value: 'unavailable' } } },
      { timestamp: at(30), cpu: { units: 'percent', state: { case: 'measured', value: 3 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.sampleIntervalSeconds).toBe(10);
    expect(result.current.metricHistory?.cpu.map(point => point.gapBefore ?? false)).toEqual([false, false, true]);
  });

  it('withholds historical measurements without the signal unit and breaks the line', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), cpu: { units: 'percent', state: { case: 'measured', value: 40 } } },
      { timestamp: at(10), cpu: { units: 'ratio', state: { case: 'measured', value: 0.8 } } },
      { timestamp: at(20), cpu: { state: { case: 'measured', value: 50 } } },
      { timestamp: at(30), cpu: { units: 'percent', state: { case: 'measured', value: 60 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.cpu).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 40 },
      { timestamp: '2026-01-01T00:00:30.000Z', value: 60, gapBefore: true },
    ]);
  });

  it('keeps secondary diagnostic history finite, domain-valid, and broken across missing cycles', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), cpuContextSwitchesPerSecond: { units: 'per second', state: { case: 'measured', value: 3 } }, swapTraffic: { units: 'pages per second', state: { case: 'measured', value: 4 } }, kernelMemory: { slabBytes: { units: 'bytes', state: { case: 'measured', value: 5 } } }, cpuStallFullAvg10: { units: 'percent', state: { case: 'measured', value: 6 } } },
      { timestamp: at(10), cpuContextSwitchesPerSecond: { units: 'per second', state: { case: 'measured', value: Number.NaN } }, swapTraffic: { units: 'pages per second', state: { case: 'failedError', value: 'collector lost' } }, kernelMemory: { slabBytes: { units: 'bytes', state: { case: 'unsupportedReason', value: 'not available' } } }, cpuStallFullAvg10: { units: 'percent', state: { case: 'measured', value: 130 } } },
      { timestamp: at(20), cpuContextSwitchesPerSecond: { units: 'per second', state: { case: 'measured', value: 8 } }, swapTraffic: { units: 'pages per second', state: { case: 'measured', value: 9 } }, kernelMemory: { slabBytes: { units: 'bytes', state: { case: 'measured', value: 10 } } }, cpuStallFullAvg10: { units: 'percent', state: { case: 'measured', value: 11 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });

    expect(result.current.metricHistory?.cpuContextSwitches).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 3 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 8, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.swapTraffic).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 4 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 9, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.kernelSlab).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 5 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 10, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.cpuStallFull).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 6 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 11, gapBefore: true },
    ]);
  });

  it('keeps disk measured zero and leaves unavailable samples as gaps', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), diskUsage: { units: 'percent', state: { case: 'measured', value: 0 } } },
      { timestamp: at(10), diskUsage: { units: 'percent', state: { case: 'failedError', value: 'statfs failed' } } },
      { timestamp: at(20), diskUsage: { units: 'percent', state: { case: 'measured', value: 6 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.diskUsage).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 6, gapBefore: true },
    ]);
  });

  it('hydrates persisted disk throughput at its observation time and preserves failed intervals as gaps', async () => {
    const cycleAt = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    const diskAt = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 1, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, sampleIntervalSeconds: 10, samples: [
      { timestamp: cycleAt(0), diskReadRate: { units: 'MB/s', observedAt: diskAt(0), state: { case: 'measured', value: 0 } }, diskWriteRate: { units: 'MB/s', observedAt: diskAt(0), state: { case: 'measured', value: 1 } } },
      { timestamp: cycleAt(10), diskReadRate: { units: 'MB/s', observedAt: diskAt(10), state: { case: 'failedError', value: 'counter reset' } }, diskWriteRate: { units: 'MB/s', observedAt: diskAt(10), state: { case: 'unsupportedReason', value: 'counter unavailable' } } },
      { timestamp: cycleAt(20), diskReadRate: { units: 'MB/s', observedAt: diskAt(20), state: { case: 'measured', value: 2 } }, diskWriteRate: { units: 'MB/s', observedAt: diskAt(20), state: { case: 'measured', value: 3 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.diskRead).toEqual([
      { timestamp: '2026-01-01T00:01:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:01:20.000Z', value: 2, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.diskWrite).toEqual([
      { timestamp: '2026-01-01T00:01:00.000Z', value: 1 },
      { timestamp: '2026-01-01T00:01:20.000Z', value: 3, gapBefore: true },
    ]);
  });

  it('hydrates persisted network bandwidth with measured zero and explicit gaps', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), networkBandwidthIn: { units: 'Mbps', state: { case: 'measured', value: 0 } }, networkBandwidthOut: { units: 'Mbps', state: { case: 'measured', value: 2 } } },
      { timestamp: at(10), networkBandwidthIn: { units: 'Mbps', state: { case: 'notYetSampledReason', value: 'waiting for second sample' } }, networkBandwidthOut: { units: 'Mbps', state: { case: 'failedError', value: 'counter reset' } } },
      { timestamp: at(20), networkBandwidthIn: { units: 'Mbps', state: { case: 'measured', value: 1 } }, networkBandwidthOut: { units: 'Mbps', state: { case: 'measured', value: 3 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.networkBandwidthIn).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 1, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.networkBandwidthOut).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 2 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 3, gapBefore: true },
    ]);
  });

  it('keeps process snapshot counts in process units and breaks history on unavailable samples', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), processTotalCount: { units: 'processes', observedAt: at(0), state: { case: 'measured', value: 0 } }, processZombieCount: { units: 'processes', observedAt: at(0), state: { case: 'measured', value: 0 } }, processHighThreadCount: { units: 'processes', observedAt: at(0), state: { case: 'measured', value: 0 } } },
      { timestamp: at(10), processTotalCount: { units: 'processes', observedAt: at(10), state: { case: 'failedError', value: 'collector unavailable' } }, processZombieCount: { units: 'processes', state: { case: 'unsupportedReason', value: 'not supported' } }, processHighThreadCount: { units: 'processes', observedAt: at(10), state: { case: 'measured', value: 2 } } },
      { timestamp: at(20), processTotalCount: { units: 'processes', observedAt: at(20), state: { case: 'measured', value: 18 } }, processZombieCount: { units: 'processes', observedAt: at(20), state: { case: 'measured', value: 0 } }, processHighThreadCount: { units: 'processes', observedAt: at(20), state: { case: 'measured', value: 3 } } },
      { timestamp: at(30), processTotalCount: { units: 'processes', observedAt: at(30), state: { case: 'measured', value: 1.5 } }, processZombieCount: { units: 'processes', observedAt: at(30), state: { case: 'measured', value: 0 } }, processHighThreadCount: { units: 'processes', observedAt: at(30), state: { case: 'measured', value: 0 } } },
      { timestamp: at(40), processTotalCount: { units: 'processes', state: { case: 'measured', value: 20 } }, processHighThreadCount: { units: 'processes', state: { case: 'measured', value: 1 } } },
      { timestamp: at(50), processTotalCount: { units: 'processes', observedAt: at(50), state: { case: 'measured', value: 22 } }, processZombieCount: { units: 'processes', observedAt: at(50), state: { case: 'measured', value: 0 } }, processHighThreadCount: { units: 'processes', observedAt: at(50), state: { case: 'measured', value: 1 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.processTotalCount).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:10.000Z', value: null },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 18 },
      { timestamp: '2026-01-01T00:00:30.000Z', value: null },
      { timestamp: '2026-01-01T00:00:40.000Z', value: null },
      { timestamp: '2026-01-01T00:00:50.000Z', value: 22 },
    ]);
    expect(result.current.metricHistory?.processZombieCount).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:10.000Z', value: null },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:30.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:40.000Z', value: null },
      { timestamp: '2026-01-01T00:00:50.000Z', value: 0 },
    ]);
    expect(result.current.metricHistory?.processHighThreadCount).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:10.000Z', value: 2 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 3 },
      { timestamp: '2026-01-01T00:00:30.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:40.000Z', value: null },
      { timestamp: '2026-01-01T00:00:50.000Z', value: 1 },
    ]);
  });

  it('keeps per-interface packet history separate and breaks it at pending samples', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(0), networkInterfaces: [{ name: 'eth0', receivePacketsPerSecond: { units: 'packets/second', state: { case: 'measured', value: 4 } }, transmitPacketsPerSecond: { units: 'packets/second', state: { case: 'measured', value: 2 } } }, { name: 'wlan0', receivePacketsPerSecond: { units: 'packets/second', state: { case: 'measured', value: 20 } } }] },
      { timestamp: at(10), networkInterfaces: [{ name: 'eth0', receivePacketsPerSecond: { units: 'packets/second', state: { case: 'notYetSampledReason', value: 'counter baseline pending' } }, transmitPacketsPerSecond: { units: 'packets/second', state: { case: 'failedError', value: 'counter reset' } } }] },
      { timestamp: at(20), networkInterfaces: [{ name: 'eth0', receivePacketsPerSecond: { units: 'packets/second', state: { case: 'measured', value: 8 } }, transmitPacketsPerSecond: { units: 'packets/second', state: { case: 'measured', value: 3 } } }] },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn(), true));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(mocks.protoFetch.mock.calls[0]?.[0]).toBe('/metrics/timeline?window=60&view=network');
    expect(result.current.metricHistory?.networkInterfaces?.eth0?.receivePackets).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 4 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 8, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.networkInterfaces?.eth0?.transmitPackets).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 2 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 3, gapBefore: true },
    ]);
    expect(result.current.metricHistory?.networkInterfaces?.wlan0?.receivePackets).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 20 },
    ]);
  });

  it('uses GPU observation times and never invents missing or repeated readings', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      { timestamp: at(10), gpu: { units: 'percent', observedAt: at(5), state: { case: 'measured', value: 4 } } },
      { timestamp: at(20), gpu: { units: 'percent', observedAt: at(5), state: { case: 'measured', value: 4 } } },
      { timestamp: at(30), gpu: { units: 'percent', state: { case: 'measured', value: 0 } } },
      { timestamp: at(40), gpu: { units: 'percent', observedAt: at(35), state: { case: 'measured', value: 0 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.gpu).toEqual([
      { timestamp: '2026-01-01T00:00:05.000Z', value: 4 },
      { timestamp: '2026-01-01T00:00:35.000Z', value: 0, gapBefore: true },
    ]);
  });

  it('marks a returning interface after an absent cycle and preserves zero rates for arbitrary interface names', async () => {
    const sample = (seconds: number, names: string[]) => ({
      timestamp: timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds))),
      networkInterfaces: names.map(name => ({
        name, receiveBytesPerSecond: { units: 'bytes/second', state: { case: 'measured', value: 0 } },
      })),
    });
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, samples: [
      sample(0, ['constructor', 'eth0']), sample(10, ['eth0']), sample(20, ['constructor', 'eth0']),
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn(), true));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    const interfaces = result.current.metricHistory?.networkInterfaces;
    expect(interfaces?.['constructor']?.receiveBytes).toEqual([
      { timestamp: '2026-01-01T00:00:00.000Z', value: 0 },
      { timestamp: '2026-01-01T00:00:20.000Z', value: 0, gapBefore: true },
    ]);
    expect(interfaces?.eth0?.receiveBytes.map(point => point.gapBefore ?? false)).toEqual([false, false, false]);
  });

  it('does not treat cycles without a GPU observation as failed probes', async () => {
    const at = (seconds: number) => timestampFromDate(new Date(Date.UTC(2026, 0, 1, 0, 0, seconds)));
    const measured = (seconds: number, value: number) => ({ timestamp: at(seconds), gpu: { units: 'percent', observedAt: at(seconds), state: { case: 'measured', value } } });
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 120, samples: [
      measured(0, 1), { timestamp: at(10) }, measured(20, 2), { timestamp: at(30) }, measured(40, 3),
      { timestamp: at(50), gpu: { units: 'percent', state: { case: 'failedError', value: 'probe failed' } } }, measured(60, 0),
      { timestamp: at(70) }, { timestamp: at(80) }, { timestamp: at(90) }, measured(100, 4),
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(); });
    expect(result.current.metricHistory?.gpu?.map(point => point.gapBefore ?? false)).toEqual([false, false, false, true, true]);
    expect(result.current.metricHistory?.gpu?.map(point => point.value)).toEqual([1, 2, 3, 0, 4]);
  });

  it('fails closed on incomplete or wrong-window timelines and clears errors on retry', async () => {
    const setError = vi.fn();
    const { result } = renderHook(() => useMetricHistory(setError));
    mocks.protoFetch.mockResolvedValueOnce({ samples: undefined });
    await act(async () => { await result.current.fetchMetricsTimeline(); });
    expect(result.current.metricHistory).toBeNull();
    expect(setError).toHaveBeenLastCalledWith({ error: 'Metrics history response is missing its sample list' });
    mocks.protoFetch.mockRejectedValueOnce(new Error('timeline failed'));
    await act(async () => { await result.current.fetchMetricsTimeline(); });
    expect(setError).toHaveBeenCalledWith({ error: 'timeline failed' });
    mocks.protoFetch.mockResolvedValueOnce({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 42 } } }] });
    await act(async () => { await result.current.fetchMetricsTimeline(120); });
    expect(setError).toHaveBeenLastCalledWith({ error: 'Metrics history returned 60s for a 120s request' });
    mocks.protoFetch.mockResolvedValueOnce({ windowSeconds: 120, samples: [] });
    await act(async () => { await result.current.fetchMetricsTimeline(); });
    expect(setError).toHaveBeenLastCalledWith(null);
    expect(result.current.metricHistory?.windowSeconds).toBe(120);
  });

  it('clears the old failure as a retry starts while retaining same-window observations', async () => {
    const setError = vi.fn();
    const { result } = renderHook(() => useMetricHistory(setError));
    mocks.protoFetch.mockResolvedValueOnce({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 42 } } }] });
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    setError.mockClear();

    let finish!: (value: unknown) => void;
    mocks.protoFetch.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    let pending!: Promise<void>;
    act(() => { pending = result.current.fetchMetricsTimeline(60); });
    expect(result.current.historyLoading).toBe(true);
    expect(setError).toHaveBeenLastCalledWith(null);
    expect(result.current.metricHistory?.cpu).toEqual([{ timestamp: '2026-02-02T00:00:00.000Z', value: 42 }]);
    await act(async () => {
      finish({ windowSeconds: 60, samples: [] });
      await pending;
    });
    expect(result.current.historyLoading).toBe(false);
    expect(result.current.metricHistory?.windowSeconds).toBe(60);
  });

  it('keeps refresh state accurate when a history request fails or is invalidated', async () => {
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    let finish!: (value: unknown) => void;
    mocks.protoFetch.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    let pending!: Promise<void>;
    act(() => { pending = result.current.fetchMetricsTimeline(60); });
    expect(result.current.historyLoading).toBe(true);
    act(() => { result.current.invalidatePending(); });
    expect(result.current.historyLoading).toBe(false);
    await act(async () => {
      finish({ windowSeconds: 60, samples: [] });
      await pending;
    });
    expect(result.current.metricHistory).toBeNull();
    expect(result.current.historyLoading).toBe(false);

    mocks.protoFetch.mockRejectedValueOnce(new Error('history unavailable'));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.historyLoading).toBe(false);
  });

  it('times out a stalled history request, preserves last-good samples, and releases loading', async () => {
    vi.useFakeTimers();
    try {
      const setError = vi.fn();
      mocks.protoFetch.mockResolvedValueOnce({
        windowSeconds: 60,
        samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 42 } } }],
      });
      const { result } = renderHook(() => useMetricHistory(setError));
      await act(async () => { await result.current.fetchMetricsTimeline(60); });
      const lastGoodHistory = result.current.metricHistory;
      mocks.protoFetch.mockImplementationOnce(() => new Promise(() => undefined));

      let pending!: Promise<void>;
      act(() => { pending = result.current.fetchMetricsTimeline(120); });
      expect(result.current.historyLoading).toBe(true);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS);
        await pending;
      });

      expect(result.current.historyLoading).toBe(false);
      expect(result.current.metricHistory).toBe(lastGoodHistory);
      expect(setError).toHaveBeenLastCalledWith(expect.objectContaining({
        error: 'Request timed out',
        detail: { code: 'network', message: 'No response after 15 seconds.', retryable: true, recovery: 'wait' },
      }));
      const request = mocks.protoFetch.mock.calls.at(-1)?.[2] as RequestInit | undefined;
      expect(request?.signal?.aborted).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it('preserves measured GPU session gaps and ignores repeated timestamps', () => {
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    act(() => {
      result.current.appendGpuPoint('2026-02-02T00:00:00.000Z', 12);
      result.current.appendGpuPoint('2026-02-02T00:00:00.000Z', 12);
      result.current.appendGpuPoint('2026-02-01T23:59:55.000Z', 99);
      result.current.appendGpuPoint('2026-02-02T00:00:10.000Z', 0, true);
    });
    expect(result.current.metricHistory?.gpu).toEqual([
      { timestamp: '2026-02-02T00:00:00.000Z', value: 12 },
      { timestamp: '2026-02-02T00:00:10.000Z', value: 0, gapBefore: true },
    ]);
  });

  it('invalidates a pending timeline read without erasing the last history', async () => {
    let finish!: (value: unknown) => void;
    mocks.protoFetch.mockResolvedValueOnce({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 42 } } }] });
    mocks.protoFetch.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    act(() => { void result.current.fetchMetricsTimeline(60); });
    await waitFor(() => { expect(finish).toBeDefined(); });
    const options = mocks.protoFetch.mock.calls.at(-1)?.[2] as RequestInit | undefined;
    expect(options?.signal?.aborted).toBe(false);
    act(() => { result.current.invalidatePending(); });
    expect(options?.signal?.aborted).toBe(true);
    expect(result.current.historyLoading).toBe(false);
    await act(async () => { finish({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 99 } } }] }); await Promise.resolve(); });
    expect(result.current.metricHistory?.cpu.map(point => point.value)).toEqual([42]);
  });

  it('does not restore machine A history when its request finishes after switching to machine B', async () => {
    let finishA!: (value: unknown) => void;
    let finishB!: (value: unknown) => void;
    mocks.protoFetch.mockImplementation((url: string) => new Promise(resolve => {
      if (url.includes('node=machine-a')) finishA = resolve;
      else if (url.includes('node=machine-b')) finishB = resolve;
      else resolve({ windowSeconds: 60, samples: [] });
    }));
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    let requestA!: Promise<void>;
    let requestB!: Promise<void>;

    act(() => { requestA = result.current.fetchMetricsTimeline(60, 'machine-a'); });
    await waitFor(() => { expect(finishA).toBeDefined(); });
    act(() => {
      result.current.clearHistory();
      requestB = result.current.fetchMetricsTimeline(60, 'machine-b');
    });
    await waitFor(() => { expect(finishB).toBeDefined(); });
    expect(mocks.protoFetch.mock.calls.map(([url]) => url)).toEqual([
      '/metrics/timeline?window=60&node=machine-a&view=chart',
      '/metrics/timeline?window=60&node=machine-b&view=chart',
    ]);

    await act(async () => {
      finishA({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 99 } } }] });
      await requestA;
    });
    expect(result.current.metricHistory).toBeNull();
    expect(result.current.historyLoading).toBe(true);

    await act(async () => {
      finishB({ windowSeconds: 60, samples: [{ timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 24 } } }] });
      await requestB;
    });
    expect(result.current.metricHistory?.cpu).toEqual([{ timestamp: '2026-02-02T00:00:00.000Z', value: 24 }]);
    expect(result.current.historyLoading).toBe(false);
  });

  it('counts untimed cycles without plotting their measurements', async () => {
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 60, sampleIntervalSeconds: 5, samples: [
      { timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 41 } } },
      { cpu: { units: 'percent', state: { case: 'measured', value: 91 } } },
      { timestamp: pointTime, cpu: { units: 'percent', state: { case: 'measured', value: 42 } } },
      { timestamp: timestampFromDate(new Date(Date.now() + 60_000)), cpu: { units: 'percent', state: { case: 'measured', value: 99 } } },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(60); });
    expect(result.current.metricHistory?.missingTimestampCount).toBe(1);
    expect(result.current.metricHistory?.invalidTimestampCount).toBe(1);
    expect(result.current.metricHistory?.cpu).toEqual([
      { timestamp: '2026-02-02T00:00:00.000Z', value: 41 },
      { timestamp: '2026-02-02T00:00:00.000Z', value: 42, gapBefore: true },
    ]);
    act(() => { result.current.appendGpuPoint('2026-01-01T00:00:00Z', 3); });
    expect(result.current.metricHistory?.missingTimestampCount).toBe(1);
  });

  it('retains measured kernel history without inventing zero for unsupported or old samples', async () => {
    mocks.protoFetch.mockResolvedValue({ windowSeconds: 120, sampleIntervalSeconds: 5, samples: [
      { timestamp: pointTime, kernelMemory: { slabBytes: { units: 'bytes', state: { case: 'measured', value: 18000 } }, unreclaimableBytes: { units: 'bytes', state: { case: 'measured', value: 13000 } }, reclaimableBytes: { units: 'bytes', state: { case: 'measured', value: 0 } } } },
      { timestamp: pointTime, kernelMemory: { slabBytes: { units: 'bytes', state: { case: 'unsupportedReason', value: 'not Linux' } } } },
      { timestamp: pointTime },
    ] });
    const { result } = renderHook(() => useMetricHistory(vi.fn()));
    await act(async () => { await result.current.fetchMetricsTimeline(); });
    expect(result.current.metricHistory?.kernelSlab?.map(point => point.value)).toEqual([18000]);
    expect(result.current.metricHistory?.kernelUnreclaimable?.map(point => point.value)).toEqual([13000]);
    expect(result.current.metricHistory?.kernelReclaimable?.map(point => point.value)).toEqual([0]);
    act(() => { result.current.appendGpuPoint('now', 9); });
    expect(result.current.metricHistory?.kernelUnreclaimable?.map(point => point.value)).toEqual([13000]);
  });

  it('checks health, toggles maintenance, and surfaces server errors', async () => {
    const { result } = renderHook(() => useHealthCheck());
    await act(async () => { expect(await result.current.checkHealth()).toBe(true); });
    expect(result.current.healthStatus?.status).toBe('healthy');
    await act(async () => { await result.current.toggleMonitoring(); });
    expect(mocks.protoFetch).toHaveBeenCalledWith('/maintenance/state', expect.anything(), expect.objectContaining({ method: 'POST' }));

    mocks.protoFetch.mockResolvedValueOnce({ success: false, error: 'cannot change' });
    await act(async () => { await result.current.toggleMonitoring(); });
    await waitFor(() => { expect(result.current.healthError).toBeNull(); });
  });

  it('keeps the latest health result and releases loading when a superseded request is aborted', async () => {
    const resolvers: Array<(value: unknown) => void> = [];
    mocks.apiFetch.mockImplementation(() => new Promise(resolve => { resolvers.push(resolve); }));
    const { result } = renderHook(() => useHealthCheck());
    expect(result.current.isCheckingHealth).toBe(true);

    let first: Promise<boolean> | undefined;
    let second: Promise<boolean> | undefined;
    act(() => { first = result.current.checkHealth(); });
    act(() => { second = result.current.checkHealth(); });
    expect(result.current.isCheckingHealth).toBe(true);
    const healthCalls = mocks.apiFetch.mock.calls.filter(([path]) => path === '/health');
    expect(healthCalls[0]?.[2]?.signal).toBeInstanceOf(AbortSignal);
    expect(healthCalls[0]?.[2]?.signal?.aborted).toBe(true);
    expect(healthCalls[1]?.[2]?.signal?.aborted).toBe(false);

    await act(async () => {
      resolvers[1]?.({ status: 'unhealthy', timestamp: new Date().toISOString(), processor_active: false });
      expect(await second).toBe(true);
    });
    expect(result.current.isCheckingHealth).toBe(false);
    expect(result.current.healthStatus?.status).toBe('unhealthy');

    await act(async () => {
      resolvers[0]?.({ status: 'healthy', timestamp: new Date().toISOString(), processor_active: true });
      expect(await first).toBe(false);
    });
    expect(result.current.isCheckingHealth).toBe(false);
    expect(result.current.healthStatus?.status).toBe('unhealthy');
  });

  it('ends a stalled health check and exposes its retryable timeout instead of loading forever', async () => {
    vi.useFakeTimers();
    try {
      mocks.apiFetch.mockImplementationOnce(() => new Promise(() => undefined));
      const { result } = renderHook(() => useHealthCheck());
      let pending!: Promise<boolean>;
      act(() => { pending = result.current.checkHealth(); });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS);
        expect(await pending).toBe(false);
      });

      expect(result.current.isCheckingHealth).toBe(false);
      expect(result.current.healthError).toContain('No response after 15 seconds.');
      expect(mocks.apiFetch.mock.calls.at(-1)?.[2]?.signal?.aborted).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

  it('reconciles a timed-out maintenance change without retrying the mutation', async () => {
    vi.useFakeTimers();
    try {
      const { result } = renderHook(() => useHealthCheck());
      await act(async () => { expect(await result.current.checkHealth()).toBe(true); });
      mocks.protoFetch.mockImplementationOnce(() => new Promise(() => undefined));
      let pending!: Promise<void>;
      act(() => { pending = result.current.toggleMonitoring(); });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS);
        await pending;
      });

      const mutation = mocks.protoFetch.mock.calls.at(-1);
      expect(mutation?.[0]).toBe('/maintenance/state');
      expect(mutation?.[2]?.signal?.aborted).toBe(true);
      expect(mocks.protoFetch.mock.calls.filter(([path]) => path === '/maintenance/state')).toHaveLength(1);
      expect(mocks.apiFetch.mock.calls.filter(([path]) => path === '/health')).toHaveLength(2);
      expect(result.current.healthStatus?.processor_active).toBe(true);
      expect(result.current.isCheckingHealth).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it('loads health when toggled before the first health response exists', async () => {
    const { result } = renderHook(() => useHealthCheck());
    await act(async () => { await result.current.toggleMonitoring(); });
    expect(mocks.apiFetch).toHaveBeenCalledWith('/health', expect.any(Function), expect.objectContaining({ headers: { Accept: 'application/json' } }));
  });

  it('reports health and maintenance failures, including unknown error values', async () => {
    const { result } = renderHook(() => useHealthCheck());
    mocks.apiFetch.mockRejectedValueOnce('offline');
    await act(async () => { expect(await result.current.checkHealth()).toBe(false); });
    expect(result.current.healthError).toBe('Unknown error');

    mocks.apiFetch.mockResolvedValueOnce({ status: 'healthy', timestamp: new Date().toISOString(), maintenance_state: 'inactive' });
    await act(async () => { expect(await result.current.checkHealth()).toBe(true); });
    mocks.protoFetch.mockResolvedValueOnce({ success: false });
    mocks.apiFetch.mockRejectedValueOnce(new Error('refresh failed'));
    await act(async () => { await result.current.toggleMonitoring(); });
    await waitFor(() => { expect(result.current.healthError).toBe('refresh failed'); });
    expect(result.current.healthStatus?.status).toBe('healthy');
  });

  it('does not publish a health response after unmount', async () => {
    let resolveHealth: ((value: unknown) => void) | undefined;
    mocks.apiFetch.mockImplementationOnce(() => new Promise(resolve => { resolveHealth = resolve; }));
    const { result, unmount } = renderHook(() => useHealthCheck());
    const pending = result.current.checkHealth();
    const healthRequest = mocks.apiFetch.mock.calls.find(([path]) => path === '/health');
    expect(healthRequest?.[2]?.signal?.aborted).toBe(false);
    unmount();
    expect(healthRequest?.[2]?.signal?.aborted).toBe(true);
    resolveHealth?.({ status: 'healthy', timestamp: new Date().toISOString() });
    await pending;
  });

  it('withdraws a health result when its source-observation freshness window expires', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-09T12:00:00Z'));
    mocks.apiFetch.mockResolvedValueOnce({ status: 'healthy', timestamp: '2026-12-09T12:00:00Z', processor_active: true });
    const { result } = renderHook(() => useHealthCheck());

    await act(async () => { expect(await result.current.checkHealth()).toBe(true); });
    expect(result.current.healthStatus?.status).toBe('healthy');
    expect(result.current.healthStale).toBe(false);

    await act(async () => { await vi.advanceTimersByTimeAsync(HEALTH_FRESHNESS_MS + 1); });
    expect(result.current.healthStatus).toBeNull();
    expect(result.current.healthStale).toBe(true);
    expect(result.current.healthError).toBeNull();
    vi.useRealTimers();
  });

  it('withdraws an old source observation immediately even when the response just arrived', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-09T12:00:00Z'));
    mocks.apiFetch.mockResolvedValueOnce({
      status: 'healthy',
      timestamp: '2026-12-09T11:57:59.999Z',
      processor_active: true,
      maintenance_state: 'active',
    });
    const { result } = renderHook(() => useHealthCheck());

    await act(async () => { expect(await result.current.checkHealth()).toBe(true); });
    expect(result.current.healthStatus).toBeNull();
    expect(result.current.healthStale).toBe(true);
    expect(result.current.healthError).toBeNull();

    await act(async () => { await result.current.toggleMonitoring(); });
    expect(mocks.apiFetch).toHaveBeenCalledTimes(2);
    expect(mocks.protoFetch).not.toHaveBeenCalled();
    vi.useRealTimers();
  });

});
