export function localDateString(date = new Date()): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

export function localTimeString(date = new Date()): string {
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

/** RFC 3339 instant with this device's UTC offset, e.g. 2026-12-18T18:42:10-05:00. */
export function localInstantString(date = new Date()): string {
  const offset = -date.getTimezoneOffset();
  const sign = offset >= 0 ? "+" : "-";
  const hours = String(Math.floor(Math.abs(offset) / 60)).padStart(2, "0");
  const minutes = String(Math.abs(offset) % 60).padStart(2, "0");
  const seconds = String(date.getSeconds()).padStart(2, "0");
  return `${localDateString(date)}T${localTimeString(date)}:${seconds}${sign}${hours}:${minutes}`;
}

/** "HH:MM" for a local minute after midnight. */
export function minuteClock(minute: number): string {
  return `${String(Math.floor(minute / 60)).padStart(2, "0")}:${String(minute % 60).padStart(2, "0")}`;
}

/** The local minute after midnight for "HH:MM", or undefined when blank or invalid. */
export function clockMinute(value: string): number | undefined {
  const match = /^(\d{2}):(\d{2})$/.exec(value.trim());
  if (!match) return undefined;
  const hours = Number(match[1]), minutes = Number(match[2]);
  return hours < 24 && minutes < 60 ? hours * 60 + minutes : undefined;
}

/** Seven local calendar dates, including the start, across month and DST boundaries. */
export function nextSevenDates(start = new Date()) {
  const day = (offset: number) => localDateString(new Date(start.getFullYear(), start.getMonth(), start.getDate() + offset));
  return [day(0), day(1), day(2), day(3), day(4), day(5), day(6)] as const;
}
