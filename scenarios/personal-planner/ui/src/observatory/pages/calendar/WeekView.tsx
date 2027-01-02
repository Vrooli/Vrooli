import type { CSSProperties, MouseEvent } from "react";
import { colorOf, dateTagsOn, dayColumn, dimmed, fyiMode, type CalItem, type DayLoad, type HourRange, type SourceOf } from "../../model/calendar";
import { dayName } from "../../model/format";
import { dayOfMonth, hm, weekdayIndex, type IsoDate } from "../../model/time";
import { useOverlays } from "../../state/overlays";
import type { CalendarPrefs } from "../../state/preferences";
import { DateTags, DayLoadBar, Edge, FyiMark, GhostBlocks, span, TimeBlock } from "./pieces";

export type GridProps = {
  days: readonly IsoDate[];
  items: readonly CalItem[];
  loads: ReadonlyMap<IsoDate, DayLoad> | undefined;
  range: HourRange;
  perHour: number;
  prefs: CalendarPrefs;
  sourceOf: SourceOf;
  today: IsoDate;
  now: number;
};

const PICK_STEP = 15;
/** The grid minute under a press inside a column, on a quarter hour. */
export function minuteAt(e: MouseEvent<HTMLElement>, range: HourRange, perHour: number): number {
  const y = e.clientY - e.currentTarget.getBoundingClientRect().top;
  return range[0] * 60 + Math.round(((y / perHour) * 60) / PICK_STEP) * PICK_STEP;
}

/** While "Pick on calendar" is on, a press on a column puts the preview there. */
export function usePick(range: HourRange, perHour: number) {
  const { ghost, setGhost } = useOverlays();
  if (!ghost?.picking) return null;
  const minutes = ghost.blocks.reduce((sum, b) => sum + b.minutes, 0);
  return (date: IsoDate, e: MouseEvent<HTMLElement>) => setGhost({ ...ghost, picking: false, blocks: [{ date, start: minuteAt(e, range, perHour), minutes }] });
}

/** v4 `weekView`: day headers with fullness and date tags, then the hour grid. */
export function WeekView({ days, items, loads, range, perHour, prefs, sourceOf, today, now }: GridProps) {
  const { ghost } = useOverlays();
  const pick = usePick(range, perHour);
  const [sH, eH] = range;
  const y = (m: number) => ((m - sH * 60) / 60) * perHour;
  const height = (eH - sH) * perHour;
  const cols = `48px repeat(${days.length},minmax(0,1fr))`;
  const lens = prefs.lens;
  const mode = fyiMode(lens, prefs.fyi);
  const dim: CSSProperties = dimmed(lens) ? { opacity: 0.28 } : {};
  const hours = Array.from({ length: eH - sH }, (_, i) => sH + i);

  return (
    <div className="glass week rise" style={{ ["--i" as string]: 3 }}>
      <div className="week-head" style={{ gridTemplateColumns: cols }}>
        <div />
        {days.map((d) => (
          <div key={d} className={d === today ? "today" : ""}>
            <span>{dayName(d)}</span><span className="dn">{dayOfMonth(d)}</span>
            {prefs.fullness ? <DayLoadBar load={loads?.get(d)} /> : null}
            <DateTags tags={dateTagsOn(items, d, lens, sourceOf)} sourceOf={sourceOf} />
          </div>
        ))}
      </div>
      <div style={{ position: "relative" }}>
        <div className="week-body" style={{ gridTemplateColumns: cols, height }}>
          <div className="tcol">{hours.map((h, i) => <span key={h} style={{ top: i * perHour }}>{hm(h * 60)}</span>)}</div>
          {days.map((d) => {
            const col = dayColumn(items, d, range, sourceOf);
            const rightPad = mode === "lane" && col.hasFyi ? 12 : 3;
            const off = weekdayIndex(d) >= 5;
            return (
              // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- picking is a pointer gesture; the place drawer lists the same times as buttons
              <div key={d} className={`col${d === today ? " today" : ""}${off ? " off" : ""}`} onClick={pick ? (e) => pick(d, e) : undefined} style={pick ? { cursor: "crosshair" } : undefined}>
                {hours.map((h, i) => <div key={h} className="hline" style={{ top: i * perHour }} />)}
                {col.blocks.map((b) => {
                  const top = y(Math.max(b.start, sH * 60)) + 1;
                  const h = Math.max(16, y(Math.min(b.end, eH * 60)) - y(Math.max(b.start, sH * 60)) - 2);
                  const place: CSSProperties = { left: `calc(${(b.lane / b.lanes) * 100}% + 3px)`, width: `calc(${100 / b.lanes}% - ${rightPad + 3}px)`, ...dim };
                  const color = colorOf(b.item, sourceOf);
                  return <TimeBlock key={`${b.item.id}:${b.start}`} item={b.item} kind={b.kind} top={top} height={h} place={place} color={color} from={b.fromPreviousDay} showTime={h >= 34} timeText={span(b.item)} />;
                })}
                {mode !== "hidden" ? (
                  <>
                    {col.fyi.map((s) => {
                      const top = y(Math.max(s.start, sH * 60));
                      return <FyiMark key={`${s.item.id}:${s.start}`} item={s.item} top={top} height={Math.max(10, y(Math.min(s.end, eH * 60)) - top)} blocky={mode === "blocks"} color={colorOf(s.item, sourceOf)} />;
                    })}
                    <Edge items={col.before.map((s) => s.item)} direction="up" top={2} sourceOf={sourceOf} />
                    <Edge items={col.after.map((s) => s.item)} direction="down" top={height - 20} sourceOf={sourceOf} />
                  </>
                ) : null}
                {ghost ? <GhostBlocks date={d} title={ghost.title} blocks={ghost.blocks} top={y} perHour={perHour} place={{ left: 3, right: 3 }} longTime /> : null}
                {d === today && now > sH * 60 && now < eH * 60 ? <div className="wnow" style={{ top: y(now) }} /> : null}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
