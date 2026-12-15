import type { MessageShape } from '@bufbuild/protobuf';
import { CheckJobFitResponseSchema, GetCapacityOverviewResponseSchema, ListCapacityClaimsResponseSchema, ReconcileCapacityResponseSchema, GetCapacityUsageResponseSchema, GetCapacityQueueResponseSchema, GetCapacityFootprintsResponseSchema, GetCapacityConsumersResponseSchema, GetCapacityPolicyResponseSchema, SetCapacityPolicyResponseSchema } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { parseProtoMessage } from './json';

export { CheckJobFitResponseSchema, GetCapacityOverviewResponseSchema, ListCapacityClaimsResponseSchema, ReconcileCapacityResponseSchema, GetCapacityUsageResponseSchema, GetCapacityQueueResponseSchema, GetCapacityFootprintsResponseSchema, GetCapacityConsumersResponseSchema, GetCapacityPolicyResponseSchema, SetCapacityPolicyResponseSchema };
export const parseGetCapacityOverviewResponse = (data: unknown): MessageShape<typeof GetCapacityOverviewResponseSchema> => parseProtoMessage(GetCapacityOverviewResponseSchema, data);
export const parseListCapacityClaimsResponse = (data: unknown): MessageShape<typeof ListCapacityClaimsResponseSchema> => parseProtoMessage(ListCapacityClaimsResponseSchema, data);
export const parseReconcileCapacityResponse = (data: unknown): MessageShape<typeof ReconcileCapacityResponseSchema> => parseProtoMessage(ReconcileCapacityResponseSchema, data);
export const parseGetCapacityUsageResponse = (data: unknown): MessageShape<typeof GetCapacityUsageResponseSchema> => parseProtoMessage(GetCapacityUsageResponseSchema, data);
export const parseGetCapacityQueueResponse = (data: unknown): MessageShape<typeof GetCapacityQueueResponseSchema> => parseProtoMessage(GetCapacityQueueResponseSchema, data);
export const parseGetCapacityFootprintsResponse = (data: unknown): MessageShape<typeof GetCapacityFootprintsResponseSchema> => parseProtoMessage(GetCapacityFootprintsResponseSchema, data);
export const parseGetCapacityConsumersResponse = (data: unknown): MessageShape<typeof GetCapacityConsumersResponseSchema> => parseProtoMessage(GetCapacityConsumersResponseSchema, data);
export const parseGetCapacityPolicyResponse = (data: unknown): MessageShape<typeof GetCapacityPolicyResponseSchema> => parseProtoMessage(GetCapacityPolicyResponseSchema, data);
export const parseSetCapacityPolicyResponse = (data: unknown): MessageShape<typeof SetCapacityPolicyResponseSchema> => parseProtoMessage(SetCapacityPolicyResponseSchema, data);
export const parseCheckJobFitResponse = (data: unknown) => parseProtoMessage(CheckJobFitResponseSchema, data);
