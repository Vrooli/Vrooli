import type { CSSProperties } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { colorOf, dateTagsOn, dayColumn, dimmed, type CalItem } from "../../model/calendar";
import { dayName } from "../../model/format";
import { dayOfMonth, hm } from "../../model/time";
import { useOverlays } from "../../state/overlays";
import { Icon } from "../../ui/Icon";
import { DateTags, DayLoadBar, GhostBlocks, span, TimeBlock, useOpenItem } from "./pieces";
import { pressable } from "./useCalendar";
import { usePick, type GridProps } from "./WeekView";

const copy = strings.observatory.calendar;
const LANE_WIDTH = 200;

/** v4 `dayView`: one taller column, with "Just so you know" in a side lane (a list on phone). */
export function DayView({ days, items, loads, range, perHour, prefs, sourceOf, today, now, phone }: GridProps & { phone: boolean }) {
  const { t } = useTranslation();
  const { ghost } = useOverlays();
  const open = useOpenItem();
  const pick = usePick(range, perHour);
  const d = days[0] ?? today;
  const [sH, eH] = range;
  const y = (m: number) => ((m - sH * 60) / 60) * perHour;
  const height = (eH - sH) * perHour;
  const col = dayColumn(items, d, range, sourceOf);
  const fyiAll = [...col.before, ...col.fyi, ...col.after];
  const showLane = prefs.lens !== "me" && prefs.fyi !== "hidden";
  const dim: CSSProperties = dimmed(prefs.lens) ? { opacity: 0.28 } : {};
  const hours = Array.from({ length: eH - sH }, (_, i) => sH + i);

  return (
    <>
      <div className="glass week rise" style={{ ["--i" as string]: 3 }}>
        <div className="week-head" style={{ gridTemplateColumns: "1fr" }}>
          <div className={d === today ? "today" : ""} style={{ display: "flex", gap: 18, alignItems: "flex-end" }}>
            <div><span>{dayName(d)}</span><span className="dn">{dayOfMonth(d)}</span></div>
            <div style={{ flex: 1, maxWidth: 340 }}>{prefs.fullness ? <DayLoadBar load={loads?.get(d)} /> : null}</div>
            <div style={{ flex: 1 }}><DateTags tags={dateTagsOn(items, d, prefs.lens, sourceOf)} sourceOf={sourceOf} /></div>
          </div>
        </div>
        <div className="dayview" style={{ gridTemplateColumns: showLane && !phone ? `minmax(0,1fr) ${LANE_WIDTH}px` : "1fr" }}>
          <div>
            {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- picking is a pointer gesture; the place drawer lists the same times as buttons */}
            <div style={{ position: "relative", height, cursor: pick ? "crosshair" : undefined }} onClick={pick ? (e) => pick(d, e) : undefined}>
              {hours.map((h, i) => (
                <div key={h} className="hline" style={{ position: "absolute", left: 0, right: 0, top: i * perHour, borderTop: "1px solid var(--border-soft)" }}>
                  <span style={{ position: "absolute", left: 8, top: -8, fontSize: 10.5, color: "var(--faint)" }}>{hm(h * 60)}</span>
                </div>
              ))}
              {col.blocks.map((b) => {
                const top = y(Math.max(b.start, sH * 60)) + 1;
                const h = Math.max(18, y(Math.min(b.end, eH * 60)) - top - 2);
                const place: CSSProperties = { left: `calc(56px + (100% - 66px) * ${b.lane / b.lanes})`, width: `calc((100% - 66px) / ${b.lanes} - 4px)`, ...(b.kind === "ev" ? dim : {}) };
                return <TimeBlock key={`${b.item.id}:${b.start}`} item={b.item} kind={b.kind} top={top} height={h} place={place} color={colorOf(b.item, sourceOf)} from={b.fromPreviousDay} showTime={b.kind !== "ev" || h >= 34} timeText={span(b.item)} />;
              })}
              {ghost ? <GhostBlocks date={d} title={ghost.title} blocks={ghost.blocks} top={y} perHour={perHour} place={{ left: 56, right: 10 }} longTime={false} /> : null}
              {d === today ? <div className="wnow" style={{ top: y(now), left: 48 }} /> : null}
            </div>
          </div>
          {showLane && !phone ? (
            <div className="lane">
              <div className="lane-h"><Icon name="cpu" size={12} /> {t(copy.fyiLane)}</div>
              <div style={{ position: "relative", height }}>
                {col.fyi.map((s) => {
                  const top = y(Math.max(s.start, sH * 60));
                  return (
                    <div key={`${s.item.id}:${s.start}`} className="lb" style={{ top, height: Math.max(24, y(Math.min(s.end, eH * 60)) - top), ["--c" as string]: colorOf(s.item, sourceOf) }} {...pressable(() => open(s.item))}>
                      <b>{s.item.title}</b><span className="faint">{span(s.item)}</span>
                    </div>
                  );
                })}
                {col.before.length + col.after.length ? (
                  <div style={{ position: "absolute", left: 8, right: 8, top: 6, display: "grid", gap: 4 }}>
                    {[...col.before, ...col.after].map((s) => (
                      <div key={`${s.item.id}:${s.start}`} className="edge" style={{ position: "relative", left: 0, right: 0, ["--c" as string]: colorOf(s.item, sourceOf) }} {...pressable(() => open(s.item))}>
                        {s.start < sH * 60 ? "↑" : "↓"} {s.item.title} {hm(s.item.start)}
                      </div>
                    ))}
                  </div>
                ) : null}
              </div>
            </div>
          ) : null}
        </div>
      </div>
      {showLane && phone && fyiAll.length ? <PhoneLane items={fyiAll.map((s) => s.item)} sourceOf={sourceOf} /> : null}
    </>
  );
}

function PhoneLane({ items, sourceOf }: { items: readonly CalItem[]; sourceOf: GridProps["sourceOf"] }) {
  const { t } = useTranslation();
  const open = useOpenItem();
  return (
    <div className="glass" style={{ padding: "12px 14px", marginTop: 12 }}>
      <div className="label"><Icon name="cpu" size={11} /> {t(copy.fyiLane)}</div>
      {items.map((item) => (
        <button type="button" key={item.id} className="pres" style={{ width: "100%", border: 0, background: "none", textAlign: "start" }} onClick={() => open(item)}>
          <span style={{ width: 8, height: 8, borderRadius: "50%", background: colorOf(item, sourceOf) }} />
          <span style={{ flex: 1 }}>{item.title}</span>
          <small>{span(item)}</small>
        </button>
      ))}
    </div>
  );
}
