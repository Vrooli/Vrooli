import { protoFetch } from '../../shared/api/apiFetch';
import {
  parseCheckJobFitResponse,
  parseGetCapacityOverviewResponse,
  parseReconcileCapacityResponse,
  parseGetCapacityUsageResponse,
  parseGetCapacityQueueResponse,
  parseGetCapacityFootprintsResponse,
  parseGetCapacityConsumersResponse,
  parseGetCapacityPolicyResponse,
  parseSetCapacityPolicyResponse,
} from '../../shared/api/proto-contracts/capacity';
import type {
  CapacityOverview,
  CapacityReconciliation,
  CapacityUsage,
  CapacityQueue,
  CapacityFootprint,
  CapacityConsumers,
  ConsumerOrder,
  PolicyLever,
} from './types';

/** Units one consumers read returns: enough to name every heavy unit without a page of tiny ones. */
export const CONSUMERS_LIMIT = 40;

/** Fetch the per-GPU contention picture plus the active claim table. */
export async function fetchCapacityOverview(signal?: AbortSignal): Promise<CapacityOverview> {
  return protoFetch('/api/v1/capacity/overview', parseGetCapacityOverviewResponse, { signal });
}

/** Fetch the reconciliation findings (unclaimed-consumer warnings). */
export async function fetchCapacityReconciliation(signal?: AbortSignal): Promise<CapacityReconciliation> {
  return protoFetch('/api/v1/capacity/reconcile', parseReconcileCapacityResponse, { signal });
}

/**
 * Fetch the broker's usage record for every pool: now, by hour of the week,
 * the next 24 hours, and how admission requests were answered. All retained
 * history is read; the week view needs every weekday.
 */
export async function fetchCapacityUsage(signal?: AbortSignal, recent = false): Promise<CapacityUsage> {
  return protoFetch(recent ? '/api/v1/capacity/usage?include_recent=true' : '/api/v1/capacity/usage', parseGetCapacityUsageResponse, { signal });
}

/** Fetch the deferred-work queue: waiting, running and recently finished jobs. */
export async function fetchCapacityQueue(signal?: AbortSignal): Promise<CapacityQueue> {
  return protoFetch('/api/v1/capacity/queue', parseGetCapacityQueueResponse, { signal });
}

/** Fetch the measured footprints sizing reads: the evidence behind each claim's size. */
export async function fetchCapacityFootprints(signal?: AbortSignal): Promise<CapacityFootprint[]> {
  const resp = await protoFetch('/api/v1/capacity/footprints', parseGetCapacityFootprintsResponse, { signal });
  return resp.footprints;
}

/**
 * Fetch who is using the machine now, units in the given order. The engine
 * measures CPU over a short window, so a read takes about a second. At most
 * `CONSUMERS_LIMIT` units come back per ranking. Totals cover them all.
 */
export async function fetchCapacityConsumers(order: ConsumerOrder, signal?: AbortSignal): Promise<CapacityConsumers> {
  const query = new URLSearchParams({ sort: order, limit: String(CONSUMERS_LIMIT), include_rankings: 'true' });
  return protoFetch(`/api/v1/capacity/consumers?${query.toString()}`, parseGetCapacityConsumersResponse, { signal });
}

/** Fetch the tunable policy levers. */
export async function fetchCapacityPolicy(signal?: AbortSignal): Promise<PolicyLever[]> {
  const resp = await protoFetch('/api/v1/capacity/policy', parseGetCapacityPolicyResponse, { signal });
  return resp.levers;
}

/** Persist a single policy lever and return the full updated lever set. */
export async function setCapacityPolicy(key: string, value: string, signal?: AbortSignal): Promise<PolicyLever[]> {
  const resp = await protoFetch('/api/v1/capacity/policy', parseSetCapacityPolicyResponse, {
    method: 'POST',
    body: JSON.stringify({ key, value }),
    signal,
  });
  return resp.levers;
}

export function checkJobFit(
  demand: { durationMinutes?: number; cpuMillis: number; memoryMib: number; gpuIndex?: number; gpuMemoryMib?: number },
  signal: AbortSignal,
) {
  return protoFetch('/api/v1/capacity/check-job-fit', parseCheckJobFitResponse, {
    method: 'POST', body: JSON.stringify(demand), signal,
  });
}

export async function checkRemoteJobFit(
  nodeId: string, binding: string, demand: Parameters<typeof checkJobFit>[0], signal: AbortSignal,
) {
  const result = await protoFetch('/api/v1/capacity/check-remote-job-fit', parseCheckJobFitResponse, {
    method: 'POST', body: JSON.stringify({ nodeId, binding, demand }), signal,
  });
  if (result.nodeId !== nodeId) throw new Error('Machine identity changed');
  return result;
}
