import type { MessageShape } from '@bufbuild/protobuf';
import { DetailedMetricsSchema, DiskDetailResponseSchema, ProcessMonitorDataSchema, InfrastructureMonitorDataSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { parseProtoMessage } from './json';

export { DetailedMetricsSchema, DiskDetailResponseSchema, ProcessMonitorDataSchema, InfrastructureMonitorDataSchema };

export const parseDetailedMetrics = (data: unknown): MessageShape<typeof DetailedMetricsSchema> => parseProtoMessage(DetailedMetricsSchema, data);
export const parseProcessMonitorData = (data: unknown): MessageShape<typeof ProcessMonitorDataSchema> => parseProtoMessage(ProcessMonitorDataSchema, data);
export const parseInfrastructureMonitorData = (data: unknown): MessageShape<typeof InfrastructureMonitorDataSchema> => parseProtoMessage(InfrastructureMonitorDataSchema, data);
export const parseDiskDetailResponse = (data: unknown): MessageShape<typeof DiskDetailResponseSchema> => parseProtoMessage(DiskDetailResponseSchema, data);
