import { createClient } from "@connectrpc/connect";
import { NutritionService, type PlannedTargetDefault } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";
import { freshTransport, transport, type ReadOptions } from "./client";
import { localDateString, localTimeString, nextSevenDates } from "../lib/dates";

const client = createClient(NutritionService, transport);
const freshClient = createClient(NutritionService, freshTransport);
export type NutritionTarget = { id: string; revision: bigint; nutrientId: string; lower: string; upper: string; period: string; scope: string; enforcement: string; provenance: string; effectiveFrom: string; effectiveTo: string; active: boolean };
export type IntakeEvent = { id: string; date: string; recipeId: string; recipeRevision: bigint; nutrientId: string; amount: string; unit: string; reason: string; correctionOf: string; recordedAt: string };
export type NutritionEvaluation = { nutrientId: string; known: string; complete: boolean; unresolved: string[]; status: string; reason: string };

export async function listTargets(workspaceId: string): Promise<NutritionTarget[]> {
  const response = await client.listTargets({ workspaceId });
  return response.targets.map((target) => ({ id: target.id, revision: target.revision, nutrientId: target.nutrientId, lower: target.lower, upper: target.upper, period: target.period, scope: target.scope, enforcement: target.enforcement, provenance: target.provenance, effectiveFrom: target.effectiveFrom, effectiveTo: target.effectiveTo, active: target.active }));
}

export async function ensurePlannedTargets(
  workspaceId: string,
  defaults: Pick<PlannedTargetDefault, "nutrientId" | "lower" | "upper" | "enforcement" | "provenance">[],
) {
  await client.ensurePlannedTargets({ workspaceId, effectiveFrom: `${localDateString()}T00:00:00Z`, defaults });
}

export async function createTarget(input: { workspaceId: string; nutrientId: string; lower: string; upper: string; period: string; scope: string; enforcement: string; provenance: string; effectiveFrom: string }): Promise<NutritionTarget> {
  const response = await client.createTarget(input);
  if (!response.target) throw new Error("The API returned no nutrition target.");
  const target = response.target;
  return { id: target.id, revision: target.revision, nutrientId: target.nutrientId, lower: target.lower, upper: target.upper, period: target.period, scope: target.scope, enforcement: target.enforcement, provenance: target.provenance, effectiveFrom: target.effectiveFrom, effectiveTo: target.effectiveTo, active: target.active };
}

function mapIntake(event: { id: string; date: string; recipeId: string; recipeRevision: bigint; nutrientId: string; amount: string; unit: string; reason: string; correctionOf: string; recordedAt: string }): IntakeEvent {
  return { id: event.id, date: event.date, recipeId: event.recipeId, recipeRevision: event.recipeRevision, nutrientId: event.nutrientId, amount: event.amount, unit: event.unit, reason: event.reason, correctionOf: event.correctionOf, recordedAt: event.recordedAt };
}

export async function listIntakes(workspaceId: string): Promise<IntakeEvent[]> {
  const response = await client.listIntakes({ workspaceId });
  return response.events.map(mapIntake);
}

export async function recordIntake(input: { workspaceId: string; id: string; date: string; recipeId?: string; recipeRevision?: bigint; nutrientId: string; amount: string; unit: string; reason?: string; correctionOf?: string }): Promise<IntakeEvent> {
  const response = await client.recordIntake({ ...input, recipeId: input.recipeId ?? "", recipeRevision: input.recipeRevision ?? 0n, reason: input.reason ?? "", correctionOf: input.correctionOf ?? "" });
  if (!response.event) throw new Error("The API returned no intake event.");
  return mapIntake(response.event);
}

export async function evaluateScope(input: { workspaceId: string; targetId: string; targetRevision: bigint; nutrientId: string; scope: string; intakes: Array<{ date: string; nutrientId: string; planned?: string; actual?: string; recorded: boolean; past: boolean }> }): Promise<NutritionEvaluation> {
  const response = await client.evaluateScope({ ...input, intakes: input.intakes.map((item) => ({ ...item, planned: item.planned ?? "", actual: item.actual ?? "" })) });
  return { nutrientId: response.nutrientId, known: response.known, complete: response.complete, unresolved: response.unresolved, status: response.status, reason: response.reason };
}

export type { DailyCoverage, CoverageSlice, CoverageNutrient, CoverageTarget, MealIntake } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";

export async function getCoverage(input: { workspaceId: string; fromDate: string; toDate: string; localDate: string; draftJson?: string }, options?: ReadOptions) {
  const now = new Date();
  const localTime = input.localDate === localDateString(now) ? localTimeString(now) : undefined;
  // The API accepts seven inclusive calendar days. Keep the historical and
  // planning weeks separate on the wire and in the offline snapshot cache.
  const read = async (fromDate: string, toDate: string) =>
    (await (options?.fresh ? freshClient : client).getCoverage({ ...input, localTime, fromDate, toDate })).days;
  const first = new Date(input.fromDate + "T12:00:00");
  const weekEnd = nextSevenDates(first)[6];
  if (input.toDate <= weekEnd) return read(input.fromDate, input.toDate);
  first.setDate(first.getDate() + 7);
  const weeks = await Promise.all([read(input.fromDate, weekEnd), read(localDateString(first), input.toDate)]);
  return weeks.flat();
}

export async function getRecipeCoverage(input: { workspaceId: string; recipeId: string; recipeRevision: bigint; quantity: string }) {
  const result = await client.getRecipeCoverage(input);
  if (!result.coverage) throw new Error("Recipe nutrition is unavailable.");
  return result.coverage;
}

export async function setMealIntake(input: {
  workspaceId: string;
  date: string;
  slotName: string;
  recipeId: string;
  recipeRevision: bigint;
  expectedPlanRevision: bigint;
  quantity?: string;
  remainingQuantity?: string;
  undo?: boolean;
  expectedIntake?: { recipeId?: string; recipeRevision?: bigint; quantity?: string; remainingQuantity?: string };
  /** Stated local minute after midnight the meal was eaten. */
  eatenMinute?: number;
  /** RFC 3339 capture time with the device offset; the server defaults the eaten time from it. */
  loggedAt?: string;
}) {
  return (await client.setMealIntake(input)).intake;
}

export type { PreparedIntakeReceipt } from "@vrooli/proto-types/nutrition-planner/v1/nutrition/nutrition_pb";

export async function recordPreparedIntake(input: {
  workspaceId: string;
  operationId: string;
  date: string;
  slotName: string;
  recipeId: string;
  recipeRevision: bigint;
  expectedPlanRevision: bigint;
  batchId: string;
  quantity: string;
}) {
  const response = await client.recordPreparedIntake(input);
  if (!response.receipt) throw new Error("The API returned no prepared intake receipt.");
  return response.receipt;
}

export async function undoPreparedIntake(input: { workspaceId: string; operationId: string; intakeId: string }) {
  const response = await client.undoPreparedIntake(input);
  if (!response.receipt) throw new Error("The API returned no prepared intake reversal.");
  return response.receipt;
}
