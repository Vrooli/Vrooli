import type { MessageShape } from '@bufbuild/protobuf';
import { InvestigationSchema, CooldownStatusSchema, TriggerInvestigationResponseSchema, GetCooldownStatusResponseSchema, ListInvestigationsResponseSchema, StopAgentResponseSchema } from '@vrooli/proto-types/system-monitor/v1/investigations/investigations_pb';
import { parseProtoMessage } from './json';

export { InvestigationSchema, CooldownStatusSchema, TriggerInvestigationResponseSchema, GetCooldownStatusResponseSchema, ListInvestigationsResponseSchema, StopAgentResponseSchema };
export const parseInvestigation = (data: unknown): MessageShape<typeof InvestigationSchema> => parseProtoMessage(InvestigationSchema, data);
export function parseInvestigations(data: unknown): MessageShape<typeof InvestigationSchema>[] {
  if (!Array.isArray(data)) return [];
  return data.map((item: unknown, index: number) => parseProtoMessage(InvestigationSchema, item, `$[${index}]`));
}
export const parseCooldownStatus = (data: unknown): MessageShape<typeof CooldownStatusSchema> => parseProtoMessage(CooldownStatusSchema, data);
export const parseTriggerInvestigationResponse = (data: unknown): MessageShape<typeof TriggerInvestigationResponseSchema> => parseProtoMessage(TriggerInvestigationResponseSchema, data);
export const parseGetCooldownStatusResponse = (data: unknown): MessageShape<typeof GetCooldownStatusResponseSchema> => parseProtoMessage(GetCooldownStatusResponseSchema, data);
export const parseListInvestigationsResponse = (data: unknown): MessageShape<typeof ListInvestigationsResponseSchema> => parseProtoMessage(ListInvestigationsResponseSchema, data);
export const parseStopAgentResponse = (data: unknown): MessageShape<typeof StopAgentResponseSchema> => parseProtoMessage(StopAgentResponseSchema, data);
