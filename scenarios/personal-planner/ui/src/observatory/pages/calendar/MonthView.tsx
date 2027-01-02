import type { CSSProperties } from "react";
import { colorOf, fullness, monthCells, type CalItem, type DayLoad, type SourceOf } from "../../model/calendar";
import { dayName } from "../../model/format";
import { dayOfMonth, type IsoDate, type WeekStartDay } from "../../model/time";
import type { CalendarPrefs } from "../../state/preferences";
import { useOpenItem } from "./pieces";

const c = (value: string) => ({ ["--c" as string]: value }) as CSSProperties;

/** v4 `monthView`: a cell per day with its first date tag, planned work, events and FYI ticks. Pressing a day opens it. */
export function MonthView({ anchor, first, items, loads, prefs, sourceOf, today, onDay }: {
  anchor: IsoDate;
  /** The workspace's first day of the week. */
  first: WeekStartDay;
  items: readonly CalItem[];
  loads: ReadonlyMap<IsoDate, DayLoad> | undefined;
  prefs: CalendarPrefs;
  sourceOf: SourceOf;
  today: IsoDate;
  onDay: (date: IsoDate) => void;
}) {
  const open = useOpenItem();
  const cells = monthCells(items, anchor, prefs.lens, prefs.fyi, sourceOf, first);
  const item = (i: CalItem, color: string) => (
    <button type="button" key={i.id} className="e" style={c(color)} onClick={(e) => { e.stopPropagation(); open(i); }}><i /><span>{i.title}</span></button>
  );
  return (
    <div className="month rise" style={{ ["--i" as string]: 3 }}>
      {cells.slice(0, 7).map(({ date }) => <div key={date} className="mh">{dayName(date)}</div>)}
      {cells.map((cell) => {
        const load = loads?.get(cell.date);
        return (
          <div key={cell.date} className={`c${cell.inMonth ? "" : " out"}${cell.date === today ? " today" : ""}`} role="button" tabIndex={0}
            onClick={() => onDay(cell.date)} onKeyDown={(e) => { if (e.key === "Enter") onDay(cell.date); }}>
            <span className="n">{dayOfMonth(cell.date)}</span>
            {cell.tags.map((i) => item(i, colorOf(i, sourceOf)))}
            {cell.tasks.map((i) => item(i, colorOf(i, sourceOf)))}
            {cell.events.map((i) => item(i, colorOf(i, sourceOf)))}
            {cell.fyi.length ? (
              <div className="mfyi" title={cell.fyi.map((i) => i.title).join(", ")}>
                {cell.fyi.map((i) => <i key={i.id} style={c(colorOf(i, sourceOf))} />)}
              </div>
            ) : null}
            {prefs.fullness && cell.inMonth && load ? <div className="mcap"><span style={{ width: `${fullness(load) * 100}%` }} /></div> : null}
          </div>
        );
      })}
    </div>
  );
}
