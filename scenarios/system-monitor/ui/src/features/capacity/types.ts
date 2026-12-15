import type { MessageShape } from '@bufbuild/protobuf';
import type {
  GetCapacityOverviewResponseSchema,
  ReconcileCapacityResponseSchema,
  GetCapacityUsageResponseSchema,
  GetCapacityQueueResponseSchema,
  GetCapacityConsumersResponseSchema,
} from '../../shared/api/proto-contracts/capacity';
import type {
  CapacityClaimSchema,
  GpuCapacitySchema,
  CapacityFindingSchema,
  PolicyLeverSchema,
  PoolUsageSchema,
  AdmissionUsageSchema,
  DeferredJobSchema,
  FinishedJobSchema,
  CapacityFootprintSchema,
  CapacityConsumerSchema,
} from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';

export type CapacityOverview = MessageShape<typeof GetCapacityOverviewResponseSchema>;
export type CapacityReconciliation = MessageShape<typeof ReconcileCapacityResponseSchema>;
export type CapacityUsage = MessageShape<typeof GetCapacityUsageResponseSchema>;
export type CapacityQueue = MessageShape<typeof GetCapacityQueueResponseSchema>;

export type CapacityConsumers = MessageShape<typeof GetCapacityConsumersResponseSchema>;
export type CapacityConsumer = MessageShape<typeof CapacityConsumerSchema>;

/** How the engine orders units: by memory that cannot be dropped, CPU in use, or threads run. */
export type ConsumerOrder = 'memory' | 'cpu' | 'tasks';

export type CapacityClaim = MessageShape<typeof CapacityClaimSchema>;
export type GpuCapacity = MessageShape<typeof GpuCapacitySchema>;
export type CapacityFinding = MessageShape<typeof CapacityFindingSchema>;
export type PolicyLever = MessageShape<typeof PolicyLeverSchema>;
export type PoolUsage = MessageShape<typeof PoolUsageSchema>;
export type AdmissionUsage = MessageShape<typeof AdmissionUsageSchema>;
export type DeferredJob = MessageShape<typeof DeferredJobSchema>;
export type FinishedJob = MessageShape<typeof FinishedJobSchema>;
export type CapacityFootprint = MessageShape<typeof CapacityFootprintSchema>;
