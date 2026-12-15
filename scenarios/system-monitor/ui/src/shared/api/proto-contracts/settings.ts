import { create, toJsonString, type MessageShape } from '@bufbuild/protobuf';
import { SystemSettingsSchema, GetSettingsResponseSchema, UpdateSettingsResponseSchema, ResetSettingsResponseSchema, GetMaintenanceStateResponseSchema, SetMaintenanceStateResponseSchema } from '@vrooli/proto-types/system-monitor/v1/settings/settings_pb';
import { parseProtoMessage } from './json';

export { SystemSettingsSchema, GetSettingsResponseSchema, UpdateSettingsResponseSchema, ResetSettingsResponseSchema, GetMaintenanceStateResponseSchema, SetMaintenanceStateResponseSchema, create, toJsonString };
export const parseSystemSettings = (data: unknown): MessageShape<typeof SystemSettingsSchema> => parseProtoMessage(SystemSettingsSchema, data);
export const parseGetSettingsResponse = (data: unknown): MessageShape<typeof GetSettingsResponseSchema> => parseProtoMessage(GetSettingsResponseSchema, data);
export const parseUpdateSettingsResponse = (data: unknown): MessageShape<typeof UpdateSettingsResponseSchema> => parseProtoMessage(UpdateSettingsResponseSchema, data);
export const parseResetSettingsResponse = (data: unknown): MessageShape<typeof ResetSettingsResponseSchema> => parseProtoMessage(ResetSettingsResponseSchema, data);
export const parseGetMaintenanceStateResponse = (data: unknown): MessageShape<typeof GetMaintenanceStateResponseSchema> => parseProtoMessage(GetMaintenanceStateResponseSchema, data);
export const parseSetMaintenanceStateResponse = (data: unknown): MessageShape<typeof SetMaintenanceStateResponseSchema> => parseProtoMessage(SetMaintenanceStateResponseSchema, data);
