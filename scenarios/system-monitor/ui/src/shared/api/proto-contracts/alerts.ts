import type { MessageShape } from '@bufbuild/protobuf';
import { AcknowledgeAlertResponseSchema, ListAlertsResponseSchema } from '@vrooli/proto-types/system-monitor/v1/alerts/alerts_pb';
import { parseProtoMessage } from './json';

export { ListAlertsResponseSchema };
export const parseListAlertsResponse = (data: unknown): MessageShape<typeof ListAlertsResponseSchema> => parseProtoMessage(ListAlertsResponseSchema, data);
export const parseAcknowledgment = (data: unknown) => parseProtoMessage(AcknowledgeAlertResponseSchema, data);
