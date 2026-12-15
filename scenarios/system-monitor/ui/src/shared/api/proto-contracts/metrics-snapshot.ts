import type { MessageShape } from '@bufbuild/protobuf';
import { MetricsResponseSchema, MetricsTimelineResponseSchema, MetricValueSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { parseProtoMessage } from './json';

export { MetricsResponseSchema, MetricsTimelineResponseSchema, MetricValueSchema };

export const parseMetricsResponse = (data: unknown): MessageShape<typeof MetricsResponseSchema> => parseProtoMessage(MetricsResponseSchema, data);
export const parseMetricsTimelineResponse = (data: unknown): MessageShape<typeof MetricsTimelineResponseSchema> => parseProtoMessage(MetricsTimelineResponseSchema, data);
