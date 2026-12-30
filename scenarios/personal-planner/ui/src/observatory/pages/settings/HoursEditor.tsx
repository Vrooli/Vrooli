import { Fragment, useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent } from "react";
import { Trans } from "react-i18next";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useDraftGuard } from "../../data/liveChanges";
import { dur } from "../../model/format";
import {
  HOURS_TRACK, anchorOf, copyMondayToWeekdays, dayAt, defaultWeekHours, editDay, keyDirection, openDayAt, pullNearestEnd,
  roundToStep, snapEdge, spanLength, stepDay, trackPercent, weeklySummary, type DayHours, type HoursEdit, type WeekHours,
} from "../../model/hours";
import { hm } from "../../model/time";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";
import { WEEKDAYS, weekdayLabel } from "./labels";

const copy = strings.observatory.settings.hours;
/** Hour labels over the track: every three hours on desktop, every six on phone. */
const AXIS = { desktop: [360, 540, 720, 900, 1080, 1260], phone: [360, 720, 1080] } as const;
/** Fallback daylight when the sun never sets or rises (polar days). */
const DAYLIGHT = { rise: 420, set: 1020 } as const;
/** Matches the CSS `hshrink` animation. */
const SHRINK_MS = 230;
const KEY_BUBBLE_MS = 900;
const NARROW_SPAN = 200;

type Drag = { day: number; mode: HoursEdit; grab: number };
type Bubble = { x: number; y: number; title: string; length: string; guide: boolean; match: boolean };

export type HoursEditorProps = {
  week: WeekHours;
  bufferMinutes: number;
  /** Monday = 0. */
  todayIndex: number;
  /** Minutes after midnight, for the "now" line on today's track. */
  now: number;
  sunrise: number | null;
  sunset: number | null;
  phone: boolean;
  /** Calm or reduced motion: no shrink animation before a day turns off. */
  still: boolean;
  onCommit: (week: WeekHours) => void;
};

/**
 * "Your hours": one bar per weekday on a 05:00–23:00 track tinted by today's
 * daylight. Drag an end to resize, the middle to move, press an off day to
 * open it, press empty track to pull the nearer end there. Ends snap to 15
 * minutes and to other days' ends. Every finished gesture commits the week.
 */
