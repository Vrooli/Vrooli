/**
 * Time arithmetic shared by every page. Times of day are minutes after local
 * midnight; dates are ISO `YYYY-MM-DD` strings in the workspace time zone.
 */

export type IsoDate = string;
export const MINUTES_PER_DAY = 1440;

/**
 * How times of day are written. The workspace prefers 24-hour ("17:05"); a
 * device may choose 12-hour ("5:05 PM") in Settings · Appearance. The module
 * value is the one place `hm` reads it, so every surface agrees.
 */
export type HourCycle = "24" | "12";
let hourCycle: HourCycle = "24";
/** Every `hm` caller updates with this when the setting changes. */
export function setHourCycle(cycle: HourCycle): void { hourCycle = cycle; }
export function currentHourCycle(): HourCycle { return hourCycle; }

/** "09:05" from 545; "9:05 AM" in 12-hour mode. Values past midnight wrap. */
export function hm(minutes: number): string {
  const m = ((Math.round(minutes) % MINUTES_PER_DAY) + MINUTES_PER_DAY) % MINUTES_PER_DAY;
  const h = Math.floor(m / 60);
  const mm = String(m % 60).padStart(2, "0");
  if (hourCycle === "12") {
    const date = new Date(2000, 0, 1, h, m % 60);
    return new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit", hour12: true }).format(date);
  }
  return `${String(h).padStart(2, "0")}:${mm}`;
}

/** Countdown text: "52:00", "1:05:09". Sign is the caller's to show. */
export function clock(seconds: number): string {
  const s = Math.abs(Math.round(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const x = s % 60;
  return `${h ? `${h}:${String(m).padStart(2, "0")}` : m}:${String(x).padStart(2, "0")}`;
}

function atNoon(date: IsoDate): Date {
  return new Date(`${date}T12:00:00`);
}

export function isoOf(d: Date): IsoDate {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function addDays(date: IsoDate, n: number): IsoDate {
  const d = atNoon(date);
  d.setDate(d.getDate() + n);
  return isoOf(d);
}

export function daysBetween(from: IsoDate, to: IsoDate): number {
  return Math.round((atNoon(to).getTime() - atNoon(from).getTime()) / 864e5);
}

/** Monday = 0 … Sunday = 6. */
export function weekdayIndex(date: IsoDate): number {
  return (atNoon(date).getDay() + 6) % 7;
}

export function dayOfMonth(date: IsoDate): number {
  return Number(date.slice(8));
}

/** The workspace's first day of the week (its planning profile). */
export type WeekStartDay = "monday" | "sunday";
/** Days a week starting on that day lies after Monday's index. */
const WEEK_OFFSET: Readonly<Record<WeekStartDay, number>> = { monday: 0, sunday: 1 };

/** The first day of the week (Monday unless `first` says otherwise) on or before `date`. */
export function weekStart(date: IsoDate, first: WeekStartDay = "monday"): IsoDate {
  return addDays(date, -((weekdayIndex(date) + WEEK_OFFSET[first]) % 7));
}

export function weekOf(date: IsoDate, first: WeekStartDay = "monday"): IsoDate[] {
  const start = weekStart(date, first);
  return Array.from({ length: 7 }, (_, i) => addDays(start, i));
}

/** Five or more full weeks covering the month of `date`, each starting on `first`. */
export function monthGrid(date: IsoDate, first: WeekStartDay = "monday"): IsoDate[] {
  const firstOfMonth = `${date.slice(0, 7)}-01`;
  const start = weekStart(firstOfMonth, first);
  const last = addDays(`${addDays(firstOfMonth, 32).slice(0, 7)}-01`, -1);
  const weeks = Math.ceil((daysBetween(start, last) + 1) / 7);
  return Array.from({ length: Math.max(5, weeks) * 7 }, (_, i) => addDays(start, i));
}

export function sameMonth(a: IsoDate, b: IsoDate): boolean {
  return a.slice(0, 7) === b.slice(0, 7);
}

export function toDate(date: IsoDate): Date {
  return atNoon(date);
}

/** Minutes after local midnight for a Date. */
export function minuteOfDay(d: Date): number {
  return d.getHours() * 60 + d.getMinutes();
}

export function clamp(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, v));
}
