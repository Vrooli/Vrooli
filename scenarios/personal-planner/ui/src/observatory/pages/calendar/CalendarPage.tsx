import { PortfolioLine } from "../../ui/PortfolioLine";
import { useHandoffDrawer } from "./handoff";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatDate, formatDateRange } from "../../../i18n/format";
import { fullness, hourHeight, spanOf, step, type CalView, type DayLoad } from "../../model/calendar";
import { monthName, weekdayLong } from "../../model/format";
import { dayOfMonth, toDate, weekOf, type IsoDate, type WeekStartDay } from "../../model/time";
import { usePreferences } from "../../state/preferences";
import { LoadError } from "../../ui/states";
import { DayView } from "./DayView";
import { MonthView } from "./MonthView";
import { MiniMonth, Tray } from "./Side";
import { Toolbar } from "./Toolbar";
import { useCalendarModel } from "./useCalendar";
import { WeekView } from "./WeekView";

const copy = strings.observatory.calendar;

/** Title and the small line beside it for the view (v4 `calendarScreen`). */
function heading(view: CalView, anchor: IsoDate, days: readonly IsoDate[]): [string, string] {
  const year = formatDate(toDate(anchor), { year: "numeric" });
  if (view === "month") return [monthName(anchor), year];
  if (view === "day") return [weekdayLong(anchor), formatDate(toDate(anchor), { month: "long", day: "numeric" })];
  const [first, last] = spanOf(days);
  return [formatDateRange(toDate(first), toDate(last), { month: "long", day: "numeric" }), year];
}

/** The plan desk: day, week or month over everything on the calendar, with the filters and drawers around it. */
export default function CalendarPage() {
  const { t } = useTranslation();
  const { prefs } = usePreferences();
  const cal = prefs.calendar;
  const { anchor, view, phone, first, go, today, now, sourceOf, feed, loads, items, days, range } = useCalendarModel();
  useHandoffDrawer();
  const [title, sub] = heading(view, anchor, days);
  const onDay = (d: IsoDate) => go({ day: d, view: !phone && view === "month" ? "day" : undefined });
  const gridProps = { days, items, loads, range, prefs: cal, sourceOf, today, now };
  const body = feed.isError
    ? <LoadError error={feed.error} onRetry={() => void feed.refetch()} />
    : view === "month"
      ? <MonthView anchor={anchor} first={first} items={items} loads={loads} prefs={cal} sourceOf={sourceOf} today={today} onDay={(d) => go({ day: d, view: "day" })} />
      : view === "day"
        ? <DayView {...gridProps} perHour={hourHeight(cal.density, true)} phone={phone} />
        : <WeekView {...gridProps} perHour={hourHeight(cal.density)} />;

  return (
    <>
      <div className="cal-head rise">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="kicker">{t(copy.kicker)}</div>
          <div className="cal-title">{title}<small>{sub}</small></div>
          {/* Says so only when Portfolio's date tags are old or unreadable; otherwise renders nothing (v4's header). */}
          <PortfolioLine notice={feed.data?.portfolio ?? null} />
        </div>
      </div>
      <Toolbar view={view} phone={phone} today={today} onStep={(dir) => go({ day: step(view, anchor, dir) })} onToday={onDay} onView={(v) => go({ view: v })} />
      {phone ? (
        <>
          <PhoneStrip anchor={anchor} first={first} loads={loads} onDay={(d) => go({ day: d, view: "day" })} />
          <div style={{ marginTop: 12 }}>{body}</div>
        </>
      ) : (
        <div className="cal-wrap">
          <div className="side">
            <MiniMonth anchor={anchor} first={first} today={today} items={feed.data?.items ?? []} onDay={onDay} />
            <Tray today={today} />
          </div>
          <div style={{ minWidth: 0 }}>{body}</div>
        </div>
      )}
    </>
  );
}

/** v4 phone day strip: the anchor's week, each day with a fullness tick. */
function PhoneStrip({ anchor, first, loads, onDay }: { anchor: IsoDate; first: WeekStartDay; loads: ReadonlyMap<IsoDate, DayLoad> | undefined; onDay: (d: IsoDate) => void }) {
  return (
    <div className="strip">
      {weekOf(anchor, first).map((d) => {
        const load = loads?.get(d);
        return (
          <button type="button" key={d} className={anchor === d ? "on" : ""} onClick={() => onDay(d)}>
            {formatDate(toDate(d), { weekday: "narrow" })}<b>{dayOfMonth(d)}</b>
            <i style={{ background: load && load.overBy > 0 ? "var(--warning)" : "var(--primary)", opacity: Math.min(1, (load ? fullness(load) : 0) + 0.15) }} />
          </button>
        );
      })}
    </div>
  );
}
