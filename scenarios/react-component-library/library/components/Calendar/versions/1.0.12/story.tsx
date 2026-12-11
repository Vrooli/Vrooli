import { Calendar, type CalendarProps, type CalendarValue } from "./Calendar";

type DateText = string;
type ValueText = DateText | DateText[] | { start: DateText; end?: DateText } | null;

type StoryArgs = Omit<
  CalendarProps,
  | "month"
  | "value"
  | "defaultValue"
  | "minDate"
  | "maxDate"
  | "disabledDate"
  | "onChange"
  | "onMonthChange"
  | "className"
  | "style"
> & {
  month?: DateText;
  defaultValue?: ValueText;
  minDate?: DateText;
  maxDate?: DateText;
};

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** Story args are JSON, so dates travel as `YYYY-MM-DD` and become local dates here. */
function toDate(text: DateText) {
  const [year = 1970, month = 1, day = 1] = text.split("-").map(Number);
  return new Date(year, month - 1, day);
}

function toValue(value: ValueText | undefined): CalendarValue | undefined {
  if (value === undefined || value === null) return value;
  if (typeof value === "string") return toDate(value);
  if (Array.isArray(value)) return value.map(toDate);
  return { start: toDate(value.start), end: value.end ? toDate(value.end) : undefined };
}

/** The calendar with every story arg applied; only the date arguments are converted. */
export function DatedCalendar({ args, log }: StoryProps) {
  const { month, defaultValue, minDate, maxDate, ...props } = args;
  return (
    <Calendar
      {...props}
      month={month ? toDate(month) : undefined}
      defaultValue={toValue(defaultValue)}
      minDate={minDate ? toDate(minDate) : undefined}
      maxDate={maxDate ? toDate(maxDate) : undefined}
      onChange={(value) => log("change", value)}
    />
  );
}
