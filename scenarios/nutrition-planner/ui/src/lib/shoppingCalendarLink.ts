import { nutritionEventURL } from "../features/calendar/mealCalendar";

function localTimestampWithOffset(date: Date): string {
  const pad = (value: number) => String(value).padStart(2, "0");
  const offset = -date.getTimezoneOffset();
  const sign = offset >= 0 ? "+" : "-";
  const absoluteOffset = Math.abs(offset);
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}:00${sign}${pad(Math.floor(absoluteOffset / 60))}:${pad(absoluteOffset % 60)}`;
}

export function shoppingCalendarURL(base: string, input: {
  workspaceId: string;
  planRevision: bigint;
  title: string;
  fromDate?: string;
  toDate?: string;
  now?: Date;
}): string | undefined {
  if (!input.workspaceId || input.planRevision <= 0n) return;
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const today = input.now ?? new Date();
  const localToday = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`;
  const date = input.fromDate && input.toDate && input.fromDate <= localToday && input.toDate >= localToday
    ? localToday
    : input.fromDate ?? localToday;
  const start = new Date(`${date}T09:00:00`);
  if (!Number.isFinite(start.getTime())) return;
  const end = new Date(start.getTime() + 60 * 60 * 1000);
  const scope = input.fromDate && input.toDate ? `${input.fromDate}:${input.toDate}` : "current";
  return nutritionEventURL(base, {
    workspaceId: input.workspaceId,
    sourceEventId: `${input.workspaceId}:shopping:${scope}:r${input.planRevision}`,
    planRevision: input.planRevision,
    eventKind: "shopping",
    title: input.title,
    startAt: localTimestampWithOffset(start),
    endAt: localTimestampWithOffset(end),
    timezone,
  });
}