export function HoursEditor({ week: saved, bufferMinutes, todayIndex, now, sunrise, sunset, phone, still, onCommit }: HoursEditorProps) {
  const { t } = useTranslation();
  const toast = useToast();
  const grid = useRef<HTMLDivElement>(null);
  const [week, setWeek] = useState<WeekHours>(saved);
  const live = useRef(week);
  live.current = week;
  const [drag, setDrag] = useState<Drag | null>(null);
  useDraftGuard(drag !== null);
  const [bubble, setBubble] = useState<Bubble | null>(null);
  const [grown, setGrown] = useState<ReadonlySet<number>>(new Set());
  const [shrinking, setShrinking] = useState<ReadonlySet<number>>(new Set());
  const keyTimer = useRef<number>();

  // The saved week wins whenever no gesture is in flight. Off days keep the
  // span they had here, so turning one back on restores it.
  useEffect(() => {
    if (!drag) setWeek((prev) => saved.map((h, i) => {
      const kept = prev[i];
      return h.on || !kept ? h : { ...h, start: kept.start, end: kept.end };
    }));
  }, [saved, drag]);
  useEffect(() => () => window.clearTimeout(keyTimer.current), []);

  const name = (i: number) => weekdayLabel(i, "long");
  const commit = (next: WeekHours) => { setWeek(next); onCommit(next); };
  const setDay = (i: number, h: DayHours) => {
    const next = live.current.map((d, j) => (j === i ? h : d));
    live.current = next;
    setWeek(next);
    return next;
  };

  const minuteAt = (track: Element, clientX: number) => {
    const r = track.getBoundingClientRect();
    return HOURS_TRACK.min + Math.max(0, Math.min(1, (clientX - r.left) / r.width)) * (HOURS_TRACK.max - HOURS_TRACK.min);
  };
  const say = (h: DayHours, mode: HoursEdit) =>
    mode === "start" ? t(copy.startsAt, { time: hm(h.start) }) : mode === "end" ? t(copy.endsAt, { time: hm(h.end) }) : `${hm(h.start)}–${hm(h.end)}`;
  const place = (track: Element, h: DayHours, mode: HoursEdit, guide: boolean, match: boolean) => {
    const g = grid.current?.getBoundingClientRect();
    const r = track.getBoundingClientRect();
    if (!g) return;
    const x = r.left - g.left + ((anchorOf(h, mode) - HOURS_TRACK.min) / (HOURS_TRACK.max - HOURS_TRACK.min)) * r.width;
    setBubble({ x, y: r.top - g.top, title: say(h, mode), length: dur(h.end - h.start), guide, match });
  };

  const onPointerDown = (i: number) => (e: PointerEvent<HTMLDivElement>) => {
    if (e.button > 0) return;
    const track = e.currentTarget;
    const h = dayAt(live.current, i);
    const at = minuteAt(track, e.clientX);
    if (!h.on) {
      setGrown((s) => new Set(s).add(i));
      commit(setDay(i, openDayAt(h, at)));
      return;
    }
    const target = e.target as Element;
    const handle = target.closest<HTMLElement>("[data-hh]");
    let mode: HoursEdit;
    let grab = 0;
    let current = h;
    if (handle) mode = handle.dataset.hh === "s" ? "start" : "end";
    else if (target.closest(".hspan")) { mode = "move"; grab = at - h.start; }
    else {
      const pulled = pullNearestEnd(live.current, i, at);
      mode = pulled.mode;
      current = dayAt(setDay(i, pulled.hours), i);
    }
    e.preventDefault();
    track.setPointerCapture(e.pointerId);
    setDrag({ day: i, mode, grab });
    place(track, current, mode, mode !== "move", false);
  };

  const onPointerMove = (i: number) => (e: PointerEvent<HTMLDivElement>) => {
    if (!drag || drag.day !== i) return;
    const raw = minuteAt(e.currentTarget, e.clientX);
    let value: number;
    let match = false;
    if (drag.mode === "move") value = roundToStep(raw - drag.grab);
    else ({ value, matched: match } = snapEdge(raw, live.current, i));
    const h = dayAt(setDay(i, editDay(dayAt(live.current, i), drag.mode, value)), i);
    place(e.currentTarget, h, drag.mode, drag.mode !== "move", match);
  };

  const onPointerUp = () => {
    if (!drag) return;
    setDrag(null);
    setBubble(null);
    onCommit(live.current);
  };

  const onKeyDown = (i: number) => (e: KeyboardEvent<HTMLDivElement>) => {
    const h = dayAt(live.current, i);
    const direction = keyDirection(e.key);
    if (!h.on || !direction) return;
    e.preventDefault();
    const handle = (e.target as Element).closest<HTMLElement>("[data-hh]");
    const mode: HoursEdit = handle ? (handle.dataset.hh === "s" ? "start" : "end") : "move";
    const next = setDay(i, stepDay(h, mode, direction, e.shiftKey));
    onCommit(next);
    place(e.currentTarget, dayAt(next, i), mode, false, false);
    window.clearTimeout(keyTimer.current);
    keyTimer.current = window.setTimeout(() => setBubble(null), KEY_BUBBLE_MS);
  };

  const toggleDay = (i: number) => {
    const h = dayAt(live.current, i);
    if (!h.on) {
      setGrown((s) => new Set(s).add(i));
      commit(setDay(i, { ...h, on: true }));
      return;
    }
    setGrown((s) => { const n = new Set(s); n.delete(i); return n; });
    if (!still) {
      setShrinking((s) => new Set(s).add(i));
      window.setTimeout(() => setShrinking((s) => { const n = new Set(s); n.delete(i); return n; }), SHRINK_MS);
    }
    commit(setDay(i, { ...h, on: false }));
  };

  const copyMonday = () => {
    const before = live.current;
    const next = copyMondayToWeekdays(before);
    setGrown((s) => new Set([...s, ...next.flatMap((h, i) => (h.on && !dayAt(before, i).on ? [i] : []))]));
    commit(next);
    const m = dayAt(next, 0);
    toast(m.on ? t(copy.copied, { start: hm(m.start), end: hm(m.end) }) : t(copy.copiedOff));
  };

  const reset = () => {
    const before = live.current;
    const next = defaultWeekHours();
    setGrown((s) => new Set([...s, ...next.flatMap((h, i) => (h.on && !dayAt(before, i).on ? [i] : []))]));
    commit(next);
    toast(t(copy.resetDone));
  };

  const rise = sunrise ?? DAYLIGHT.rise;
  const set = sunset ?? DAYLIGHT.set;
  const axis = phone ? AXIS.phone : AXIS.desktop;
  const gridStyle = { "--rise": trackPercent(rise), "--set": trackPercent(set) } as CSSProperties;

  return (
    <>
      <div className="label">{t(copy.label)}</div>
      <div className="muted" style={{ fontSize: 13, margin: "4px 0 14px" }}>{t(copy.intro)}</div>
      <div className={`hrs${drag ? " drag" : ""}`} id="hrs" ref={grid} style={gridStyle}>
        <span />
        <div className="hrs-axis">
          {axis.map((m) => <em key={m} style={{ left: trackPercent(m) }}>{phone ? String(m / 60).padStart(2, "0") : hm(m)}</em>)}
          <i className="sunm" style={{ left: trackPercent(rise) }} title={t(copy.sunrise)}><Icon name="sun" size={11} /></i>
          <i className="sunm" style={{ left: trackPercent(set) }} title={t(copy.sunset)}><Icon name="moon" size={11} /></i>
        </div>
        <span />
        {week.map((h, i) => {
          const today = i === todayIndex;
          const showSpan = h.on || shrinking.has(i);
          const isLive = drag?.day === i;
          return (
            <Fragment key={WEEKDAYS[i]}>
              <button
                type="button"
                className={`hday${h.on ? " on" : ""}${today ? " today" : ""}`}
                data-hday={i}
                aria-pressed={h.on}
                aria-label={t(h.on ? copy.dayOn : copy.dayOff, { day: name(i) })}
                onClick={() => toggleDay(i)}
              >
                {weekdayLabel(i, "short")}
                {today ? <small>{t(copy.today)}</small> : null}
              </button>
              <div
                role="presentation"
                className={`htrack${showSpan ? "" : " off"}${isLive ? " live" : ""}`}
                data-htrack={i}
                data-mode={isLive ? { start: "s", end: "e", move: "move" }[drag.mode] : undefined}
                onPointerDown={onPointerDown(i)}
                onPointerMove={onPointerMove(i)}
                onPointerUp={onPointerUp}
                onPointerCancel={onPointerUp}
                onKeyDown={onKeyDown(i)}
              >
                {today ? <span className="hnow" style={{ left: trackPercent(now) }} /> : null}
                {showSpan ? <Span day={name(i)} h={h} grow={grown.has(i)} shrink={shrinking.has(i)} /> : <span className="hoff">{t(copy.off)}</span>}
              </div>
              <b className="htot" data-htot={i}>{h.on ? dur(spanLength(h)) : "—"}</b>
            </Fragment>
          );
        })}
        <span
          className={`hguide${bubble?.guide ? " on" : ""}${bubble?.match ? " match" : ""}`}
          style={bubble ? { left: bubble.x } : undefined}
          aria-hidden="true"
        />
        <div className={`hbub${bubble ? " on" : ""}`} style={bubble ? { left: bubble.x, top: bubble.y } : undefined} aria-hidden="true">
          <b>{bubble?.title}</b><small>{bubble?.length}</small>
        </div>
      </div>
      <div className="row hrs-acts">
        <button type="button" className="btn sm" onClick={copyMonday}><Icon name="undo" size={13} />{t(copy.copyMonday)}</button>
        <button type="button" className="btn sm ghost" onClick={reset}>{t(copy.reset)}</button>
        <span className="faint" style={{ fontSize: 12, marginLeft: "auto" }}>{t(copy.keys)}</span>
      </div>
      <div className="card hsum" id="hsum"><Summary week={week} bufferMinutes={bufferMinutes} todayIndex={todayIndex} /></div>
    </>
  );
}

