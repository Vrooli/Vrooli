const dateSuffix = /(?:^|\s)(?:on\s+)?(today|tomorrow|mon(?:day)?|tue(?:sday)?|wed(?:nesday)?|thu(?:rsday)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?)$/i;
const timeSuffix = /(?:^|\s)(?:at\s+)?(\d{1,2}(?::[0-5]\d)(?:\s*(?:am|pm))?|\d{1,2}\s*(?:am|pm))$/i;
const durationSuffix = /(?:^|\s)(?:for\s+)?(\d+)\s*(m|min|mins|minute|minutes|h|hr|hrs|hour|hours)$/i;

export function parseNaturalCapture(value: string) {
  const raw = value.trim();
  let title = raw;
  let minutes = 0;
  let time = "";
  let source = "";

  while (title) {
    const duration = !minutes ? durationSuffix.exec(title) : null;
    const clock = !time ? timeSuffix.exec(title) : null;
    const date = !source ? dateSuffix.exec(title) : null;
    if (duration) {
      const estimate = Number(duration[1]) * (/^h/i.test(duration[2] ?? "") ? 60 : 1);
      if (estimate < 1 || estimate > 2_147_483_647) break;
      minutes = estimate;
      title = title.slice(0, duration.index).trimEnd();
    } else if (clock?.[1] && startMinutesForTime(clock[1]) !== null) {
      time = clock[1];
      title = title.slice(0, clock.index).trimEnd();
    } else if (date?.[1]) {
      source = date[1];
      title = title.slice(0, date.index).trimEnd();
    } else {
      break;
    }
  }

  return title ? { title, minutes, source: source || "quick capture", time } : { title: raw, minutes: 0, source: "quick capture", time: "" };
}

export function localDateForSource(source: string, now: Date, timezone: string): string {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit",
  }).formatToParts(now);
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((value) => value.type === type)?.value;
  const date = new Date(`${part("year")}-${part("month")}-${part("day")}T00:00:00Z`);
  const weekdays = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
  const target = weekdays.indexOf(source.slice(0, 3).toLowerCase());
  if (source.toLowerCase() === "tomorrow") date.setUTCDate(date.getUTCDate() + 1);
  if (target >= 0) date.setUTCDate(date.getUTCDate() + (target - date.getUTCDay() + 7) % 7);
  return date.toISOString().slice(0, 10);
}

export function startMinutesForTime(value: string): number | null {
  const match = /^(\d{1,2})(?::([0-5]\d))?\s*(am|pm)?$/i.exec(value.trim());
  if (!match) return null;
  const hour = Number(match[1]);
  const minute = Number(match[2] ?? 0);
  const meridiem = match[3]?.toLowerCase();
  if (meridiem) return hour >= 1 && hour <= 12 ? (hour % 12 + (meridiem === "pm" ? 12 : 0)) * 60 + minute : null;
  return match[2] && hour <= 23 ? hour * 60 + minute : null;
}
