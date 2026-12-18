import type { MessageInitShape } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { ReviewService, type DailySummary, type DecideLearningAdjustmentRequestSchema, type LearningDecision, type LearningEvidence, type LearningReview, type RecordLearningEvidenceRequestSchema, type WeeklySummary, type ReviewReflection } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";

import { API_BASE, plannerFetch, transport } from "./client";
import { invalidResponse, isArrayOf, isRecord, readResponseJson, readResponseList } from "./privateResponse";

export type Calibration = {
  period: string;
  avgErrorPercent: number;
  overRatio: number;
  underRatio: number;
  byCategory: Record<string, number>;
  accuracyTrend: number[];
  sampleSize: number;
  updatedAt: string;
};

export type GoalVariance = { goalId: string; targetDate: string; completedDate: string; deltaDays: number; label: string };
export type TodaySignals = { overdueCount: number; overdueMinutes: number; momentumDays: number; label: string };
export type GoalDrift = { goalId: string; targetDate: string; expectedBasis: number; actualBasis: number; driftBasis: number; label: string };
export type Reminder = { id: string; kind: "upcoming" | "overdue" | "goal" | "portfolio"; title: string; body: string; startDate: string; startMin: number };
export type ReminderPreferences = { enabled: boolean; quietStartMinutes: number; quietEndMinutes: number; leadMinutes: number; updatedAt: string };
export type AgentReadModel = { estimationBias: Calibration; generatedAt: string };
export type ReviewWin = { localDate: string; text: string; updatedAt: string };

const reviewClient = createClient(ReviewService, transport);

export type { LearningDecision, LearningReview };
export type LearningAdjustmentInput = MessageInitShape<typeof DecideLearningAdjustmentRequestSchema>;

export function fetchLearningReview(windowDays: number, signal?: AbortSignal): Promise<LearningReview> {
  return reviewClient.getLearningReview({ windowDays }, { signal });
}

export function decideLearningAdjustment(input: LearningAdjustmentInput): Promise<LearningDecision> {
  return reviewClient.decideLearningAdjustment(input);
}

export function recordLearningEvidence(input: MessageInitShape<typeof RecordLearningEvidenceRequestSchema>): Promise<LearningEvidence> {
  return reviewClient.recordLearningEvidence(input);
}

export async function fetchDailyReview(localDate = ""): Promise<DailySummary> {
  const response = await reviewClient.getDailySummary({ localDate });
  if (!response.summary) throw new Error("The server returned no daily review");
  return response.summary;
}

export async function fetchWeeklyReview(weekStartLocalDate = ""): Promise<WeeklySummary> {
  const response = await reviewClient.getWeeklySummary({ weekStartLocalDate });
  if (!response.summary) throw new Error("The server returned no weekly review");
  return response.summary;
}

export async function fetchReflection(localDate = ""): Promise<ReviewReflection> {
  const response = await reviewClient.getReflection({ localDate });
  if (!response.reflection) throw new Error("The server returned no reflection");
  return response.reflection;
}

export async function saveReflection(input: { localDate: string; text: string }): Promise<ReviewReflection> {
  const response = await reviewClient.saveReflection(input);
  if (!response.reflection) throw new Error("The server returned no saved reflection");
  return response.reflection;
}

function isNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

function isNumberRecord(value: unknown): value is Record<string, number> {
  return isRecord(value) && Object.values(value).every(isNumber);
}

function decodeCalibration(value: unknown): Calibration {
  if (!isRecord(value) || typeof value.period !== "string" || !isNumber(value.avg_error_percent)
    || !isNumber(value.over_ratio) || !isNumber(value.under_ratio) || !isNumberRecord(value.by_category)
    || !isArrayOf(value.accuracy_trend, isNumber) || !isNumber(value.sample_size) || typeof value.updated_at !== "string") {
    throw invalidResponse();
  }
  return {
    period: value.period, avgErrorPercent: value.avg_error_percent, overRatio: value.over_ratio,
    underRatio: value.under_ratio, byCategory: value.by_category, accuracyTrend: value.accuracy_trend,
    sampleSize: value.sample_size, updatedAt: value.updated_at,
  };
}

export async function fetchCalibration(period = "all_time"): Promise<Calibration> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/calibration?period=${encodeURIComponent(period)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Calibration is unavailable");
  return decodeCalibration(await readResponseJson(response));
}

export async function fetchAgentReadModel(period = "all_time"): Promise<AgentReadModel> {
  const response = await plannerFetch(`${API_BASE}/api/v1/agent/read-model?period=${encodeURIComponent(period)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Agent read model is unavailable");
  const value = await readResponseJson(response, isRecord);
  if (typeof value.generated_at !== "string") throw invalidResponse();
  return { generatedAt: value.generated_at, estimationBias: decodeCalibration(value.estimation_bias) };
}

export async function fetchGoalVariances(): Promise<GoalVariance[]> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/goal-variances`, { cache: "no-store" });
  if (!response.ok) throw new Error("Goal variance is unavailable");
  return readResponseList(response, (value) => {
    if (!isRecord(value) || typeof value.goal_id !== "string" || typeof value.target_date !== "string"
      || typeof value.completed_date !== "string" || !isNumber(value.delta_days) || typeof value.label !== "string") {
      throw invalidResponse();
    }
    return { goalId: value.goal_id, targetDate: value.target_date, completedDate: value.completed_date, deltaDays: value.delta_days, label: value.label };
  });
}

