import type { CSSProperties } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { colorOf, isMissed, loadBars, type CalItem, type DayLoad, type SourceOf } from "../../model/calendar";
import { dur } from "../../model/format";
import { hm, type IsoDate } from "../../model/time";
import { useOverlays, type GhostBlock } from "../../state/overlays";
import { pressable } from "./useCalendar";

const copy = strings.observatory.calendar;
const cssVar = (name: string, value: string) => ({ [name]: value }) as CSSProperties;

/** Opens what a calendar item is: planned work opens its task, everything else the event drawer. */
export function useOpenItem() {
  const { openDrawer } = useOverlays();
  return (item: CalItem) => openDrawer(item.kind === "allocation" && item.workItemId ? { kind: "task", id: item.workItemId } : { kind: "event", id: item.id });
}

/** v4 `dayCap`: meetings, planned and buffer as shares of the day, and what is left. */
export function DayLoadBar({ load }: { load: DayLoad | undefined }) {
  const { t } = useTranslation();
  if (!load) return <><div className="dcap" /><div className="dcap-t">&nbsp;</div></>;
  const bars = loadBars(load);
  const over = load.overBy > 0;
  return (
    <>
      <div className="dcap">
        <span style={{ width: `${bars.meetings}%`, background: "var(--event-line)" }} />
        <span style={{ width: `${bars.planned}%`, background: "var(--primary)", animationDelay: ".15s" }} />
        <span style={{ width: `${bars.buffer}%`, background: "color-mix(in srgb,var(--muted) 40%,transparent)", animationDelay: ".3s" }} />
      </div>
      <div className="dcap-t" style={{ color: over ? "var(--warning)" : "var(--muted)" }}>
        {over ? t(copy.overBy, { d: dur(load.overBy) }) : t(copy.free, { d: dur(load.free) })}
      </div>
    </>
  );
}

/** v4 `alldayTags`: date-only items under the day's header. */
export function DateTags({ tags, sourceOf }: { tags: readonly CalItem[]; sourceOf: SourceOf }) {
  const open = useOpenItem();
  if (!tags.length) return null;
  return (
    <div className="dateonly">
      {tags.map((a) => (
        <button type="button" key={a.id} style={cssVar("--c", colorOf(a, sourceOf))} title={a.title} onClick={() => open(a)}>{a.title}</button>
      ))}
    </div>
  );
}

/** One block on a time grid (event, planned work or routine). */
export function TimeBlock({ item, kind, top, height, place, color, from, showTime, timeText }: {
  item: CalItem;
  kind: "ev" | "pl" | "rt";
  top: number;
  height: number;
  place: CSSProperties;
  color: string;
  from: boolean;
  showTime: boolean;
  timeText: string;
}) {
  const open = useOpenItem();
  const missed = isMissed(item);
  const { t } = useTranslation();
  return (
    <div className={`wb ${kind}${item.completed ? " done" : ""}${missed ? " missed" : ""}`} title={missed ? t(copy.missed) : undefined} style={{ top, height, ...place, ...cssVar("--c", color) }} {...pressable(() => open(item))}>
      <b>{from ? "↳ " : ""}{item.title}</b>
      {showTime ? <small>{timeText}</small> : null}
    </div>
  );
}

export const span = (item: CalItem) => `${hm(item.start)}–${hm(item.end)}`;

/** FYI marker in a week column: a thin hatched lane that opens on hover, or a full block. */
export function FyiMark({ item, top, height, blocky, color }: { item: CalItem; top: number; height: number; blocky: boolean; color: string }) {
  const open = useOpenItem();
  return (
    <div className={`fyi${blocky ? " blocky" : ""}`} style={{ top, height, ...cssVar("--c", color) }} title={blocky ? undefined : item.title} {...pressable(() => open(item))}>
      <span>{item.title}</span>
    </div>
  );
}

/** FYI items outside the visible hours, as one marker at the edge. */
export function Edge({ items, direction, top, sourceOf }: { items: readonly CalItem[]; direction: "up" | "down"; top: number; sourceOf: SourceOf }) {
  const { t } = useTranslation();
  const open = useOpenItem();
  const first = items[0];
  if (!first) return null;
  const label = items.length > 1 ? t(direction === "up" ? copy.overnight : copy.tonight, { n: items.length }) : first.title;
  return (
    <div className="edge" style={{ top, ...cssVar("--c", colorOf(first, sourceOf)) }} {...pressable(() => open(first))}>
      {direction === "up" ? "↑" : "↓"} {label}
    </div>
  );
}

/** The schedule preview's blocks on one day. */
export function GhostBlocks({ date, title, blocks, top, place, perHour, longTime }: {
  date: IsoDate;
  title: string;
  blocks: readonly GhostBlock[];
  top: (minute: number) => number;
  place: CSSProperties;
  perHour: number;
  longTime: boolean;
}) {
  const { t } = useTranslation();
  return (
    <>
      {blocks.filter((b) => b.date === date).map((b) => (
        <div key={b.start} className="wb ghost" style={{ top: top(b.start), height: (b.minutes / 60) * perHour, ...place }}>
          <b>{title}</b>
          <small>{longTime ? `${hm(b.start)}–${hm(b.start + b.minutes)}` : hm(b.start)} · {t(copy.preview)}</small>
        </div>
      ))}
    </>
  );
}
