import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatDate } from "../../../i18n/format";
import { useToSchedule } from "../../data/calendar";
import { daysWithOpenWork, OWN_SOURCES, type CalItem } from "../../model/calendar";
import { dur, monthDay, monthName } from "../../model/format";
import { dayOfMonth, monthGrid, sameMonth, toDate, weekOf, type IsoDate, type WeekStartDay } from "../../model/time";
import { useOverlays } from "../../state/overlays";
import { pressable, useSources } from "./useCalendar";

const copy = strings.observatory.calendar;

/** v4 `miniMonth`: the anchor's month, today filled, the visible week tinted, a dot on days with open work. */
export function MiniMonth({ anchor, first, today, items, onDay }: { anchor: IsoDate; first: WeekStartDay; today: IsoDate; items: readonly CalItem[]; onDay: (d: IsoDate) => void }) {
  const cells = monthGrid(anchor, first);
  const week = new Set(weekOf(anchor, first));
  const work = daysWithOpenWork(items);
  return (
    <div className="glass minimonth rise" style={{ ["--i" as string]: 2 }}>
      <div className="row">
        <b style={{ fontFamily: "var(--serif)", fontWeight: 400, fontSize: 17 }}>{monthName(anchor)}</b>
        <span className="spacer" />
        <span className="faint" style={{ fontSize: 12 }}>{formatDate(toDate(anchor), { year: "numeric" })}</span>
      </div>
      <div className="mm">
        {cells.slice(0, 7).map((d) => <b key={d}>{formatDate(toDate(d), { weekday: "narrow" })}</b>)}
        {cells.map((d) => (
          <button type="button" key={d} onClick={() => onDay(d)}
            className={`${d === today ? "td" : week.has(d) ? "wk" : ""}${sameMonth(d, anchor) ? "" : " out"}`.trim()}>
            {dayOfMonth(d)}
            {work.has(d) && d !== today ? <i /> : null}
          </button>
        ))}
      </div>
    </div>
  );
}

/** v4 `tray`: decided work with no day yet. Pressing one opens the schedule drawer. */
export function Tray({ today }: { today: IsoDate }) {
  const { t } = useTranslation();
  const { openDrawer } = useOverlays();
  const { rows } = useToSchedule(today);
  // Unscheduled work is Planner's own task list, so it wears that source's colour.
  const color = useSources().sourceOf(OWN_SOURCES.tasks)?.color;
  return (
    <div className="glass tray rise" style={{ ["--i" as string]: 3 }}>
      <div className="row" style={{ padding: "0 6px 6px" }}><span className="label">{t(copy.toSchedule, { n: rows.length })}</span></div>
      {rows.map((w) => (
        <div key={w.id} className="item" {...pressable(() => openDrawer({ kind: "place", id: w.id }))}>
          <span style={{ width: 8, height: 8, borderRadius: "50%", background: color, margin: "0 3px" }} />
          <div className="tt">
            <span className="ti">{w.title}</span>
            <div className="meta">
              {w.estimate > 0 ? <span className="chip">{dur(w.estimate)}</span> : null}
              {w.dueDate ? <span className="chip">{t(copy.due, { date: monthDay(w.dueDate) })}</span> : null}
            </div>
          </div>
        </div>
      ))}
      <div className="faint" style={{ fontSize: 12, padding: "8px 8px 2px" }}>{t(rows.length ? copy.pickOne : copy.nothingToSchedule)}</div>
    </div>
  );
}
