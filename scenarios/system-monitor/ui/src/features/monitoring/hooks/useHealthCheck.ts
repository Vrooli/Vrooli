import { useState, useCallback, useEffect, useRef } from 'react';
// Note: health endpoint returns free-form JSON, no proto schema
import { apiFetch, protoFetch } from '../../../shared/api/apiFetch';
import type { SystemHealthStatus } from '../model';
import { isRecord } from '../../../shared/utils/typeGuards';
import { useMountedRef } from '../../../shared/hooks/useMountedRef';
import { HEALTH_FRESHNESS_MS, healthObservationTimeMs, isHealthObservationCurrent } from '../healthPresentation';
import { requestTimeoutError, requestWithDeadline } from '../../../shared/asyncRequest';

export function parseSystemHealthStatus(value: unknown): SystemHealthStatus {
  if (!isRecord(value)) throw new TypeError('health response must be an object');
  const status = value['status'];
  const service = value['service'];
  const timestamp = value['timestamp'];
  const uptime = value['uptime'];
  const processorActive = value['processor_active'];
  const maintenanceState = value['maintenance_state'];
  if (status !== undefined && typeof status !== 'string') throw new TypeError('health.status must be a string');
  if (service !== undefined && typeof service !== 'string') throw new TypeError('health.service must be a string');
  if (timestamp === undefined) throw new TypeError('health.timestamp is required');
  if (typeof timestamp !== 'string' && typeof timestamp !== 'number') throw new TypeError('health.timestamp must be text or a number');
  if (typeof timestamp === 'string' && (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/i.test(timestamp) || !Number.isFinite(Date.parse(timestamp)))) throw new TypeError('health.timestamp must be a valid RFC3339 time');
  if (typeof timestamp === 'number' && (!Number.isFinite(timestamp) || timestamp <= 0)) throw new TypeError('health.timestamp must be a positive Unix time');
  if (uptime !== undefined && (typeof uptime !== 'number' || !Number.isFinite(uptime))) throw new TypeError('health.uptime must be finite');
  if (processorActive !== undefined && typeof processorActive !== 'boolean') throw new TypeError('health.processor_active must be boolean');
  if (maintenanceState !== undefined && typeof maintenanceState !== 'string') throw new TypeError('health.maintenance_state must be a string');
  return {
    status: typeof status === 'string' ? status : undefined,
    service: typeof service === 'string' ? service : undefined,
    timestamp: typeof timestamp === 'string' || typeof timestamp === 'number' ? timestamp : undefined,
    uptime: typeof uptime === 'number' ? uptime : undefined,
    processor_active: typeof processorActive === 'boolean' ? processorActive : undefined,
    maintenance_state: typeof maintenanceState === 'string' ? maintenanceState : undefined,
  };
}

export interface UseHealthCheckReturn {
  healthStatus: SystemHealthStatus | null;
  healthStale: boolean;
  healthError: string | null;
  isCheckingHealth: boolean;
  checkHealth: () => Promise<boolean>;
  refreshHealth: () => Promise<void>;
  toggleMonitoring: () => Promise<void>;
}

