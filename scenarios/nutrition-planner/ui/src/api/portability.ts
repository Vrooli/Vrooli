import { createClient } from "@connectrpc/connect";
import { PortabilityService, type LegacyPrototypeReview } from "@vrooli/proto-types/nutrition-planner/v1/portability/portability_pb";
import { transport } from "./client";

const client = createClient(PortabilityService, transport);

export async function getRestoreCheckpoint(input: { workspaceId: string; checkpointId: string }): Promise<{ checkpointId: string; createdAt: string; restoreRevision: bigint; recipeCount: number; planIncluded: boolean; omissions: string[]; workspaceRevision: bigint; snapshotToken: string }> {
  const response = await client.getRestoreCheckpoint(input);
  return { checkpointId: response.checkpointId, createdAt: response.createdAt, restoreRevision: response.restoreRevision, recipeCount: response.recipeCount, planIncluded: response.planIncluded, omissions: response.omissions, workspaceRevision: response.workspaceRevision, snapshotToken: response.snapshotToken };
}

export async function recoverRestoreCheckpoint(input: { workspaceId: string; checkpointId: string; expectedWorkspaceRevision: bigint; idempotencyKey: string; expectedSnapshotToken: string }): Promise<{ workspaceRevision: bigint; recipesRestored: number; planRestored: boolean; recoveryCheckpointId: string; omissions: string[] }> {
  const response = await client.recoverRestoreCheckpoint(input);
  return { workspaceRevision: response.workspaceRevision, recipesRestored: response.recipesRestored, planRestored: response.planRestored, recoveryCheckpointId: response.recoveryCheckpointId, omissions: response.omissions };
}

export async function exportGroceriesCSV(input: { workspaceId: string; expectedRevision: bigint }): Promise<{ filename: string; content: string; revision: bigint }> {
  const response = await client.exportGroceriesCSV(input);
  return { filename: response.filename, content: response.contentCsv, revision: response.revision };
}

export async function exportRecipePDF(input: { workspaceId: string; recipeId: string; recipeRevision?: bigint; methodId?: string; displayYield?: string; pageSize?: string }): Promise<{ filename: string; content: Uint8Array }> {
  const response = await client.exportRecipePDF(input);
  return { filename: response.filename, content: response.content };
}

export async function exportWeeklyPDF(input: { workspaceId: string; expectedRevision: bigint; pageSize?: string; fromDate?: string; toDate?: string }): Promise<{ filename: string; content: Uint8Array; revision: bigint }> {
  const response = await client.exportWeeklyPDF(input);
  return { filename: response.filename, content: response.content, revision: response.revision };
}

export async function exportWorkspace(workspaceId: string): Promise<{ filename: string; content: string; omissions: string[] }> {
  const response = await client.exportWorkspace({ workspaceId });
  return { filename: "daily-workspace.json", content: response.contentJson, omissions: response.omissions };
}

export async function exportRecipes(workspaceId: string): Promise<{ filename: string; content: string; omissions: string[] }> {
  const response = await client.exportRecipes({ workspaceId });
  return { filename: "daily-recipes.json", content: response.contentJson, omissions: response.omissions };
}

export async function previewWorkspaceImport(input: { workspaceId: string; contentJson: string }): Promise<{ valid: boolean; format: string; schemaVersion: number; recordCount: number; recordKinds: string[]; omissions: string[]; errors: string[]; currentCounts: Record<string, number>; workspaceRevision: bigint; snapshotToken: string }> {
  const response = await client.previewWorkspaceImport(input);
  return { valid: response.valid, format: response.format, schemaVersion: response.schemaVersion, recordCount: response.recordCount, recordKinds: response.recordKinds, omissions: response.omissions, errors: response.errors, currentCounts: response.currentCounts, workspaceRevision: response.workspaceRevision, snapshotToken: response.snapshotToken };
}

export async function applyWorkspaceImport(input: { workspaceId: string; expectedWorkspaceRevision: bigint; contentJson: string; idempotencyKey: string; expectedSnapshotToken: string }): Promise<{ workspaceRevision: bigint; recipesApplied: number; checkpointId: string }> {
  const response = await client.applyWorkspaceImport(input);
  return { workspaceRevision: response.workspaceRevision, recipesApplied: response.recipesApplied, checkpointId: response.checkpointId };
}

export async function previewRecipesImport(input: { workspaceId: string; contentJson: string; legacyPrototype?: boolean }): Promise<{ valid: boolean; format: string; schemaVersion: number; recipeCount: number; duplicateCount: number; conflictCount: number; errors: string[]; legacyReview?: LegacyPrototypeReview }> {
  const response = await client.previewRecipesImport(input);
  return { valid: response.valid, format: response.format, schemaVersion: response.schemaVersion, recipeCount: response.recipeCount, duplicateCount: response.duplicateCount, conflictCount: response.conflictCount, errors: response.errors, legacyReview: response.legacyReview };
}

export async function applyRecipesImport(input: { workspaceId: string; expectedWorkspaceRevision: bigint; contentJson: string; idempotencyKey: string; conflictPolicy?: string; legacyPrototype?: boolean; legacyReviewFingerprint?: string }): Promise<{ workspaceRevision: bigint; recipesApplied: number; recipesSkipped: number; remappedIds: string[] }> {
  const response = await client.applyRecipesImport(input);
  return { workspaceRevision: response.workspaceRevision, recipesApplied: response.recipesApplied, recipesSkipped: response.recipesSkipped, remappedIds: response.remappedIds };
}

export type { LegacyPrototypeReview };