export async function fetchTodaySignals(localDate = ""): Promise<TodaySignals> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/today-signals?date=${encodeURIComponent(localDate)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Today signals are unavailable");
  const value = await readResponseJson(response, isRecord);
  if (!isNumber(value.overdue_count) || !isNumber(value.overdue_minutes) || !isNumber(value.momentum_days) || typeof value.label !== "string") {
    throw invalidResponse();
  }
  return { overdueCount: value.overdue_count, overdueMinutes: value.overdue_minutes, momentumDays: value.momentum_days, label: value.label };
}

export async function fetchGoalDrifts(localDate = ""): Promise<GoalDrift[]> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/goal-drifts?date=${encodeURIComponent(localDate)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Goal drift is unavailable");
  return readResponseList(response, (value) => {
    if (!isRecord(value) || typeof value.goal_id !== "string" || typeof value.target_date !== "string"
      || !isNumber(value.expected_basis_points) || !isNumber(value.actual_basis_points)
      || !isNumber(value.drift_basis_points) || typeof value.label !== "string") {
      throw invalidResponse();
    }
    return {
      goalId: value.goal_id, targetDate: value.target_date, expectedBasis: value.expected_basis_points,
      actualBasis: value.actual_basis_points, driftBasis: value.drift_basis_points, label: value.label,
    };
  });
}

export async function fetchReminders(localDate = ""): Promise<Reminder[]> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/reminders?date=${encodeURIComponent(localDate)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Reminders are unavailable");
  return readResponseList<Reminder>(response, (value) => {
    if (!isRecord(value) || typeof value.id !== "string" || typeof value.title !== "string"
      || typeof value.body !== "string" || typeof value.start_date !== "string" || !isNumber(value.start_minutes)) {
      throw invalidResponse();
    }
    const { kind } = value;
    if (kind !== "upcoming" && kind !== "overdue" && kind !== "goal" && kind !== "portfolio") throw invalidResponse();
    return { id: value.id, kind, title: value.title, body: value.body, startDate: value.start_date, startMin: value.start_minutes };
  });
}

async function decodeReminderPreferences(response: Response): Promise<ReminderPreferences> {
  const value = await readResponseJson(response, isRecord);
  if (typeof value.enabled !== "boolean" || !isNumber(value.quiet_start_minutes) || !isNumber(value.quiet_end_minutes)
    || !isNumber(value.lead_minutes) || typeof value.updated_at !== "string") {
    throw invalidResponse();
  }
  return {
    enabled: value.enabled, quietStartMinutes: value.quiet_start_minutes, quietEndMinutes: value.quiet_end_minutes,
    leadMinutes: value.lead_minutes, updatedAt: value.updated_at,
  };
}

export async function fetchReminderPreferences(): Promise<ReminderPreferences> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/reminder-preferences`, { cache: "no-store" });
  if (!response.ok) throw new Error("Reminder preferences are unavailable");
  return decodeReminderPreferences(response);
}

export async function saveReminderPreferences(input: Omit<ReminderPreferences, "updatedAt">): Promise<ReminderPreferences> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/reminder-preferences`, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ enabled: input.enabled, quiet_start_minutes: input.quietStartMinutes, quiet_end_minutes: input.quietEndMinutes, lead_minutes: input.leadMinutes }) });
  if (!response.ok) throw new Error("Reminder preferences could not be saved");
  return decodeReminderPreferences(response);
}

async function decodeWin(response: Response, defaults: { localDate: string; text: string }): Promise<ReviewWin> {
  const value = await readResponseJson(response, isRecord);
  const localDate = value.local_date ?? value.LocalDate ?? defaults.localDate;
  const text = value.text ?? value.Text ?? defaults.text;
  const updatedAt = value.updated_at ?? value.UpdatedAt ?? "";
  if (typeof localDate !== "string" || typeof text !== "string" || typeof updatedAt !== "string") throw invalidResponse();
  return { localDate, text, updatedAt };
}

export async function fetchWin(localDate = ""): Promise<ReviewWin> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/win?date=${encodeURIComponent(localDate)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("The daily win is unavailable");
  return decodeWin(response, { localDate, text: "" });
}

export async function saveWin(input: { localDate: string; text: string }): Promise<ReviewWin> {
  const response = await plannerFetch(`${API_BASE}/api/v1/review/win`, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ local_date: input.localDate, text: input.text }) });
  if (!response.ok) throw new Error("The daily win could not be saved");
  return decodeWin(response, input);
}
