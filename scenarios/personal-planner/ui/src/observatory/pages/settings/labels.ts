import { formatDate, formatRelativeTime } from "../../../i18n/format";
import { addDays, toDate } from "../../model/time";

/** Stable keys for the editor's weekdays, Monday first. */
export const WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;

/** A known Monday; weekday names come from the locale, not a string table. */
const A_MONDAY = "2024-01-01";

export function weekdayLabel(day: number, width: "short" | "long"): string {
  return formatDate(toDate(addDays(A_MONDAY, day)), { weekday: width });
}

/** "4 min ago", "yesterday" in the current locale. */
export function agoLabel(then: Date, now = new Date()): string {
  const minutes = Math.round((then.getTime() - now.getTime()) / 60_000);
  const style = { numeric: "auto", style: "short" } as const;
  if (Math.abs(minutes) < 60) return formatRelativeTime(minutes, "minute", style);
  const hours = Math.round(minutes / 60);
  if (Math.abs(hours) < 24) return formatRelativeTime(hours, "hour", style);
  return formatRelativeTime(Math.round(hours / 24), "day", style);
}