export const useHealthCheck = (): UseHealthCheckReturn => {
  const [healthStatus, setHealthStatus] = useState<SystemHealthStatus | null>(null);
  const [freshnessClock, setFreshnessClock] = useState(() => Date.now());
  const [healthError, setHealthError] = useState<string | null>(null);
  const [isCheckingHealth, setIsCheckingHealth] = useState(true);
  const pendingChecks = useRef(0);
  const latestCheck = useRef(0);
  const healthRequest = useRef<AbortController | null>(null);
  const maintenanceRequest = useRef<AbortController | null>(null);
  const mountedRef = useMountedRef();

  const healthObservedAt = healthObservationTimeMs(healthStatus?.timestamp);
  const healthStale = Boolean(healthStatus && !isHealthObservationCurrent(healthObservedAt, Math.max(freshnessClock, Date.now())));

  useEffect(() => {
    if (!healthStatus || healthObservedAt === null) return;
    const delay = healthObservedAt + HEALTH_FRESHNESS_MS - Date.now() + 1;
    if (delay <= 0) {
      setFreshnessClock(Date.now());
      return;
    }
    const timeout = window.setTimeout(() => { setFreshnessClock(Date.now()); }, delay);
    return () => { window.clearTimeout(timeout); };
  }, [healthObservedAt, healthStatus]);

  useEffect(() => () => {
    healthRequest.current?.abort();
    maintenanceRequest.current?.abort();
    healthRequest.current = null;
    maintenanceRequest.current = null;
  }, [mountedRef]);

  const checkHealth = useCallback(async (): Promise<boolean> => {
    const checkId = ++latestCheck.current;
    healthRequest.current?.abort();
    const controller = new AbortController();
    healthRequest.current = controller;
    pendingChecks.current += 1;
    setIsCheckingHealth(true);
    try {
      setHealthError(null);
      const result = await requestWithDeadline(controller, signal => apiFetch('/health', parseSystemHealthStatus, {
        headers: { 'Accept': 'application/json' },
        signal,
      }));
      if (result.kind === 'aborted') return false;
      if (result.kind === 'timeout') throw new Error(requestTimeoutError().detail?.message ?? 'Health check timed out.');
      const data = result.value;
      if (!mountedRef.current || checkId !== latestCheck.current) return false;
      setHealthStatus(data);
      const receivedAt = Date.now();
      setFreshnessClock(receivedAt);
      return true;
    } catch (err) {
      if (!mountedRef.current || checkId !== latestCheck.current) return false;
      const msg = err instanceof Error ? err.message : 'Unknown error';
      // Keep the last observation for context. The separate error state makes
      // the failed refresh explicit; freshness still expires from its source
      // timestamp, so retained data cannot keep a stale host looking healthy.
      setHealthError(msg);
      return false;
    } finally {
      pendingChecks.current -= 1;
      if (healthRequest.current === controller) healthRequest.current = null;
      if (mountedRef.current) setIsCheckingHealth(pendingChecks.current > 0);
    }
  }, [mountedRef]);

  const refreshHealth = useCallback(async () => {
    await checkHealth();
  }, [checkHealth]);

  const toggleMonitoring = useCallback(async () => {
    if (!healthStatus || !isHealthObservationCurrent(healthObservationTimeMs(healthStatus.timestamp))) {
      await checkHealth();
      return;
    }

    const isCurrentlyActive = healthStatus.processor_active ?? (healthStatus.maintenance_state === 'active');
    const nextState = isCurrentlyActive ? 'inactive' : 'active';
    maintenanceRequest.current?.abort();
    const controller = new AbortController();
    maintenanceRequest.current = controller;

    try {
      const { parseSetMaintenanceStateResponse } = await import('../../../shared/api/proto-contracts/settings');
      const result = await requestWithDeadline(controller, signal => protoFetch('/maintenance/state', parseSetMaintenanceStateResponse, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ maintenanceState: nextState }),
        signal,
      }));
      if (result.kind === 'aborted') return;
      if (result.kind === 'timeout') throw new Error('State change timed out; checking the current status.');
      const data = result.value;

      if (!mountedRef.current) return;
      if (!data.success) {
        throw new Error(data.error ?? 'Failed to update status');
      }

      setHealthStatus(prev => prev ? {
        ...prev,
        processor_active: nextState === 'active',
        maintenance_state: nextState
      } : {
        processor_active: nextState === 'active',
        maintenance_state: nextState
      });

      // Refresh from server to confirm
      setTimeout(() => { void checkHealth(); }, 500);
    } catch (err) {
      if (!mountedRef.current) return;
      console.error('Failed to toggle system status:', err);
      setHealthError(err instanceof Error ? err.message : 'Failed to update status');
      void checkHealth();
    } finally {
      if (maintenanceRequest.current === controller) maintenanceRequest.current = null;
    }
  }, [checkHealth, healthStatus, mountedRef]);

  return {
    healthStatus: healthStale ? null : healthStatus,
    healthStale,
    healthError,
    isCheckingHealth,
    checkHealth,
    refreshHealth,
    toggleMonitoring
  };
};
