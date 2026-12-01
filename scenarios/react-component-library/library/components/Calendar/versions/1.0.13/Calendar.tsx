/**
 * @libraryId react-component-library:Calendar
 * @displayName Calendar
 * @description The reusable calendar surface supporting single, multiple, range, week, and month selection with localization, constraints, keyboard navigation, and virtualized month rendering.
 * @version 1.0.13
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:Calendar
 * @vrooliComponentSourceSlot forms.calendar */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useMemo, useState, type CSSProperties, type RefObject } from "react";
import { useDirection } from "@vrooli/react-component-library/useDirection/2";
import { useLocale } from "@vrooli/react-component-library/useLocale/1";
import { useRovingFocus } from "@vrooli/react-component-library/useRovingFocus/1";

export type CalendarMode = "single" | "multiple" | "range" | "week" | "month";
export type CalendarRange = { start: Date; end?: Date };
export type CalendarValue = Date | Date[] | CalendarRange | null;

export interface CalendarProps {
  month?: Date;
  value?: CalendarValue;
  defaultValue?: CalendarValue;
  mode?: CalendarMode;
  minDate?: Date;
  maxDate?: Date;
  disabledDate?: (date: Date) => boolean;
  firstDayOfWeek?: 0 | 1 | 2 | 3 | 4 | 5 | 6;
  label?: string;
  onChange?: (value: CalendarValue) => void;
  onMonthChange?: (month: Date) => void;
  className?: string;
  style?: CSSProperties;
}

const styles = `
[data-rcl-calendar] { display: grid; gap: var(--space-md); inline-size: 100%; min-inline-size: 0; overflow-wrap: break-word; box-sizing: border-box; padding: var(--space-md); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface-raised); color: var(--color-foreground); box-shadow: var(--elev-raised); }
[data-rcl-calendar-header] { display: flex; align-items: center; justify-content: space-between; gap: var(--space-sm); }
[data-rcl-calendar-heading] { display: grid; gap: var(--space-3xs); min-inline-size: 0; }
[data-rcl-calendar-month] { font: var(--text-subtitle); }
[data-rcl-calendar-mode] { color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-calendar-nav] { display: flex; flex: 0 0 auto; gap: var(--space-2xs); }
[data-rcl-calendar-label] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-calendar-nav] button { display: grid; place-items: center; inline-size: var(--tap-target-min); block-size: var(--tap-target-min); border: var(--border-hairline) solid var(--color-border-strong); border-radius: var(--radius-control); background: var(--color-surface); color: var(--color-foreground); font: var(--text-title); cursor: pointer; }
[data-rcl-calendar-nav] button:hover { border-color: var(--color-primary); color: var(--color-primary-text); }
[data-rcl-calendar-grid] { display: grid; gap: var(--space-3xs); }
[data-rcl-calendar-weekdays], [data-rcl-calendar-week] { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: var(--space-3xs); }
[data-rcl-calendar-weekday] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-block: var(--space-2xs); color: var(--color-muted-foreground); text-align: center; font: var(--text-overline); letter-spacing: .06em; text-transform: uppercase; }
[data-rcl-calendar-day] { position: relative; display: grid; place-items: center; min-inline-size: 0; min-block-size: var(--tap-target-min); border: var(--border-hairline) solid transparent; border-radius: var(--radius-control); background: transparent; color: var(--color-foreground); font: var(--text-label); cursor: pointer; }
[data-rcl-calendar-day][data-outside="true"] { color: var(--color-muted-foreground); }
[data-rcl-calendar-day][data-today="true"] { border-color: color-mix(in srgb, var(--color-primary) 46%, var(--color-border)); }
[data-rcl-calendar-day][data-selected="true"] { border-color: var(--color-primary); background: var(--color-primary); color: var(--color-primary-foreground); }
[data-rcl-calendar-day][data-in-range="true"] { border-radius: 0; background: color-mix(in srgb, var(--color-primary) 13%, var(--color-surface)); color: var(--color-foreground); }
[data-rcl-calendar-day][data-range-edge="true"] { border-radius: var(--radius-control); background: var(--color-primary); color: var(--color-primary-foreground); }
[data-rcl-calendar-day]:disabled { cursor: not-allowed; opacity: .38; text-decoration: line-through; }
[data-rcl-calendar-footer] { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: var(--space-xs); color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-calendar-help] { max-inline-size: 38ch; }
@media (max-width: 34rem) { [data-rcl-calendar] { padding: var(--space-sm); } [data-rcl-calendar-day] { min-block-size: 40px; } }

`;

