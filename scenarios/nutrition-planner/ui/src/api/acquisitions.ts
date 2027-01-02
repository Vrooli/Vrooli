import { createClient } from "@connectrpc/connect";
import { PlanningService, type ShoppingAcquisition } from "@vrooli/proto-types/nutrition-planner/v1/planning/planning_pb";
import { transport } from "./client";

const client = createClient(PlanningService, transport);

export type RecordedAcquisition = ShoppingAcquisition & { receipt: NonNullable<ShoppingAcquisition["receipt"]> };

export async function listShoppingAcquisitions(workspaceId: string, beforeReviewId = "", signal?: AbortSignal) {
  const response = await client.listShoppingAcquisitions({ workspaceId, beforeReviewId }, { signal });
  return {
    acquisitions: response.acquisitions.filter((entry): entry is RecordedAcquisition => Boolean(entry.receipt)),
    nextBeforeReviewId: response.nextBeforeReviewId,
  };
}