function Span({ day, h, grow, shrink }: { day: string; h: DayHours; grow: boolean; shrink: boolean }) {
  const { t } = useTranslation();
  const range = `${hm(h.start)}–${hm(h.end)}`;
  const handle = (k: "s" | "e", v: number) => (
    <span
      className={`hh ${k}`}
      data-hh={k}
      tabIndex={0}
      role="slider"
      aria-label={t(k === "s" ? copy.startOf : copy.endOf, { day })}
      aria-valuemin={HOURS_TRACK.min}
      aria-valuemax={HOURS_TRACK.max}
      aria-valuenow={v}
      aria-valuetext={hm(v)}
    />
  );
  return (
    <div
      className={`hspan${spanLength({ ...h, on: true }) < NARROW_SPAN ? " narrow" : ""}${grow ? " grow" : ""}${shrink ? " shrink" : ""}`}
      tabIndex={0}
      role="slider"
      aria-label={t(copy.span, { day, start: hm(h.start), end: hm(h.end) })}
      aria-valuemin={HOURS_TRACK.min}
      aria-valuemax={HOURS_TRACK.max}
      aria-valuenow={h.start}
      aria-valuetext={range}
      style={{ left: trackPercent(h.start), width: `calc(${trackPercent(h.end)} - ${trackPercent(h.start)})` }}
    >
      {handle("s", h.start)}
      <span className="hlab">{range}</span>
      {handle("e", h.end)}
    </div>
  );
}

function Summary({ week, bufferMinutes, todayIndex }: { week: WeekHours; bufferMinutes: number; todayIndex: number }) {
  const { t } = useTranslation();
  const { total, days, plannablePerDay } = weeklySummary(week, bufferMinutes);
  if (!days) return <>{t(copy.empty)}</>;
  const today = dayAt(week, todayIndex);
  const day = weekdayLabel(todayIndex, "long");
  return (
    <>
      <Trans
        i18nKey={copy.summary}
        values={{ total: dur(total), days: t(days === 1 ? copy.oneDay : copy.manyDays, { count: days }), buffer: dur(bufferMinutes), plan: dur(plannablePerDay) }}
        components={{ b: <b /> }}
      />
      <span className="faint" style={{ display: "block", marginTop: 4, fontSize: 12.5 }}>
        {today.on ? t(copy.todayRuns, { day, start: hm(today.start), end: hm(today.end) }) : t(copy.todayOff, { day })}
      </span>
    </>
  );
}
