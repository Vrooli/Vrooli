import { createClient } from "@connectrpc/connect";
import { GoalsService, type Goal, type Milestone } from "@vrooli/proto-types/personal-planner/v1/goals/goals_pb";

import { API_BASE, plannerFetch, transport } from "./client";
import { invalidResponse, isRecord, readResponseJson } from "./privateResponse";

const goalsClient = createClient(GoalsService, transport);

export type GoalMeasure = { unit: "currency"; targetAmountMinor: number; currencyCode: string; basis: "after_costs_before_tax"; recurrence: "one_time" | "recurring"; period: "once" | "month" };
export type PlannerGoal = Pick<Goal, "id" | "title" | "purpose" | "status" | "progressMethod" | "targetBasisPoints" | "revision"> & {
  progressBasisPoints: bigint;
  targetDate?: string;
  measure?: GoalMeasure;
  progressState?: "unknown";
};

function decodeGoal(goal: unknown): PlannerGoal {
  if (!isRecord(goal) || typeof goal.id !== "string" || typeof goal.title !== "string"
    || typeof goal.purpose !== "string" || typeof goal.status !== "string" || typeof goal.progress_method !== "string"
    || typeof goal.target_basis_points !== "number" || !Number.isSafeInteger(goal.target_basis_points)
    || typeof goal.revision !== "number" || !Number.isSafeInteger(goal.revision)
    || (goal.progress_basis_points != null && (typeof goal.progress_basis_points !== "number" || !Number.isSafeInteger(goal.progress_basis_points)))
    || (goal.target_date !== undefined && typeof goal.target_date !== "string")
    || (goal.progress_state !== undefined && goal.progress_state !== "unknown")) {
    throw invalidResponse();
  }
  return {
    id: goal.id, title: goal.title, purpose: goal.purpose, status: goal.status, progressMethod: goal.progress_method,
    progressBasisPoints: BigInt(goal.progress_basis_points ?? 0), targetBasisPoints: BigInt(goal.target_basis_points),
    revision: BigInt(goal.revision), targetDate: goal.target_date, progressState: goal.progress_state,
    measure: goal.measure === undefined ? undefined : decodeGoalMeasure(goal.measure),
  };
}

function decodeGoalMeasure(value: unknown): GoalMeasure {
  if (!isRecord(value) || value.unit !== "currency" || typeof value.target_amount_minor !== "number"
    || typeof value.currency_code !== "string" || value.basis !== "after_costs_before_tax"
    || (value.recurrence !== "one_time" && value.recurrence !== "recurring")
    || (value.period !== "once" && value.period !== "month")) {
    throw invalidResponse();
  }
  return {
    unit: value.unit, targetAmountMinor: value.target_amount_minor, currencyCode: value.currency_code,
    basis: value.basis, recurrence: value.recurrence, period: value.period,
  };
}

export type GoalTargetDateHistory = { goalId: string; previousTargetDate: string; targetDate: string; reason: string; revision: number; changedAt: string };

function decodeTargetDateHistory(item: unknown): GoalTargetDateHistory {
  if (!isRecord(item) || typeof item.goal_id !== "string" || typeof item.previous_target_date !== "string"
    || typeof item.target_date !== "string" || typeof item.reason !== "string"
    || typeof item.revision !== "number" || typeof item.changed_at !== "string") {
    throw invalidResponse();
  }
  return {
    goalId: item.goal_id, previousTargetDate: item.previous_target_date, targetDate: item.target_date,
    reason: item.reason, revision: item.revision, changedAt: item.changed_at,
  };
}

export async function fetchGoals(): Promise<PlannerGoal[]> {
	const response = await plannerFetch(`${API_BASE}/api/v1/goals`);
	if (!response.ok) throw new Error("Goals are unavailable");
	const { goals } = await readResponseJson(response, isRecord);
  if (goals == null) return [];
  if (!Array.isArray(goals)) throw invalidResponse();
	return goals.map(decodeGoal);
}

export async function createGoal(input: { title: string; purpose: string; progressMethod: string; targetBasisPoints: bigint; targetDate?: string; measure?: GoalMeasure }): Promise<PlannerGoal> {
	const response = await plannerFetch(`${API_BASE}/api/v1/goals`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ title: input.title, purpose: input.purpose, progress_method: input.progressMethod, target_basis_points: Number(input.targetBasisPoints), target_date: input.targetDate ?? "", measure: input.measure && { unit: input.measure.unit, target_amount_minor: input.measure.targetAmountMinor, currency_code: input.measure.currencyCode, basis: input.measure.basis, recurrence: input.measure.recurrence, period: input.measure.period } }) });
	if (!response.ok) throw new Error("The goal could not be saved");
	const payload = await readResponseJson(response, isRecord);
	if (!payload.goal) throw new Error("The server returned no goal");
	return decodeGoal(payload.goal);
}

export async function updateGoalProgress(goal: Pick<Goal, "id" | "revision">, progressBasisPoints: bigint): Promise<Goal> {
  const response = await goalsClient.updateGoalProgress({ id: goal.id, progressBasisPoints, expectedRevision: goal.revision });
  if (!response.goal) throw new Error("The server returned no goal");
  return response.goal;
}

export async function updateGoalTargetDate(input: { id: string; targetDate: string; reason: string; expectedRevision: bigint }): Promise<void> {
	const response = await plannerFetch(`${API_BASE}/api/v1/goals/${encodeURIComponent(input.id)}/target-date`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ target_date: input.targetDate, reason: input.reason, expected_revision: Number(input.expectedRevision) }) });
	if (!response.ok) throw new Error("The goal target date could not be saved");
}

export async function fetchGoalTargetDateHistory(goalId: string): Promise<GoalTargetDateHistory[]> {
	const response = await plannerFetch(`${API_BASE}/api/v1/goals/${encodeURIComponent(goalId)}/target-date/history`);
	if (!response.ok) throw new Error("Goal target date history is unavailable");
	const { history } = await readResponseJson(response, isRecord);
  if (history == null) return [];
  if (!Array.isArray(history)) throw invalidResponse();
	return history.map(decodeTargetDateHistory);
}

export async function fetchMilestones(goalId: string): Promise<Milestone[]> {
  const response = await goalsClient.listMilestones({ goalId });
  return response.milestones;
}

export async function createMilestone(input: { goalId: string; title: string; criteria: string; dueDate: string; linkedWorkItemId?: string; prerequisiteMilestoneIds?: string[] }): Promise<Milestone> {
	const response = await goalsClient.createMilestone({ ...input, linkedWorkItemId: input.linkedWorkItemId ?? "", prerequisiteMilestoneIds: input.prerequisiteMilestoneIds ?? [] });
  if (!response.milestone) throw new Error("The server returned no milestone");
  return response.milestone;
}

export async function completeMilestone(milestone: Milestone): Promise<Milestone> {
  const response = await goalsClient.updateMilestoneStatus({ id: milestone.id, status: "complete", expectedRevision: milestone.revision });
  if (!response.milestone) throw new Error("The server returned no milestone");
  return response.milestone;
}