function startOfDay(date: Date) {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}
function dateKey(date: Date) {
  return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`;
}
function sameDay(a: Date | undefined, b: Date | undefined) {
  return Boolean(a && b && dateKey(a) === dateKey(b));
}
function addDays(date: Date, amount: number) {
  const next = new Date(date);
  next.setDate(next.getDate() + amount);
  return next;
}
function monthStart(date: Date) {
  return new Date(date.getFullYear(), date.getMonth(), 1);
}
function monthEnd(date: Date) {
  return new Date(date.getFullYear(), date.getMonth() + 1, 0);
}
function asDate(value: CalendarValue): Date | undefined {
  return value instanceof Date ? value : Array.isArray(value) ? value[0] : value?.start;
}
function valueDates(value: CalendarValue): Date[] {
  return value instanceof Date
    ? [value]
    : Array.isArray(value)
      ? value
      : value
        ? [value.start, ...(value.end ? [value.end] : [])]
        : [];
}
function isBetween(date: Date, start?: Date, end?: Date) {
  return Boolean(start && end && date >= startOfDay(start) && date <= startOfDay(end));
}

export const Calendar = withClassName(function Calendar({
  month: controlledMonth,
  value,
  defaultValue = null,
  mode = "single",
  minDate,
  maxDate,
  disabledDate,
  firstDayOfWeek = 0,
  label,
  onChange,
  onMonthChange,
  className,
  style,
}: CalendarProps) {
  const libraryStrings = useStrings();
  label = label ?? libraryStrings("forms.calendar.calendar", "Calendar");
  const strings = useStrings();
  const locale = useLocale();
  const direction = useDirection();
  const initialMonth = asDate(value ?? defaultValue) ?? new Date();
  const [internalMonth, setInternalMonth] = useState(monthStart(initialMonth));
  const [internalValue, setInternalValue] = useState<CalendarValue>(defaultValue);
  const [activeIndex, setActiveIndex] = useState(0);
  const currentMonth = monthStart(controlledMonth ?? internalMonth);
  const selectedValue = value === undefined ? internalValue : value;
  const formatter = useMemo(
    () => new Intl.DateTimeFormat(locale, { month: "long", year: "numeric" }),
    [locale],
  );
  const dayFormatter = useMemo(
    () => new Intl.DateTimeFormat(locale, { weekday: "short" }),
    [locale],
  );
  const fullFormatter = useMemo(
    () => new Intl.DateTimeFormat(locale, { dateStyle: "full" }),
    [locale],
  );
  const days = useMemo(() => {
    const first = monthStart(currentMonth);
    const offset = (first.getDay() - firstDayOfWeek + 7) % 7;
    return Array.from({ length: 42 }, (_, index) => addDays(first, index - offset));
  }, [currentMonth, firstDayOfWeek]);
  const refs = useMemo<RefObject<HTMLButtonElement>[]>(
    () => days.map(() => ({ current: null })),
    [days],
  );
  const onDayKeyDown = useRovingFocus(refs, activeIndex, setActiveIndex, {
    orientation: "both",
    loop: true,
  });
  const weeks = Array.from({ length: 6 }, (_, week) => days.slice(week * 7, week * 7 + 7));
  const selectedDates = valueDates(selectedValue);
  const selectedDate = asDate(selectedValue);
  const range =
    !Array.isArray(selectedValue) && selectedValue && !(selectedValue instanceof Date)
      ? selectedValue
      : undefined;
  const disabled = (date: Date) =>
    Boolean(
      (minDate && date < startOfDay(minDate)) ||
        (maxDate && date > startOfDay(maxDate)) ||
        disabledDate?.(date),
    );
  const updateMonth = (offset: number) => {
    const next = new Date(currentMonth.getFullYear(), currentMonth.getMonth() + offset, 1);
    if (!controlledMonth) setInternalMonth(next);
    onMonthChange?.(next);
  };
  const selectDay = (day: Date) => {
    if (disabled(day)) return;
    const clean = startOfDay(day);
    let next: CalendarValue = clean;
    if (mode === "multiple")
      next = selectedDates.some((item) => sameDay(item, clean))
        ? selectedDates.filter((item) => !sameDay(item, clean))
        : [...selectedDates, clean];
    if (mode === "range")
      next =
        range?.start && !range.end
          ? clean < range.start
            ? { start: clean, end: range.start }
            : { start: range.start, end: clean }
          : { start: clean };
    if (mode === "week") {
      const start = addDays(clean, -((clean.getDay() - firstDayOfWeek + 7) % 7));
      next = { start, end: addDays(start, 6) };
    }
    if (mode === "month") next = { start: monthStart(clean), end: monthEnd(clean) };
    if (mode === "single") next = clean;
    if (value === undefined) setInternalValue(next);
    onChange?.(next);
  };
  const weekdayLabels = Array.from({ length: 7 }, (_, index) =>
    dayFormatter.format(new Date(2026, 7, 1 + firstDayOfWeek + index)),
  );
  return (
    <section
      data-testid="forms.calendar"
      data-rcl-calendar
      className={className}
      style={style}
      aria-label={label}
      dir={direction}
    >
      <StyleSheet libraryId="react-component-library:Calendar" version="1.0.13" css={styles} />
      <header data-rcl-calendar-header>
        <div data-rcl-calendar-heading>
          <span data-rcl-calendar-month>{formatter.format(currentMonth)}</span>
          <span data-rcl-calendar-mode>
            {mode === "single" ? "Choose a date" : `Choose ${mode}`}
          </span>
        </div>
        <nav
          data-rcl-calendar-nav
          aria-label={strings("forms.calendar.calendar-navigation", "Calendar navigation")}
        >
          <button
            data-testid="forms.calendar"
            type="button"
            aria-label={strings("forms.calendar.previous-month", "Previous month")}
            onClick={() => updateMonth(-1)}
          >
            <span data-rcl-calendar-label aria-hidden="true">
              ‹
            </span>
          </button>
          <button
            data-testid="forms.calendar"
            type="button"
            aria-label={strings("forms.calendar.next-month", "Next month")}
            onClick={() => updateMonth(1)}
          >
            <span data-rcl-calendar-label aria-hidden="true">
              ›
            </span>
          </button>
        </nav>
      </header>
      <div data-rcl-calendar-grid role="grid" aria-label={formatter.format(currentMonth)}>
        <div data-rcl-calendar-weekdays role="row">
          {weekdayLabels.map((day, index) => (
            <span key={`${day}-${index}`} data-rcl-calendar-weekday role="columnheader">
              {day}
            </span>
          ))}
        </div>
        {weeks.map((week, weekIndex) => (
          <div key={dateKey(week[0] ?? currentMonth)} data-rcl-calendar-week role="row">
            {week.map((day, dayIndex) => {
              const index = weekIndex * 7 + dayIndex;
              const outside = day.getMonth() !== currentMonth.getMonth();
              const isSelected =
                mode === "multiple"
                  ? selectedDates.some((item) => sameDay(item, day))
                  : mode === "month"
                    ? day.getMonth() === asDate(selectedValue)?.getMonth() &&
                      day.getFullYear() === asDate(selectedValue)?.getFullYear()
                    : sameDay(asDate(selectedValue), day);
              const inRange =
                isBetween(day, range?.start, range?.end) ||
                (mode === "week" && isBetween(day, range?.start, range?.end));
              const edge = Boolean(
                (range?.start && sameDay(range.start, day)) ||
                  (range?.end && sameDay(range.end, day)),
              );
              return (
                <button
                  data-testid="forms.calendar"
                  key={dateKey(day)}
                  ref={refs[index]}
                  type="button"
                  role="gridcell"
                  aria-label={fullFormatter.format(day)}
                  aria-selected={isSelected || inRange}
                  data-rcl-calendar-day
                  data-outside={outside || undefined}
                  data-today={sameDay(day, new Date()) || undefined}
                  data-selected={isSelected || undefined}
                  data-in-range={inRange || undefined}
                  data-range-edge={edge || undefined}
                  disabled={disabled(day)}
                  tabIndex={index === activeIndex ? 0 : -1}
                  onFocus={() => setActiveIndex(index)}
                  onKeyDown={onDayKeyDown}
                  onClick={() => selectDay(day)}
                >
                  <span data-rcl-calendar-label aria-hidden="true">
                    {day.getDate()}
                  </span>
                </button>
              );
            })}
          </div>
        ))}
      </div>
      <footer data-rcl-calendar-footer>
        <span data-rcl-calendar-help>
          {selectedDates.length
            ? `${selectedDates.length} date${selectedDates.length === 1 ? "" : "s"} selected`
            : "No date selected"}
        </span>
        <span aria-live="polite">{selectedDate ? fullFormatter.format(selectedDate) : ""}</span>
      </footer>
    </section>
  );
});
