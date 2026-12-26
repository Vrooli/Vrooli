import { create } from '@bufbuild/protobuf';
import {
  AdmissionUsageSchema,
  CapacityClaimSchema,
  CapacityConsumerSchema,
  CapacityFootprintSchema,
  DeferredJobSchema,
  FinishedJobSchema,
  GetCapacityConsumersResponseSchema,
  GetCapacityQueueResponseSchema,
  GetCapacityUsageResponseSchema,
  PoolUsageSchema,
} from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import type { MessageInitShape } from '@bufbuild/protobuf';

export const GiB = 1024n * 1024n * 1024n;

/** Engine weekday order: Sunday is 0. */
export type WeekGrid = number[][];

/** A week with no history: every hour -1, as the engine marks it. */
export function emptyWeek(): WeekGrid {
  return Array.from({ length: 7 }, () => Array.from({ length: 24 }, () => -1));
}

/** A copy of the week with [weekday, hour, percent] cells set. */
export function withHours(grid: WeekGrid, cells: Array<[weekday: number, hour: number, pct: number]>): WeekGrid {
  return grid.map((hours, weekday) => hours.map((pct, hour) => cells.find(([d, h]) => d === weekday && h === hour)?.[2] ?? pct));
}

export function weekFrom(grid: WeekGrid) {
  return grid.map((firmPct, weekday) => ({ weekday, firmPct }));
}

/** 24 forecast hours starting at the hour of `start`; unknown unless given. */
export function aheadFrom(start: Date, known: Record<number, { firm: bigint; room: bigint }> = {}) {
  const base = new Date(start);
  base.setMinutes(0, 0, 0);
  return Array.from({ length: 24 }, (_, index) => {
    const hour = new Date(base.getTime() + index * 3_600_000).toISOString();
    const entry = known[index];
    return entry ? { hour, known: true, firm: entry.firm, room: entry.room } : { hour, known: false, firm: 0n, room: 0n };
  });
}

export function poolUsage(init: MessageInitShape<typeof PoolUsageSchema> = {}) {
  return create(PoolUsageSchema, { week: weekFrom(emptyWeek()), ...init });
}

export function usageResponse(init: MessageInitShape<typeof GetCapacityUsageResponseSchema> = {}) {
  return create(GetCapacityUsageResponseSchema, { success: true, quietHours: '23:00-07:00', ...init });
}

export function admission(init: MessageInitShape<typeof AdmissionUsageSchema> = {}) {
  return create(AdmissionUsageSchema, { pool: 'ram', tier: 'batch', ...init });
}

export function deferredJob(init: MessageInitShape<typeof DeferredJobSchema> = {}) {
  return create(DeferredJobSchema, { id: 'deferred-1', owner: 'model-forge', kind: 'command', tier: 'batch', state: 'deferred', maxAttempts: 3, ...init });
}

export function finishedJob(init: MessageInitShape<typeof FinishedJobSchema> = {}) {
  return create(FinishedJobSchema, { id: 'deferred-done', owner: 'model-forge', state: 'completed', attempts: 1, ...init });
}

export function queueResponse(init: MessageInitShape<typeof GetCapacityQueueResponseSchema> = {}) {
  return create(GetCapacityQueueResponseSchema, { success: true, ...init });
}

export function claim(init: MessageInitShape<typeof CapacityClaimSchema> = {}) {
  return create(CapacityClaimSchema, { claimId: 'claim-1', ownerKind: 'resource', ownerId: 'ollama', resourceKind: 'vram', gpuIndex: 0, status: 'granted', priorityTier: 'service', activityState: 'active', ...init });
}

export function footprint(init: MessageInitShape<typeof CapacityFootprintSchema> = {}) {
  return create(CapacityFootprintSchema, { resource: 'ollama', rung: 'preferred', gpuIndex: 0, peakBytes: 7n * GiB, samples: 400n, source: 'measured', ...init });
}

/** A unit with nothing unread: 1 GiB of memory, a quarter core, 12 tasks and no claim. */
export function consumer(init: MessageInitShape<typeof CapacityConsumerSchema> = {}) {
  return create(CapacityConsumerSchema, {
    scope: '/system.slice/vrooli-scenario-example.service', kind: 'scenario', name: 'example',
    tasks: 12n, memoryBytes: GiB, cacheBytes: 256n * 1024n * 1024n, swapBytes: 0n, cpuMillis: 250n, ...init,
  });
}

export function consumersResponse(init: MessageInitShape<typeof GetCapacityConsumersResponseSchema> = {}) {
  return create(GetCapacityConsumersResponseSchema, { success: true, windowSeconds: 1.01, sort: 'memory', ...init });
}
