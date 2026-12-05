import { createClient } from "@connectrpc/connect";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { CaptureService, type StageMealImportRequestSchema } from "@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb";
import { transport } from "./client";

const client = createClient(CaptureService, transport);

export const getCaptureCapabilities = (workspaceId: string, signal?: AbortSignal) =>
  client.getCaptureCapabilities({ workspaceId }, { signal });

export const searchFoods = (workspaceId: string, query: string, signal?: AbortSignal) =>
  client.searchFoods({ workspaceId, query }, { signal });

export const reviewFood = (workspaceId: string, sourceId: string, signal?: AbortSignal) =>
  client.reviewFood({ workspaceId, sourceId }, { signal });

export const saveFood = (workspaceId: string, reviewId: string) =>
  client.saveFood({ workspaceId, reviewId });

export const extractMeal = (workspaceId: string, sourceText: string, signal?: AbortSignal) =>
  client.extractMeal({ workspaceId, sourceText }, { signal });

export type MealImportSource = Exclude<MessageInitShape<typeof StageMealImportRequestSchema>["source"], { case: undefined } | undefined>;

export const stageMealImport = (workspaceId: string, source: MealImportSource, signal?: AbortSignal) =>
  client.stageMealImport({ workspaceId, source }, { signal });

export const getMealImport = (workspaceId: string, id: string, signal?: AbortSignal) =>
  client.getMealImport({ workspaceId, id }, { signal });

export const runMealImport = (workspaceId: string, id: string, expectedAttempts: number, signal?: AbortSignal) =>
  client.runMealImport({ workspaceId, id, expectedAttempts }, { signal });

export const cancelMealImport = (workspaceId: string, id: string, expectedAttempts: number, signal?: AbortSignal) =>
  client.cancelMealImport({ workspaceId, id, expectedAttempts }, { signal });
