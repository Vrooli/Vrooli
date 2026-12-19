import { API_BASE, plannerFetch } from "./client";
import { invalidResponse, isRecord, readResponseJson } from "./privateResponse";

/** Quiet hours and lead time for in-app reminders (REST `/review/reminder-preferences`). */
export type ReminderPreferences = { enabled: boolean; quietStartMinutes: number; quietEndMinutes: number; leadMinutes: number; updatedAt: string };

const PATH = "/api/v1/review/reminder-preferences";
const isNumber = (value: unknown): value is number => typeof value === "number" && Number.isFinite(value);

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
  const response = await plannerFetch(`${API_BASE}${PATH}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Reminder preferences are unavailable");
  return decodeReminderPreferences(response);
}

export async function saveReminderPreferences(input: Omit<ReminderPreferences, "updatedAt">): Promise<ReminderPreferences> {
  const response = await plannerFetch(`${API_BASE}${PATH}`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled: input.enabled, quiet_start_minutes: input.quietStartMinutes, quiet_end_minutes: input.quietEndMinutes, lead_minutes: input.leadMinutes }),
  });
  if (!response.ok) throw new Error("Reminder preferences could not be saved");
  return decodeReminderPreferences(response);
}
