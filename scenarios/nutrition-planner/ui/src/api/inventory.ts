import { createClient } from "@connectrpc/connect";
import { InventoryService, type PreparationCost } from "@vrooli/proto-types/nutrition-planner/v1/inventory/inventory_pb";
import { freshTransport, transport, type ReadOptions } from "./client";
import { decodePreparedGroup, type PreparedCoverageGroup } from "./planning";

const client = createClient(InventoryService, transport);
const freshClient = createClient(InventoryService, freshTransport);

export type InventoryAmountMode = "exact" | "estimated" | "qualitative" | "out" | "unknown";
export type InventoryEvent = { id: string; lotId: string; workspaceId: string; kind: string; itemId: string; batchId: string; amount: string; amountMode: InventoryAmountMode; expression: string; storage: string; bestBeforeDate: string; useSoon: boolean; unit: string; recipeId: string; createdAt: string };
export type InventoryBatch = {
  id: string; recipeId: string; recipeRevision: bigint; yieldAmount: string; availableAmount: string; unit: string;
  preparationCost?: PreparationCost; costPerServing?: PreparationCost;
};
export type { PreparationCost };

function isInventoryAmountMode(value: string): value is InventoryAmountMode {
  return value === "exact" || value === "estimated" || value === "qualitative" || value === "out" || value === "unknown";
}

function mapEvent(event: { id: string; lotId?: string; workspaceId: string; kind: string; itemId: string; batchId: string; amount: string; amountMode?: string; expression?: string; storage?: string; bestBeforeDate?: string; useSoon?: boolean; unit: string; recipeId: string; createdAt: string }): InventoryEvent {
  const amountMode = event.amountMode || "exact";
  if (!isInventoryAmountMode(amountMode)) throw new Error("The API returned an unsupported inventory amount mode.");
  return { id: event.id, lotId: event.lotId || event.id, workspaceId: event.workspaceId, kind: event.kind, itemId: event.itemId, batchId: event.batchId, amount: event.amount, amountMode, expression: event.expression || "", storage: event.storage || "", bestBeforeDate: event.bestBeforeDate || "", useSoon: event.useSoon ?? false, unit: event.unit, recipeId: event.recipeId, createdAt: event.createdAt };
}

export async function listInventoryEvents(workspaceId: string, options?: ReadOptions): Promise<InventoryEvent[]> {
  const response = await (options?.fresh ? freshClient : client).listEvents({ workspaceId });
  return response.events.map(mapEvent);
}

export async function listInventoryBatches(workspaceId: string, options?: ReadOptions): Promise<InventoryBatch[]> {
  const response = await (options?.fresh ? freshClient : client).listBatches({ workspaceId });
  return response.batches;
}

export async function correctInventoryBatchYield(input: { workspaceId: string; eventId: string; batchId: string; yieldAmount: string; unit: string }): Promise<InventoryBatch> {
  const response = await client.correctBatchYield(input);
  if (!response.batch) throw new Error("The API returned no corrected batch.");
  return response.batch;
}

export async function recordInventoryEvent(input: { workspaceId: string; id: string; lotId?: string; kind: string; itemId: string; amount: string; amountMode?: InventoryAmountMode; expression?: string; storage?: string; bestBeforeDate?: string; useSoon?: boolean; unit: string; stockDraftBase?: { latestEventId: string; matchingEventIds: string[] } }): Promise<InventoryEvent> {
  const response = await client.recordEvent({ ...input, lotId: input.lotId ?? input.id, amountMode: input.amountMode ?? "exact", expression: input.expression ?? "", storage: input.storage ?? "pantry", bestBeforeDate: input.bestBeforeDate ?? "", useSoon: input.useSoon ?? false, batchId: "", recipeId: "", createdAt: new Date().toISOString() });
  if (!response.event) throw new Error("The API returned no inventory event.");
  return mapEvent(response.event);
}

export type BatchPreparationInput = {
  workspaceId: string;
  eventId: string;
  batchId: string;
  recipeId: string;
  recipeRevision: bigint;
  yieldAmount: string;
  unit: string;
  requirements: { itemId: string; amount: string; unit: string }[];
  unmeasuredRawCount?: number;
};

export type BatchStockChange = { itemId: string; unit: string; beforeAmount: string; afterAmount: string; usedAmount: string };
export type BatchPreparationPreview = {
  reviewToken: string;
  stockChanges: BatchStockChange[];
  coverage?: PreparedCoverageGroup;
  alreadyRecorded: boolean;
  preparationCost?: PreparationCost;
};

export async function previewBatchPreparation(input: BatchPreparationInput, signal?: AbortSignal): Promise<BatchPreparationPreview> {
  const result = await freshClient.previewBatchPreparation(input, { signal });
  return {
    reviewToken: result.reviewToken,
    stockChanges: result.stockChanges,
    coverage: result.coverage && decodePreparedGroup(result.coverage),
    alreadyRecorded: result.alreadyRecorded,
    preparationCost: result.preparationCost,
  };
}

export async function prepareInventoryBatch(input: BatchPreparationInput & { reviewToken?: string }): Promise<InventoryBatch> {
  const response = await client.prepareBatch(input);
  if (!response.batch) throw new Error("The API returned no prepared batch.");
  return response.batch;
}

export async function consumeInventoryBatchPortion(input: { workspaceId: string; eventId: string; batchId: string; amount: string; unit: string; recipeId?: string }): Promise<InventoryBatch> {
  const response = await client.consumeBatchPortion({ ...input, recipeId: input.recipeId ?? "" });
  if (!response.batch) throw new Error("The API returned no batch state.");
  return response.batch;
}

export async function undoInventoryBatchPortion(input: { workspaceId: string; eventId: string; batchId: string; amount: string; unit: string; recipeId?: string }): Promise<InventoryBatch> {
  const response = await client.undoBatchPortion({ ...input, recipeId: input.recipeId ?? "" });
  if (!response.batch) throw new Error("The API returned no batch state.");
  return response.batch;
}
