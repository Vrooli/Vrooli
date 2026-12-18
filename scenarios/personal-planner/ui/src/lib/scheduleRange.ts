export function scheduleEndDate(start: string, days: number): string {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(start)) return "";
  const date = new Date(`${start}T00:00:00Z`);
  if (!Number.isFinite(date.valueOf()) || date.toISOString().slice(0, 10) !== start) return "";
  date.setUTCDate(date.getUTCDate() + days - 1);
  const end = date.toISOString();
  return end.startsWith("+") ? "" : end.slice(0, 10);
}

export function scheduleDateLabel(date: string, formatter: Intl.DateTimeFormat): string {
  return scheduleEndDate(date, 1) ? formatter.format(new Date(`${date}T00:00:00Z`)) : date;
}
import type { SchedulePreviewInput } from "../api/calendar";

export function requiresSchedulePreviewJob(input: Pick<SchedulePreviewInput, "workItemIds" | "horizonDays">): boolean {
  return (input.horizonDays ?? 1) > 28 || input.workItemIds.length > 200;
}

