import { createClient } from "@connectrpc/connect";
import { NutritionService } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { freshTransport } from "./client";

const client = createClient(NutritionService, freshTransport);

export async function listActivities(workspaceId: string, date: string) {
  return (await client.listActivities({ workspaceId, date })).activities;
}

export async function recordActivity(input: {
  workspaceId: string;
  id: string;
  date: string;
  description: string;
  energyKcal?: string;
}) {
  const { activity } = await client.recordActivity(input);
  if (!activity) throw new Error("Missing activity receipt");
  return activity;
}

export async function deleteActivity(workspaceId: string, id: string) {
  const { activity } = await client.deleteActivity({ workspaceId, id });
  if (!activity) throw new Error("Missing activity receipt");
  return activity;
}
