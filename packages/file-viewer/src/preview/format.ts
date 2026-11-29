// Pure formatting + parsing helpers for the file-preview renderers. Kept out of
// the component modules so React fast-refresh stays happy and the logic is
// unit-testable in isolation.

// formatBytes renders a byte count as a compact human-readable size.
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "";
  if (bytes < 1024) return `${String(bytes)} B`;
  const units = ["KB", "MB", "GB", "TB", "PB"];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value < 10 ? value.toFixed(1) : String(Math.round(value))} ${units[unit] ?? ""}`;
}

export interface FormattedFileTimestamp {
  /** What a folder row shows: "4 hours ago" / "Tue 4:03 PM" / "Nov 12, 2026". */
  label: string;
  /** The full date and time, for a tooltip. */
  title: string;
  /** Machine-readable value for `<time dateTime>`. */
  dateTime: string;
}

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

interface TimestampFormatters {
  full: Intl.DateTimeFormat;
  date: Intl.DateTimeFormat;
  dateWithYear: Intl.DateTimeFormat;
  time: Intl.DateTimeFormat;
  weekday: Intl.DateTimeFormat;
  relative: Intl.RelativeTimeFormat;
}

// A directory page can hold hundreds of rows; constructing Intl formatters per
// row is expensive enough to make filtering feel laggy. Locale formatters are
// immutable, so one instance per locale serves every row.
const formattersByLocale = new Map<string, TimestampFormatters>();

function formattersFor(locale: string): TimestampFormatters {
  const cached = formattersByLocale.get(locale);
  if (cached) return cached;
  const created: TimestampFormatters = {
    full: new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }),
    date: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }),
    dateWithYear: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", year: "numeric" }),
    time: new Intl.DateTimeFormat(locale, { timeStyle: "short" }),
    weekday: new Intl.DateTimeFormat(locale, { weekday: "short" }),
    relative: new Intl.RelativeTimeFormat(locale, { numeric: "auto" }),
  };
  formattersByLocale.set(locale, created);
  return created;
}

/** Calendar-day distance in local time, immune to DST-shortened days. */
function localDayDifference(from: Date, to: Date): number {
  const start = Date.UTC(from.getFullYear(), from.getMonth(), from.getDate());
  const end = Date.UTC(to.getFullYear(), to.getMonth(), to.getDate());
  return Math.round((end - start) / DAY);
}

/**
 * A file's modified time, chosen for a dense list.
 *
 * Recent files read as elapsed time ("30 seconds ago", "4 hours ago"), which
 * is what a person is actually answering when they scan a folder. Older files
 * become a weekday plus clock time, then a calendar date. The full timestamp
 * always travels in `title`, so the exact time is one hover/tap away and a
 * screen reader still gets it. A zero/unknown time is an em dash, not 1970.
 */
export function formatFileTimestamp(value: number, locale: string, now = Date.now()): FormattedFileTimestamp {
  if (!Number.isFinite(value) || value <= 0) return { label: "—", title: "", dateTime: "" };
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return { label: "—", title: "", dateTime: "" };

  const { full: fullFormatter, date: dateFormatter, dateWithYear, time: timeFormatter, weekday: weekdayFormatter, relative } = formattersFor(locale);
  const full = fullFormatter.format(date);
  const dateTime = date.toISOString();
  const rawElapsed = now - value;
  const nowDate = new Date(now);
  // A clock skewed more than a minute into the future is a calendar date, not
  // "in 3 hours". A few seconds of skew is ordinary and still reads as "now".
  if (rawElapsed < -MINUTE) {
    const sameYear = date.getFullYear() === nowDate.getFullYear();
    return { label: (sameYear ? dateFormatter : dateWithYear).format(date), title: full, dateTime };
  }
  const elapsed = Math.max(0, rawElapsed);

  if (elapsed < MINUTE) return { label: relative.format(-Math.max(0, Math.floor(elapsed / SECOND)), "second"), title: full, dateTime };
  if (elapsed < HOUR) return { label: relative.format(-Math.floor(elapsed / MINUTE), "minute"), title: full, dateTime };
  if (elapsed < DAY) return { label: relative.format(-Math.floor(elapsed / HOUR), "hour"), title: full, dateTime };

  const dayDistance = localDayDifference(date, nowDate);
  if (dayDistance === 1) return { label: `${relative.format(-1, "day")} ${timeFormatter.format(date)}`, title: full, dateTime };
  if (dayDistance < 7) {
    return { label: `${weekdayFormatter.format(date)} ${timeFormatter.format(date)}`, title: full, dateTime };
  }
  const sameYear = date.getFullYear() === nowDate.getFullYear();
  return { label: (sameYear ? dateFormatter : dateWithYear).format(date), title: full, dateTime };
}

// parseDelimited parses CSV/TSV text into rows of cells. It handles quoted
// fields with embedded delimiters, escaped quotes (""), and newlines inside
// quotes. Pure and dependency-free.
export function parseDelimited(text: string, delimiter: string): string[][] {
  return parseDelimitedDetailed(text, delimiter).rows;
}

export function parseDelimitedDetailed(text: string, delimiter: string): { rows: string[][]; malformed: boolean } {
  text = text.replace(/^\uFEFF/, "");
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let inQuotes = false;
  let started = false;
  let closedQuote = false;
  let malformed = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text.charAt(i);
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i++;
        } else {
          inQuotes = false;
          closedQuote = true;
        }
      } else {
        field += ch;
      }
      continue;
    }
    if (ch === '"' && field === "" && !closedQuote) {
      inQuotes = true;
      started = true;
    } else if (ch === delimiter) {
      row.push(field);
      field = "";
      started = false;
      closedQuote = false;
    } else if (ch === "\n" || ch === "\r") {
      row.push(field);
      rows.push(row);
      row = [];
      field = "";
      started = false;
      closedQuote = false;
      if (ch === "\r" && text[i + 1] === "\n") i++;
    } else {
      if (closedQuote || ch === '"') malformed = true;
      field += ch;
      started = true;
    }
  }
  if (field !== "" || row.length > 0 || started) {
    row.push(field);
    rows.push(row);
  }
  return { rows, malformed: malformed || inQuotes };
}
