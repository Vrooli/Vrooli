import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { toDate, type IsoDate } from "./time";

/** "45 min", "1 h 30", "2 h" — the Observatory's one duration style. */
export function dur(minutes: number): string {
  const m = Math.round(minutes);
  if (m < 60) return i18n.t(strings.observatory.duration.minutes, { m });
  const h = Math.floor(m / 60);
  const rest = m % 60;
  return rest
    ? i18n.t(strings.observatory.duration.hoursMinutes, { h, mm: String(rest).padStart(2, "0") })
    : i18n.t(strings.observatory.duration.hours, { h });
}

/** "Fri" */
export const dayName = (d: IsoDate) => formatDate(toDate(d), { weekday: "short" });
/** "Friday, December 18" */
export const dayLong = (d: IsoDate) => formatDate(toDate(d), { weekday: "long", month: "long", day: "numeric" });
/** "Fri, Dec 18" */
export const dayShort = (d: IsoDate) => formatDate(toDate(d), { weekday: "short", month: "short", day: "numeric" });
/** "Dec 18" */
export const monthDay = (d: IsoDate | Date) => formatDate(typeof d === "string" ? toDate(d) : d, { month: "short", day: "numeric" });
/** "December" */
export const monthName = (d: IsoDate) => formatDate(toDate(d), { month: "long" });
/** "Friday" */
export const weekdayLong = (d: IsoDate) => formatDate(toDate(d), { weekday: "long" });
