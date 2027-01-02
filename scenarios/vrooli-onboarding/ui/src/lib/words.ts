import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { t } from "../i18n";

const MB = 1024 * 1024;
const GB = 1024 * MB;
const DAY = 24 * 60 * 60 * 1000;

const LOCALE = "en-GB";

/**
 * "less than 1 MB", "7 MB", "305 MB", "1.2 GB", "46 GB". Never more precise than a person needs, and never more than
 * there is. A MB is 1024 times 1024 bytes. The library says sizes by the same rule, so one thing has one size.
 */
export function size(bytes: bigint | number): string {
  const n = Number(bytes);
  if (n === 0) return t("size.mb", { n: 0 });
  if (n >= 10 * GB) return t("size.gb", { n: Math.round(n / GB) });
  if (n >= GB) return t("size.gb", { n: (n / GB).toFixed(1).replace(/\.0$/, "") });
  if (n < MB) return t("size.small");
  // From 10 MB on to the nearest 5.
  const mb = n < 10 * MB ? Math.round(n / MB) : Math.round(n / MB / 5) * 5;
  return mb < 1024 ? t("size.mb", { n: mb }) : t("size.gb", { n: 1 });
}

const midnight = (day: Date): number => new Date(day.getFullYear(), day.getMonth(), day.getDate()).getTime();
/** Whole calendar days between a moment and now. Rounded, because a day can have 23 hours. */
const daysAgo = (day: Date, now: Date): number => Math.round((midnight(now) - midnight(day)) / DAY);

/** A day by its name, and the small word it wants: "today", "on" "Monday", "in" "October". What is still to come: "tomorrow", "on" "3 January". */
function nameOf(stamp: Timestamp, now: Date): [name: string, small?: "when.on" | "when.in"] {
  const day = timestampDate(stamp);
  const days = daysAgo(day, now);
  const year = day.getFullYear() === now.getFullYear() ? {} : ({ year: "numeric" } as const);
  if (days < -6) return [new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "long", ...year }).format(day), "when.on"];
  if (days === -1) return [t("when.tomorrow")];
  if (days === 0) return [t("when.today")];
  if (days === 1) return [t("when.yesterday")];
  if (days < 7) return [new Intl.DateTimeFormat(LOCALE, { weekday: "long" }).format(day), "when.on"];
  if (days < 14) return [t("when.lastWeek")];
  return [new Intl.DateTimeFormat(LOCALE, { month: "long", ...year }).format(day), "when.in"];
}

/** "today", "yesterday", "on Monday", "in October". */
export function dayOf(stamp: Timestamp, now = new Date()): string {
  const [day, small] = nameOf(stamp, now);
  return small ? t(small, { day }) : day;
}

function withTime(stamp: Timestamp, now: Date, day: string, whole: boolean): string {
  const moment = timestampDate(stamp);
  const time = new Intl.DateTimeFormat(LOCALE, { hour: "2-digit", minute: "2-digit" }).format(moment);
  const days = daysAgo(moment, now);
  if (days === 0 && !whole) return time;
  return Math.abs(days) < 7 ? t("when.at", { day, time }) : day;
}

/** "02:14" today, "yesterday at 02:14", "on Monday at 02:14", "in October". */
export const momentOf = (stamp: Timestamp, now = new Date(), /** Say "today" too, where the time alone would hang in the air. */ whole = false): string => withTime(stamp, now, dayOf(stamp, now), whole);

/** The same behind "since", "from" or "until", which want no other small word: "Monday at 02:14", "October". */
export const plainMomentOf = (stamp: Timestamp, now = new Date(), whole = false): string => withTime(stamp, now, nameOf(stamp, now)[0], whole);

/** The same after a word that wants "at": "confirmed at 06:39", "confirmed yesterday at 06:39". */
export function atMoment(stamp: Timestamp, now = new Date()): string {
  const moment = momentOf(stamp, now);
  return daysAgo(timestampDate(stamp), now) === 0 ? t("when.todayAt", { time: moment }) : moment;
}

/** "25 December 2026": for paper, where "today" is soon untrue. */
export const dateOf = (stamp: Timestamp): string => new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "long", year: "numeric" }).format(timestampDate(stamp));

/** Days since a moment, or nothing when the moment is not known. */
export const ageInDays = (stamp: Timestamp | undefined, now = new Date()): number | undefined =>
  stamp && daysAgo(timestampDate(stamp), now);

/** "A, B and C". */
export const and = (names: string[]): string => {
  const last = names.at(-1);
  if (last === undefined) return "";
  return names.length === 1 ? last : t("list.and", { first: names.slice(0, -1).join(", "), last });
};

/** "A, B, C and 9 more". Never cuts off a single name. */
export const few = (names: string[], most = 3): string =>
  names.length > most + 1 ? t("list.more", { first: names.slice(0, most).join(", "), count: names.length - most }) : and(names);

/** Small numbers read better as words: "two", "ten", "11". */
export const counted = (n: number): string => (n >= 1 && n <= 10 ? t(`number.${n}`) : String(n));
export const capital = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);

/** One sentence has one full stop, whoever wrote it. */
export const sentence = (text: string): string => (text && !/[.!?…]$/.test(text) ? `${text}.` : text);

/** "64 GB of memory, 48 GB free". What is a whole sentence already stays one: "Memory. We could not see it." Names keep their capital. */
export const inOneLine = (label: string, detail: string): string =>
  !detail ? label : /[.!?]$/.test(detail) ? `${sentence(label)} ${detail}` : `${label}, ${inside(detail)}`;

/** A phrase that no longer stands at the beginning. */
const inside = (phrase: string): string => (/^[A-Z][a-z' ]*$/.test(phrase) ? phrase.charAt(0).toLowerCase() + phrase.slice(1) : phrase);

/** "What it knows and its rules" */
export const phrases = (all: string[]): string => and(all.map((one, at) => (at ? inside(one) : one)));
