// DOC: docs/internal/SEAMS.md#ui-lifecycle-and-shared-utility-seams
import { useState, useEffect, useLayoutEffect, useCallback, useRef, useMemo } from 'react';
import { timestampMs } from '@bufbuild/protobuf/wkt';
import { protoFetch, toApiError } from '../../../shared/api/apiFetch';
import { parseDeviceGraph, parseMetricsResponse } from '../../../shared/api/current-metrics-contract';
import { toIsoString } from '../../../shared/utils/timestamps';
import { usePolling } from '../../../shared/hooks/usePolling';
import { useMountedRef } from '../../../shared/hooks/useMountedRef';
import { useHealthCheck } from './useHealthCheck';
import { useMetricHistory } from './useMetricHistory';
import { measuredValueInUnit } from '../../metrics/metricEvidence';
import { requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';
import type { SystemHealthStatus } from '../model';
import type {
  MetricsResponse,
  DeviceGraph,
  DetailedMetrics,
  ProcessMonitorData,
  InfrastructureMonitorData,
  Investigation,
  APIError
} from '../../../types';

export type Subsystem = 'metrics' | 'history' | 'detailedMetrics' | 'deviceGraph' | 'processes' | 'infrastructure' | 'investigations';
type RequestResult<T> = { status: 'ready'; value: T } | { status: 'failed' } | { status: 'stale' };

const MAX_METRICS_POLL_INTERVAL_MS = 60000;

interface UseSystemMonitorReturn {
  metrics: MetricsResponse | null;
  deviceGraph: DeviceGraph | null;
  deviceGraphLoading: boolean;
  detailedMetrics: DetailedMetrics | null;
  processMonitorData: ProcessMonitorData | null;
  infrastructureData: InfrastructureMonitorData | null;
  investigations: Investigation[];
  metricHistory: import('../../../types').MetricHistory | null;
  historyLoading: boolean;
  isLoading: boolean;
  error: APIError | null;
  subsystemErrors: Partial<Record<Subsystem, APIError>>;
  isStale: boolean;
  lastSuccessfulFetch: Date | null;
  /** When the polling loop last tried, so a surface can count down honestly. */
  lastAttemptAt: Date | null;
  /** The real polling period for the current subject, in seconds. */
  retryIntervalSeconds: number;
  healthStatus: SystemHealthStatus | null;
  healthStale: boolean;
  healthError: string | null;
  isCheckingHealth: boolean;
  toggleMonitoring: () => Promise<void>;
  refreshHealth: () => Promise<void>;
  refresh: () => Promise<void>;
  refreshDeviceGraph: () => Promise<void>;
  refreshInfrastructure: () => Promise<void>;
  refreshMetrics: () => Promise<void>;
}

interface UseSystemMonitorOptions {
  enabled?: boolean;
  /** Keep telemetry requests off non-diagnostic routes while retaining API health checks. */
  active?: boolean;
  /** Process inventory is collected only while its CPU diagnosis surface is visible. */
  processes?: boolean;
  /** Only Network detail plots rates for individual interfaces. */
  interfaceHistory?: boolean;
  node?: string;
  /** The same node ID can be re-enrolled or transferred. */
  binding?: string;
}

export const useSystemMonitor = (historyWindowSeconds = 120, options: UseSystemMonitorOptions = {}): UseSystemMonitorReturn => {
  const pollingEnabled = options.enabled ?? true;
  const monitorActive = options.active ?? true;
  const processesActive = (options.processes ?? monitorActive) && monitorActive;
  const processesActiveRef = useRef(processesActive);
  const contextRef = useRef({
    node: options.node,
    binding: options.binding,
    enabled: pollingEnabled,
    active: monitorActive,
    generation: 0,
    subjectGeneration: 0,
  });
  const [stateGeneration, setStateGeneration] = useState(0);
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null);
  const [deviceGraph, setDeviceGraph] = useState<DeviceGraph | null>(null);
  const [deviceGraphLoading, setDeviceGraphLoading] = useState(false);
  const deviceGraphRequestGeneration = useRef(0);
  const [detailedMetrics, setDetailedMetrics] = useState<DetailedMetrics | null>(null);
  const [processMonitorData, setProcessMonitorData] = useState<ProcessMonitorData | null>(null);
  const [infrastructureData, setInfrastructureData] = useState<InfrastructureMonitorData | null>(null);
  const [investigations, setInvestigations] = useState<Investigation[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [subsystemErrors, setSubsystemErrors] = useState<Partial<Record<Subsystem, APIError>>>({});
  const [lastSuccessfulFetch, setLastSuccessfulFetch] = useState<Date | null>(null);
  const [lastAttemptAt, setLastAttemptAt] = useState<Date | null>(null);
  const [consecutiveFailures, setConsecutiveFailures] = useState(0);
  const mountedRef = useMountedRef();
  const requestControllersRef = useRef<Partial<Record<Subsystem, AbortController>>>({});
  const initialMetricsReadSettledRef = useRef(false);
  const diskGapRef = useRef(false);
  const lastDiskObservationRef = useRef<string | null>(null);
  const gpuGapRef = useRef(false);
  const lastGpuObservationRef = useRef<string | null>(null);

  const setSubsystemError = useCallback((subsystem: Subsystem, err: APIError | null) => {
    setSubsystemErrors(prev => {
      if (err === null) {
        if (!(subsystem in prev)) return prev;
        const { [subsystem]: _omit, ...rest } = prev;
        return rest;
      }
      return { ...prev, [subsystem]: err };
    });
  }, []);

  const cancelRequests = useCallback(() => {
    for (const controller of Object.values(requestControllersRef.current)) controller?.abort();
    requestControllersRef.current = {};
  }, []);

  const request = useCallback(async <T,>(
    subsystem: Subsystem,
    load: (signal: AbortSignal) => Promise<T>,
  ): Promise<RequestResult<T>> => {
    requestControllersRef.current[subsystem]?.abort();
    const controller = new AbortController();
    requestControllersRef.current[subsystem] = controller;
    const generation = contextRef.current.generation;
    const obsolete = () => !mountedRef.current
      || controller.signal.aborted
      || generation !== contextRef.current.generation;
    try {
      const result = await requestWithDeadline(controller, load);
      if (result.kind === 'timeout') {
        if (!mountedRef.current || generation !== contextRef.current.generation) return { status: 'stale' };
        setSubsystemError(subsystem, requestTimeoutError());
        return { status: 'failed' };
      }
      if (result.kind === 'aborted') return { status: 'stale' };
      const value = result.value;
      if (obsolete()) return { status: 'stale' };
      setSubsystemError(subsystem, null);
      return { status: 'ready', value };
    } catch (err) {
      if (obsolete()) return { status: 'stale' };
      setSubsystemError(subsystem, toApiError(err));
      return { status: 'failed' };
    } finally {
      if (requestControllersRef.current[subsystem] === controller) {
        requestControllersRef.current[subsystem] = undefined;
      }
    }
  }, [mountedRef, setSubsystemError]);

  useEffect(() => () => {
    cancelRequests();
    deviceGraphRequestGeneration.current++;
  }, [cancelRequests]);

  const error = useMemo(() => {
    const values = Object.values(subsystemErrors);
    return values.length > 0 ? values[0] ?? null : null;
  }, [subsystemErrors]);

  const { healthStatus, healthStale, healthError, isCheckingHealth, checkHealth, refreshHealth, toggleMonitoring } = useHealthCheck();
  const setHistoryError = useCallback((err: APIError | null) => { setSubsystemError('history', err); }, [setSubsystemError]);
  const { metricHistory, historyLoading, fetchMetricsTimeline, clearHistory, invalidatePending, appendGpuPoint, appendDiskPoints } = useMetricHistory(setHistoryError, options.interfaceHistory);
  // Request generations describe committed views. Updating refs during render
  // lets an interrupted navigation invalidate requests for the still-visible
  // subject, so advance them only after React commits the new context.
  useLayoutEffect(() => {
    const previous = contextRef.current;
    const subjectChanged = previous.node !== options.node || previous.binding !== options.binding;
    const viewChanged = previous.enabled !== pollingEnabled || previous.active !== monitorActive;
    if (subjectChanged || viewChanged) {
      contextRef.current = {
        node: options.node,
        binding: options.binding,
        enabled: pollingEnabled,
        active: monitorActive,
        generation: previous.generation + 1,
        subjectGeneration: previous.subjectGeneration + Number(subjectChanged),
      };
    }
    if (viewChanged) {
      invalidatePending();
    }
    processesActiveRef.current = processesActive;
    if (subjectChanged || viewChanged) cancelRequests();
  }, [options.binding, options.node, pollingEnabled, monitorActive, processesActive, invalidatePending, cancelRequests]);
  useEffect(() => { if (!pollingEnabled) setIsLoading(false); }, [pollingEnabled]);
  const remoteNodeSelected = Boolean(options.node);
  // Remote readings cross a relay, so they are polled less often than local
  // ones. The value is named because surfaces quote it back to the reader.
  const metricsPollIntervalMs = remoteNodeSelected ? 15000 : 5000;
  // A route can suspend polling for longer than the collector's retry window.
  // Re-entering Overview must show the retained observation as stale until a
  // successful sample arrives, even though no failed poll occurred off-route.
  const isStale = consecutiveFailures >= 3 || (
    pollingEnabled
    && lastSuccessfulFetch !== null
    && Date.now() - lastSuccessfulFetch.getTime() > metricsPollIntervalMs * 3
  );

  const params = new URLSearchParams();
  if (options.node) {
    params.set('node', options.node);
    if (options.binding !== undefined) params.set('binding', options.binding);
  }
  const query = params.size ? `?${params}` : '';

  const fetchMetrics = useCallback(async () => {
    const url = `/metrics/current${query}`;
    const result = await request('metrics', signal => protoFetch(url, parseMetricsResponse, { signal }));
    if (result.status === 'stale') return;
    if (result.status === 'failed') {
      gpuGapRef.current = true;
      setConsecutiveFailures(prev => prev + 1);
      return false;
    }
    const data = result.value;
    setMetrics(data);
    setLastSuccessfulFetch(new Date());
    setConsecutiveFailures(0);
    const gpuAt = data.gpu?.observedAt;
    const gpuValue = measuredValueInUnit(data.gpu, 'percent');
    if (gpuAt && gpuValue !== undefined && gpuValue >= 0 && gpuValue <= 100) {
      const observedAt = toIsoString(gpuAt);
      if (!lastGpuObservationRef.current || observedAt > lastGpuObservationRef.current) {
        appendGpuPoint(observedAt, gpuValue, gpuGapRef.current, data.gpu?.cycleId);
        lastGpuObservationRef.current = observedAt;
        gpuGapRef.current = false;
      }
    } else {
      gpuGapRef.current = true;
    }
    return true;
  }, [query, appendGpuPoint, request]);

  const fetchDeviceGraph = useCallback(async () => {
    const requestGeneration = ++deviceGraphRequestGeneration.current;
    setDeviceGraphLoading(true);
    const url = `/metrics/devices${query}`;
    try {
      const result = await request('deviceGraph', signal => protoFetch(url, parseDeviceGraph, { signal }));
      if (requestGeneration !== deviceGraphRequestGeneration.current) return;
      if (result.status === 'ready') setDeviceGraph(result.value);
    } finally {
      if (requestGeneration === deviceGraphRequestGeneration.current) setDeviceGraphLoading(false);
    }
  }, [query, request]);

  // Local CPU rates require two observations. Give a cold sampler one extra
  // read on the normal value loop, without accelerating other inventories.
  const processWarmup = useRef<'initial' | 'pending' | 'done'>('initial');
  const fetchDetailedMetrics = useCallback(async () => {
    const url = `/metrics/detailed${query}`;
    const result = await request('detailedMetrics', async signal => {
      const { parseDetailedMetrics } = await import('../../../shared/api/proto-contracts/metrics-details');
      return protoFetch(url, parseDetailedMetrics, { signal });
    });
    if (result.status !== 'ready') return;
    setDetailedMetrics(result.value);
    const rows = result.value.cpuDetails?.topProcesses;
    if (processWarmup.current === 'initial' && rows?.length &&
      rows.every(row => row.cpuSecondsState?.state.case === 'notYetSampledReason')) {
      processWarmup.current = 'pending';
    } else {
      processWarmup.current = 'done';
    }
  }, [query, request]);

  const fetchProcessMonitorData = useCallback(async () => {
    const url = `/metrics/processes${query}`;
    const result = await request('processes', async signal => {
      const { parseProcessMonitorData } = await import('../../../shared/api/proto-contracts/metrics-details');
      return protoFetch(url, parseProcessMonitorData, { signal });
    });
    if (result.status === 'ready') setProcessMonitorData(result.value);
  }, [query, request]);

  const fetchInfrastructureData = useCallback(async () => {
    const result = await request('infrastructure', async signal => {
      const { parseInfrastructureMonitorData } = await import('../../../shared/api/proto-contracts/metrics-details');
      return protoFetch(`/metrics/infrastructure${query}`, parseInfrastructureMonitorData, { signal });
    });
    if (result.status === 'stale') return;
    if (result.status === 'failed') {
      diskGapRef.current = true;
      return;
    }
    const data = result.value;
    setInfrastructureData(data);
    const read = measuredValueInUnit(data.storageIo?.readRate, 'MB/s');
    const write = measuredValueInUnit(data.storageIo?.writeRate, 'MB/s');
    const readAt = data.storageIo?.readRate?.observedAt;
    const writeAt = data.storageIo?.writeRate?.observedAt;
    const readCycleId = data.storageIo?.readRate?.cycleId;
    const writeCycleId = data.storageIo?.writeRate?.cycleId;
    const sameCycle = Boolean(readCycleId && writeCycleId && readCycleId === writeCycleId);
    if (readAt && writeAt && readAt.seconds === writeAt.seconds && readAt.nanos === writeAt.nanos && sameCycle && read !== undefined && write !== undefined && read >= 0 && write >= 0) {
      const observedAt = toIsoString(readAt);
      if (!lastDiskObservationRef.current || observedAt > lastDiskObservationRef.current) {
        appendDiskPoints(observedAt, read, write, diskGapRef.current, readCycleId);
        lastDiskObservationRef.current = observedAt;
        diskGapRef.current = false;
      }
    } else {
      diskGapRef.current = true;
    }
  }, [appendDiskPoints, query, request]);

  const fetchInvestigations = useCallback(async () => {
    const result = await request('investigations', async signal => {
      const { parseInvestigations } = await import('../../../shared/api/proto-contracts/investigations');
      const params = new URLSearchParams({ limit: '10' });
      if (options.node) {
        params.set('node', options.node);
        if (options.binding !== undefined) params.set('binding', options.binding);
      }
      const data = await protoFetch(`/investigations?${params.toString()}`, parseInvestigations, { signal });
      return [...data].sort((a, b) => {
        const aTime = a.startTime ? timestampMs(a.startTime) : NaN;
        const bTime = b.startTime ? timestampMs(b.startTime) : NaN;
        return isNaN(bTime) && isNaN(aTime)
          ? 0
          : isNaN(bTime)
          ? -1
          : isNaN(aTime)
          ? 1
          : bTime - aTime;
      });
    });
    if (result.status === 'ready') setInvestigations(result.value);
  }, [options.binding, options.node, request]);

  const refreshMetrics = useCallback(async () => {
    const generation = contextRef.current.generation;
    // Do not replace an outstanding first read: its stale completion must not
    // clear the busy state for a request that still has no usable reading.
    if (!initialMetricsReadSettledRef.current && requestControllersRef.current.metrics) return;
    if (!initialMetricsReadSettledRef.current) setIsLoading(true);
    // Stamped before the request rather than after it: the countdown a reader
    // sees must be the schedule the loop is actually keeping, and the next tick
    // is scheduled relative to this attempt whether or not it succeeds.
    setLastAttemptAt(new Date());
    await fetchMetrics();
    if (mountedRef.current
      && generation === contextRef.current.generation
      && !requestControllersRef.current.metrics) {
      initialMetricsReadSettledRef.current = true;
      setIsLoading(false);
    }
  }, [fetchMetrics, mountedRef]);

  const pollMetrics = useCallback(() => {
    // The initial read starts outside the poll loop. If it is still running
    // when the first timer fires, skip this tick instead of aborting it.
    if (requestControllersRef.current.metrics) return;
    if (!remoteNodeSelected && processWarmup.current === 'pending' && !requestControllersRef.current.detailedMetrics) {
      processWarmup.current = 'done';
      void fetchDetailedMetrics();
    }
    setLastAttemptAt(new Date());
    return fetchMetrics();
  }, [fetchMetrics, fetchDetailedMetrics, remoteNodeSelected]);

  const fetchDeferredData = useCallback(async () => {
    if (remoteNodeSelected) {
      await Promise.all([fetchDetailedMetrics(), fetchInfrastructureData(), fetchInvestigations()]);
      return;
    }
    await Promise.all([
      fetchDetailedMetrics(),
      fetchInfrastructureData(),
      fetchInvestigations()
    ]);
  }, [
    fetchDetailedMetrics,
    fetchInfrastructureData,
    fetchInvestigations,
    remoteNodeSelected
  ]);

  const refreshPrimary = useCallback(async () => {
    const generation = contextRef.current.generation;
    if (!initialMetricsReadSettledRef.current && requestControllersRef.current.metrics) return;
    // Loading reserves the first-sample layout only. Polling and retries must
    // not replay skeletons or cause hidden state churn over a usable page.
    if (!initialMetricsReadSettledRef.current) setIsLoading(true);
    void checkHealth();
    // Current readings own the overview's initial loading state. Device
    // inventory is supplemental evidence and can arrive later without holding
    // the primary dashboard behind a slow graph request.
    void fetchDeviceGraph();
    await fetchMetrics();

    if (!mountedRef.current || generation !== contextRef.current.generation
      || requestControllersRef.current.metrics) return;
    initialMetricsReadSettledRef.current = true;
    setIsLoading(false);
  }, [checkHealth, fetchDeviceGraph, fetchMetrics, mountedRef]);

  const refresh = useCallback(async () => {
    if (!monitorActive) return;
    const requests = [
      refreshPrimary(),
      fetchDeferredData(),
      fetchMetricsTimeline(historyWindowSeconds, options.node, options.binding),
    ];
    if (processesActiveRef.current) requests.push(fetchProcessMonitorData());
    await Promise.all(requests);
  }, [monitorActive, refreshPrimary, fetchDeferredData, fetchMetricsTimeline, fetchProcessMonitorData, historyWindowSeconds, options.node, options.binding]);

  const refreshInfrastructure = useCallback(async () => {
    if (!monitorActive) return;
    await fetchInfrastructureData();
  }, [fetchInfrastructureData, monitorActive]);

  const refreshDeviceGraph = useCallback(async () => {
    if (!monitorActive) return;
    await fetchDeviceGraph();
  }, [fetchDeviceGraph, monitorActive]);

  // A machine switch is a new observation context. Do not retain local
  // histories or detailed panels while the selected target is remote; those
  // values cannot be silently presented as if they belonged to that machine.
  useEffect(() => {
    initialMetricsReadSettledRef.current = false;
    processWarmup.current = 'initial';
    diskGapRef.current = false;
    lastDiskObservationRef.current = null;
    gpuGapRef.current = false;
    lastGpuObservationRef.current = null;
    setMetrics(null);
    setDeviceGraph(null);
    deviceGraphRequestGeneration.current++;
    setDeviceGraphLoading(false);
    setIsLoading(true);
    setConsecutiveFailures(0);
    setLastSuccessfulFetch(null);
    setLastAttemptAt(null);
    clearHistory();
    setSubsystemErrors({});
    setStateGeneration(contextRef.current.subjectGeneration);
    // Every subject owns its own snapshot, including the local host. Clear all
    // projections before loading the next one so remote details cannot flash
    // under the local identity during the first request.
    setDetailedMetrics(null);
    setProcessMonitorData(null);
    setInfrastructureData(null);
    setInvestigations([]);
  }, [clearHistory, options.node, options.binding]);

  // Process attribution is the most expensive supplemental inventory and only
  // the CPU diagnosis surface can display it. Cancel it immediately on route
  // exit so late responses cannot repopulate a hidden or newly selected view.
  useEffect(() => {
    if (processesActive) {
      void fetchProcessMonitorData();
      return;
    }
    requestControllersRef.current.processes?.abort();
    requestControllersRef.current.processes = undefined;
    setProcessMonitorData(null);
    setSubsystemError('processes', null);
  }, [processesActive, fetchProcessMonitorData, setSubsystemError]);

  // Initial load
  useEffect(() => {
    if (!monitorActive) {
      // Other routes keep the global API-health affordance current but do not
      // spend cycles collecting evidence that no mounted surface can inspect.
      // Keep typed current readings and dated history privately: their own
      // evidence gates can qualify them on return. Drop auxiliary projections
      // that do not carry a complete freshness contract.
      setDeviceGraph(null);
      deviceGraphRequestGeneration.current++;
      setDeviceGraphLoading(false);
      setDetailedMetrics(null);
      setProcessMonitorData(null);
      setInfrastructureData(null);
      setInvestigations([]);
      setSubsystemErrors({});
      setIsLoading(false);
      void checkHealth();
      return;
    }
    // Independent evidence should load on its own schedule. A slow or failed
    // current-metrics collector must not hold back process, infrastructure,
    // investigation, or detailed readings.
    void refreshPrimary();
    void fetchDeferredData();
  }, [monitorActive, checkHealth, fetchDeferredData, refreshPrimary]);

  // The selected time window changes only historical evidence. Keep that
  // request independent from the initial machine load so changing the range
  // does not repeat current metrics and device inventory reads.
  useEffect(() => {
    if (!monitorActive) return;
    void fetchMetricsTimeline(historyWindowSeconds, options.node, options.binding);
  }, [monitorActive, fetchMetricsTimeline, historyWindowSeconds, options.node, options.binding]);

  // A fresh local install starts with collection off. Once the CPU has
  // its first measured interval, the initial timeline predates that sample.
  const awaitingFirstCpu = useRef(false);
  useEffect(() => {
    if (!monitorActive || remoteNodeSelected || !pollingEnabled) {
      awaitingFirstCpu.current = false;
      return;
    }
    if (metrics?.cpu?.state.case === 'notYetSampledReason') {
      awaitingFirstCpu.current = true;
    } else if (awaitingFirstCpu.current && measuredValueInUnit(metrics?.cpu, 'percent') !== undefined) {
      awaitingFirstCpu.current = false;
      if (!historyLoading && metricHistory?.windowSeconds === historyWindowSeconds && !metricHistory.cpu.length) {
        void fetchMetricsTimeline(historyWindowSeconds);
      }
    }
  }, [monitorActive, remoteNodeSelected, pollingEnabled, metrics, historyLoading, metricHistory, historyWindowSeconds, fetchMetricsTimeline]);

  // Set up polling for metrics (every 5 seconds for responsive graphs)
  const effectiveMetricsPollIntervalMs = usePolling(
    pollMetrics,
    metricsPollIntervalMs,
    pollingEnabled && monitorActive,
    { enabled: true, maxIntervalMs: MAX_METRICS_POLL_INTERVAL_MS },
    options.node,
  ) ?? metricsPollIntervalMs;

  // Set up polling for detailed data + health (every 60 seconds)
  const refreshDeferredData = useCallback(() => {
    if (!monitorActive) return checkHealth().then(() => undefined);
    if (remoteNodeSelected) return Promise.all([
      fetchDetailedMetrics(),
      fetchInfrastructureData(),
      fetchInvestigations(),
      ...(processesActiveRef.current ? [fetchProcessMonitorData()] : []),
      fetchMetricsTimeline(historyWindowSeconds, options.node, options.binding),
    ]).then(() => undefined);
    void checkHealth();
    return Promise.all([
      fetchDeviceGraph(), fetchDeferredData(), fetchMetricsTimeline(historyWindowSeconds),
      ...(processesActiveRef.current ? [fetchProcessMonitorData()] : []),
    ]).then(() => undefined);
  }, [monitorActive, fetchDeferredData, fetchDetailedMetrics, fetchInfrastructureData, fetchInvestigations, fetchProcessMonitorData, fetchDeviceGraph, fetchMetricsTimeline, historyWindowSeconds, checkHealth, options.node, options.binding, remoteNodeSelected]);
  // Device inventory, detailed projections, process inventory, infrastructure,
  // and history change more slowly. Keep them off the five-second value loop.
  usePolling(refreshDeferredData, 60000, pollingEnabled, { enabled: true, maxIntervalMs: 300000 });

  // A new subject renders before the reset effect runs. Never expose the old
  // subject's evidence during that render, even for a single commit.
  const subjectReady = contextRef.current.node === options.node
    && contextRef.current.binding === options.binding
    && stateGeneration === contextRef.current.subjectGeneration;
  // Route changes commit before effects run. Hide telemetry off-route in the
  // transition frame; qualified readings remain cached for an honest return.
  const telemetryReady = subjectReady && monitorActive;
  return {
    metrics: telemetryReady ? metrics : null,
    deviceGraph: telemetryReady ? deviceGraph : null,
    deviceGraphLoading: telemetryReady && deviceGraphLoading,
    detailedMetrics: telemetryReady ? detailedMetrics : null,
    processMonitorData: telemetryReady ? processMonitorData : null,
    infrastructureData: telemetryReady ? infrastructureData : null,
    investigations: telemetryReady ? investigations : [],
    metricHistory: telemetryReady ? metricHistory : null,
    historyLoading: monitorActive && (
      !subjectReady
      || historyLoading
      || (!metricHistory && !subsystemErrors.history)
      || Boolean(metricHistory && metricHistory.windowSeconds !== historyWindowSeconds)
    ),
    // Loading describes the first usable reading for this subject. A manual
    // refresh must not replace a useful dashboard with its initial skeleton.
    isLoading: telemetryReady ? isLoading && !metrics : monitorActive,
    error: telemetryReady ? error : null,
    subsystemErrors: telemetryReady ? subsystemErrors : {},
    isStale: telemetryReady && isStale,
    lastSuccessfulFetch: telemetryReady ? lastSuccessfulFetch : null,
    lastAttemptAt: telemetryReady ? lastAttemptAt : null,
    retryIntervalSeconds: (telemetryReady ? effectiveMetricsPollIntervalMs : metricsPollIntervalMs) / 1000,
    healthStatus,
    healthStale,
    healthError,
    isCheckingHealth,
    toggleMonitoring,
    refreshHealth,
    refresh,
    refreshDeviceGraph,
    refreshInfrastructure,
    refreshMetrics
  };
};
