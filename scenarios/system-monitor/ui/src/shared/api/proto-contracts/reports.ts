import type { MessageShape } from '@bufbuild/protobuf';
import { EnhancedSystemReportSchema, ListReportsResponseSchema, GenerateReportResponseSchema, GetReportResponseSchema } from '@vrooli/proto-types/system-monitor/v1/reports/reports_pb';
import { parseProtoMessage } from './json';

export { EnhancedSystemReportSchema, ListReportsResponseSchema, GenerateReportResponseSchema, GetReportResponseSchema };
export const parseEnhancedSystemReport = (data: unknown): MessageShape<typeof EnhancedSystemReportSchema> => parseProtoMessage(EnhancedSystemReportSchema, data);
export const parseListReportsResponse = (data: unknown): MessageShape<typeof ListReportsResponseSchema> => parseProtoMessage(ListReportsResponseSchema, data);
export const parseGenerateReportResponse = (data: unknown): MessageShape<typeof GenerateReportResponseSchema> => parseProtoMessage(GenerateReportResponseSchema, data);
export const parseGetReportResponse = (data: unknown): MessageShape<typeof GetReportResponseSchema> => parseProtoMessage(GetReportResponseSchema, data);
