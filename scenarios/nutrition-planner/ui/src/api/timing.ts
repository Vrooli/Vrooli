import { createClient } from "@connectrpc/connect";
import { TimingService } from "@vrooli/proto-types/nutrition-planner/v1/timing/timing_pb";
import type { PlannerBlock, PlannerConnection, ReminderSettings, TimingWindow } from "@vrooli/proto-types/nutrition-planner/v1/timing/timing_pb";
import { freshTransport } from "./client";

export type { PlannerBlock, PlannerConnection, ReminderSettings, TimingWindow };

// Planner state and reminder ownership change outside this app, so every
// read goes to the server.
const client = createClient(TimingService, freshTransport);

export function getMealTiming(workspaceId: string) {
  return client.getMealTiming({ workspaceId });
}

export function listPlannerBlocks(workspaceId: string, fromDate = "", toDate = "") {
  return client.listPlannerBlocks({ workspaceId, fromDate, toDate });
}

export function syncPlannerBlocks(workspaceId: string, fromDate = "", toDate = "") {
  return client.syncPlannerBlocks({ workspaceId, fromDate, toDate });
}

export function getReminderSettings(workspaceId: string) {
  return client.getReminderSettings({ workspaceId });
}

export function updateReminderSettings(input: {
  workspaceId: string;
  categories?: { key: string; enabled: boolean; leadMinutes: number }[];
  timezone?: string;
}) {
  return client.updateReminderSettings({ workspaceId: input.workspaceId, categories: input.categories ?? [], timezone: input.timezone ?? "" });
}

/** The device's IANA zone, which the server uses to read session clocks. */
export function deviceTimezone() {
  return Intl.DateTimeFormat().resolvedOptions().timeZone;
}
