import { create, fromBinary, toBinary, type MessageShape } from '@bufbuild/protobuf';
import { MetricsResponseSchema, MetricsTimelineResponseSchema, MetricValueSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { ProcessTimelineResponseSchema, GetMetricsTimelineRequestSchema, GetMetricsTimelineResponseSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { parseProtoMessage } from './json';

export { MetricsResponseSchema, MetricsTimelineResponseSchema, MetricValueSchema };

export const parseMetricsResponse = (data: unknown): MessageShape<typeof MetricsResponseSchema> => parseProtoMessage(MetricsResponseSchema, data);
export const parseMetricsTimelineResponse = Object.assign(
  (data: unknown): MessageShape<typeof MetricsTimelineResponseSchema> => parseProtoMessage(MetricsTimelineResponseSchema, data),
  {
    binary: {
      encode(body: Record<string, unknown>) {
        return toBinary(GetMetricsTimelineRequestSchema, create(GetMetricsTimelineRequestSchema, body));
      },
      decode(bytes: Uint8Array) {
        const { timeline } = fromBinary(GetMetricsTimelineResponseSchema, bytes);
        if (!timeline) throw new Error('Missing metrics timeline');
        return timeline;
      },
    },
  },
);

export const parseProcessTimeline = (data: unknown) => parseProtoMessage(ProcessTimelineResponseSchema, data);
