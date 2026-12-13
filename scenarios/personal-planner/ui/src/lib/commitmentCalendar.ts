import type { Commitment } from "../api/commitments";

function civilDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return "";
  const [year = 0, month = 0, day = 0] = value.split("-").map(Number);
  if (!month || !day) return "";
  const parsed = new Date(Date.UTC(year, month - 1, day));
  return parsed.getUTCFullYear() === year && parsed.getUTCMonth() === month - 1 && parsed.getUTCDate() === day ? value : "";
}

function localBoundaryInstant(value: string, timezone: string) {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2}))?$/.exec(value);
  if (!match || !timezone) return null;
  const parts = match.slice(1).map((part) => Number(part || 0));
  const [year = 0, month = 1, day = 1, hour = 0, minute = 0, second = 0] = parts;
  const target = Date.UTC(year, month - 1, day, hour, minute, second);
  let instant = target;
  try {
    for (let attempt = 0; attempt < 3; attempt += 1) {
      const values = new Intl.DateTimeFormat("en-CA", {
        timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit",
        hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
      }).formatToParts(new Date(instant));
      const part = (type: string) => Number(values.find((entry) => entry.type === type)?.value ?? 0);
      const represented = Date.UTC(part("year"), part("month") - 1, part("day"), part("hour"), part("minute"), part("second"));
      const difference = target - represented;
      instant += difference;
      if (!difference) break;
    }
    const checked = new Intl.DateTimeFormat("en-CA", {
      timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit",
      hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
    }).formatToParts(new Date(instant));
    const part = (type: string) => Number(checked.find((entry) => entry.type === type)?.value ?? 0);
    if (part("year") !== year || part("month") !== month || part("day") !== day || part("hour") !== hour || part("minute") !== minute || part("second") !== second) return null;
    return new Date(instant);
  } catch {
    return null;
  }
}

export function commitmentDueDate(commitment: Commitment, calendarTimezone: string) {
  const boundary = commitment.promisedBoundary;
  const date = civilDate(boundary);
  if (date) return date;
  const hasOffset = /(?:Z|[+-]\d{2}:\d{2})$/i.test(boundary);
  const instant = hasOffset
    ? new Date(boundary)
    : localBoundaryInstant(boundary, commitment.timezone || calendarTimezone);
  if (!instant || !Number.isFinite(instant.getTime()) || !calendarTimezone) return civilDate(boundary.slice(0, 10));
  try {
    const parts = new Intl.DateTimeFormat("en-CA", {
      timeZone: calendarTimezone, year: "numeric", month: "2-digit", day: "2-digit",
    }).formatToParts(instant);
    const part = (type: string) => parts.find((entry) => entry.type === type)?.value ?? "";
    return civilDate(`${part("year")}-${part("month")}-${part("day")}`);
  } catch {
    return "";
  }
}

export function commitmentClockUnresolved(commitment: Commitment) {
  const boundary = commitment.promisedBoundary;
  if (!/T/.test(boundary) || /(?:Z|[+-]\d{2}:\d{2})$/i.test(boundary)) return false;
  return !localBoundaryInstant(boundary, commitment.timezone);
}
