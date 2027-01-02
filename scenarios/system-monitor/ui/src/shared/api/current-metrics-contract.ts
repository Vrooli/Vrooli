import { type MessageShape } from '@bufbuild/protobuf';
import { GraphSchema } from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';
import { parseProtoMessage } from './proto-contracts/json';
import { parseMetricsResponse } from './proto-contracts/metrics-snapshot';

export { parseMetricsResponse };

export function parseDeviceGraph(data: unknown): MessageShape<typeof GraphSchema> {
  return parseProtoMessage(GraphSchema, data);
}
