import type { MessageShape } from '@bufbuild/protobuf';
import { ListScriptsResponseSchema, GetScriptResponseSchema, ExecuteScriptResponseSchema, InvestigationScriptSchema, ScriptExecutionSchema, ListRunsResponseSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { parseProtoMessage } from './json';

export { ListScriptsResponseSchema, GetScriptResponseSchema, ExecuteScriptResponseSchema, InvestigationScriptSchema, ScriptExecutionSchema, ListRunsResponseSchema };
export const parseInvestigationScript = (data: unknown): MessageShape<typeof InvestigationScriptSchema> => parseProtoMessage(InvestigationScriptSchema, data);
export const parseScriptExecution = (data: unknown): MessageShape<typeof ScriptExecutionSchema> => parseProtoMessage(ScriptExecutionSchema, data);
export const parseListScriptsResponse = (data: unknown): MessageShape<typeof ListScriptsResponseSchema> => parseProtoMessage(ListScriptsResponseSchema, data);
export const parseGetScriptResponse = (data: unknown): MessageShape<typeof GetScriptResponseSchema> => parseProtoMessage(GetScriptResponseSchema, data);
export const parseExecuteScriptResponse = (data: unknown): MessageShape<typeof ExecuteScriptResponseSchema> => parseProtoMessage(ExecuteScriptResponseSchema, data);
export const parseListRunsResponse = (data: unknown): MessageShape<typeof ListRunsResponseSchema> => parseProtoMessage(ListRunsResponseSchema, data);
