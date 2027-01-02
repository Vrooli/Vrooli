import { createClient } from "@connectrpc/connect";
import { FastingService } from "@vrooli/proto-types/nutrition-planner/v1/fasting/fasting_pb";
import { transport } from "./client";

const client = createClient(FastingService, transport);

export type FastSchedule = Awaited<ReturnType<typeof listFastSchedules>>["schedules"][number];

export function listFastSchedules(workspaceId: string) {
  return client.listSchedules({ workspaceId });
}

export function listFastOccurrences(workspaceId: string, fromDate: string, toDate: string) {
  return client.listOccurrences({ workspaceId, fromDate, toDate });
}

export function createFastSchedule(input: {
  workspaceId: string;
  startDate: string;
  startTime: string;
  timezone: string;
  durationMinutes: number;
  weekdays: number[];
  endDate?: string;
  idempotencyKey: string;
}) {
  return client.createSchedule(input);
}

export function updateFastSchedule(input: {
  workspaceId: string;
  id: string;
  expectedRevision: bigint;
  startDate: string;
  startTime: string;
  timezone: string;
  durationMinutes: number;
  weekdays: number[];
  endDate?: string;
  active: boolean;
}) {
  return client.updateSchedule(input);
}
