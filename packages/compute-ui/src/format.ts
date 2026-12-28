import type { Duration, Timestamp } from '@bufbuild/protobuf/wkt';
import type { Money } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import type { Words } from './words/index.js';

/** Any way the contracts and the app write a moment. */
export type Moment = Date | Timestamp;

const MINUTE = 60_000;
const DAY = 86_400_000;
const GB = 1024 ** 3;

export const toDate = (value: Moment): Date =>
  value instanceof Date ? value : new Date(Number(value.seconds) * 1000 + Math.floor(value.nanos / 1e6));

export const toMs = (value: Duration): number => Number(value.seconds) * 1000 + value.nanos / 1e6;

export const amountOf = (money: Money): number => Number(money.micros) / 1e6;

/**
 * Money, times and sizes, said one way everywhere. Every figure a person reads
 * goes through here, in their own locale and time zone.
 */
export interface Format {
  readonly locale: string;
  readonly timeZone: string;
  /** "$89", "$2.40". Whole amounts lose their cents. */
  money(money: Money): string;
  /** "4:30 PM", and the day too whenever it isn't today. */
  when(moment: Moment): string;
  /** "4:30 PM" alone, for a list that already names the day. */
  clock(moment: Moment): string;
  /** "3 PM", for the marks along a day. */
  hour(moment: Moment): string;
  /** "July 1". */
  day(moment: Moment): string;
  /** "June". */
  month(moment: Moment): string;
  /** "2 h 5 min". */
  span(ms: number): string;
  percent(value: number): string;
  number(value: number): string;
  /** "64 GB", "1.24 TB". */
  bytes(value: number | bigint): string;
  gigabytes(value: number | bigint): number;
  /** Whole days between today and that moment: 0 today, 1 tomorrow. */
  daysAway(moment: Moment): number;
  /** Midnight at the start of the day this moment is in, as the person counts days. */
  startOfDay(moment: Moment): Date;
  /** "RTX 4080 · 24 cores". Leaves out what isn't known. */
  dots(parts: readonly (string | false | undefined)[]): string;
  list(items: readonly string[]): string;
}

interface FormatOptions {
  locale: string;
  timeZone: string;
  now: () => Date;
  words: Words;
}

/** Wall-clock time in a zone, written as if it were UTC, so days can be counted. */
function wallClock(parts: Intl.DateTimeFormat, date: Date): number {
  const read: Partial<Record<Intl.DateTimeFormatPartTypes, number>> = {};
  for (const part of parts.formatToParts(date)) read[part.type] = Number(part.value);
  return Date.UTC(read.year ?? 0, (read.month ?? 1) - 1, read.day ?? 1, read.hour ?? 0, read.minute ?? 0, read.second ?? 0);
}

export function createFormat({ locale, timeZone, now, words }: FormatOptions): Format {
  const time = new Intl.DateTimeFormat(locale, { timeZone, hour: 'numeric', minute: '2-digit' });
  const onTheHour = new Intl.DateTimeFormat(locale, { timeZone, hour: 'numeric' });
  const date = new Intl.DateTimeFormat(locale, { timeZone, day: 'numeric', month: 'long' });
  const dateAndYear = new Intl.DateTimeFormat(locale, { timeZone, day: 'numeric', month: 'long', year: 'numeric' });
  const monthName = new Intl.DateTimeFormat(locale, { timeZone, month: 'long' });
  const parts = new Intl.DateTimeFormat('en-US-u-ca-gregory-nu-latn', {
    timeZone, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric',
  });
  const rightToLeft = /^(ar|fa|he|ur)\b/.test(locale);
  const plain = new Intl.NumberFormat(locale, { maximumFractionDigits: 2 });
  const share = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0 });
  const joined = new Intl.ListFormat(locale, { type: 'conjunction' });
  const currencies = new Map<string, Intl.NumberFormat>();

  const currency = (code: string, kind: 'whole' | 'cents' | 'tiny'): Intl.NumberFormat => {
    const key = `${code} ${kind}`;
    const known = currencies.get(key);
    if (known) return known;
    const base = { style: 'currency', currency: code, currencyDisplay: 'narrowSymbol' } as const;
    const made = new Intl.NumberFormat(locale,
      kind === 'whole' ? { ...base, minimumFractionDigits: 0, maximumFractionDigits: 0 }
        : kind === 'tiny' ? { ...base, maximumSignificantDigits: 2 }
          : base);
    currencies.set(key, made);
    return made;
  };

  const day = (value: Date): number => Math.floor(wallClock(parts, value) / DAY);
  const clock = (moment: Moment): string => time.format(toDate(moment));
  const dayOf = (moment: Moment): string => {
    const value = toDate(moment);
    return Math.abs(value.getTime() - now().getTime()) > 300 * DAY ? dateAndYear.format(value) : date.format(value);
  };
  const daysAway = (moment: Moment): number => day(toDate(moment)) - day(now());

  return {
    locale,
    timeZone,
    money(money) {
      const value = amountOf(money);
      const code = money.currency || 'USD';
      const cents = Math.round(value * 100);
      // An hourly price is often under a cent, and "$0" would be a lie.
      if (value !== 0 && Math.abs(value) < 0.01) return currency(code, 'tiny').format(value);
      return cents % 100 === 0 ? currency(code, 'whole').format(cents / 100 + 0) : currency(code, 'cents').format(cents / 100);
    },
    when(moment) {
      const away = daysAway(moment);
      const at = clock(moment);
      if (away === 0) return at;
      if (away === 1) return words.time.tomorrow(at);
      if (away === -1) return words.time.yesterday(at);
      return words.time.onDay(at, dayOf(moment));
    },
    clock,
    hour: moment => onTheHour.format(toDate(moment)),
    day: dayOf,
    month: moment => monthName.format(toDate(moment)),
    span(ms) {
      const minutes = Math.max(0, Math.round(ms / MINUTE));
      if (minutes < 60) return words.time.minutes(plain.format(minutes));
      const hours = Math.floor(minutes / 60);
      const rest = minutes % 60;
      if (hours >= 48) return words.time.days(Math.round(hours / 24), plain.format(Math.round(hours / 24)));
      return rest ? words.time.hoursAndMinutes(plain.format(hours), plain.format(rest)) : words.time.hours(plain.format(hours));
    },
    percent: value => share.format(Math.round(value) / 100),
    number: value => plain.format(value),
    bytes(value) {
      const size = Number(value) / GB;
      if (size >= 1000) return words.size.terabytes(plain.format(Math.round(size / 10.24) / 100));
      if (size >= 10) return words.size.gigabytes(plain.format(Math.round(size)));
      if (size >= 0.1) return words.size.gigabytes(plain.format(Math.round(size * 10) / 10));
      return words.size.megabytes(plain.format(Math.max(size > 0 ? 1 : 0, Math.round(size * 1024))));
    },
    gigabytes: value => Number(value) / GB,
    daysAway,
    startOfDay(moment) {
      const value = toDate(moment);
      const wall = wallClock(parts, value);
      const guess = new Date(value.getTime() - (wall % DAY) - (value.getTime() % 1000));
      // The clocks may have changed since midnight, which moves the guess by that hour.
      const off = wallClock(parts, guess);
      const slip = off - Math.floor(wall / DAY) * DAY;
      return slip ? new Date(guess.getTime() - slip) : guess;
    },
    dots: items => {
      const known = items.filter((item): item is string => Boolean(item));
      // Without marks around each part, a Latin name and the number after it swap places in a right-to-left line.
      return known.map(item => (rightToLeft ? `\u2068${item}\u2069` : item)).join(' · ');
    },
    list: items => joined.format(items),
  };
}
