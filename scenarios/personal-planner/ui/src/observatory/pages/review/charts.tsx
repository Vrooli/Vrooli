import { useRef, useState, type MouseEvent, type ReactNode } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatNumber } from "../../../i18n/format";
import { dayName, dur, monthDay } from "../../model/format";
import { DONUT, donutArcs, swarm, trend, weekChart, type DonutPart, type KindRow, type TrendPoint, type WeekDay } from "../../model/review";
import { useAppearance } from "../../state/appearance";

/**
 * Review's hand-drawn charts, element for element as v4 draws them; the
 * geometry is model/review.ts. Each chart has one hover tooltip (`.ctip`).
 */

const copy = strings.observatory.review.charts;
type Tip = { content: ReactNode; left: number; top: number } | null;

/** Positions a tooltip inside its chart, clamped to the chart's width (v4 offsets). */
function useTip() {
  const wrap = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<Tip>(null);
  const show = (e: MouseEvent, content: ReactNode, place: (r: DOMRect, w: DOMRect) => { left: number; top: number }) => {
    const w = wrap.current?.getBoundingClientRect();
    if (!w) return;
    setTip({ content, ...place(e.currentTarget.getBoundingClientRect(), w) });
  };
  const view = <div className={`ctip glass strong${tip ? " on" : ""}`} style={tip ? { left: tip.left, top: tip.top } : undefined}>{tip?.content}</div>;
  return { wrap, show, hide: () => setTip(null), view };
}

export const ratioText = (v: number) => `${formatNumber(v, { maximumFractionDigits: 2 })}×`;
const hoursAxis = (minutes: number) => minutes / 60;

/* ------------------------------------------------------------ week chart */

export function WeekChart({ days, average }: { days: readonly WeekDay[]; average: number | null }) {
  const { t } = useTranslation();
  const { device } = useAppearance();
  const c = weekChart(days, device, average);
  const tip = useTip();
  const label = (d: WeekDay) => (d.today ? t(copy.soFar, { day: dayName(d.date) }) : dayName(d.date));
  const breakdown = (d: WeekDay) => {
    const done = d.focus + d.logged;
    const over = done > d.planned;
    return (
      <>
        <b>{label(d)}</b>
        <div className="row" style={{ justifyContent: "space-between", marginTop: 4 }}><span className="muted">{t(copy.planned)}</span><b>{dur(d.planned)}</b></div>
        <div className="row" style={{ justifyContent: "space-between" }}><span className="muted">{t(copy.focus)}</span><b>{dur(d.focus)}</b></div>
        <div className="row" style={{ justifyContent: "space-between" }}><span className="muted">{t(copy.logged)}</span><b>{dur(d.logged)}</b></div>
        <div style={{ marginTop: 4, color: over ? "var(--warning)" : "var(--success)" }}>
          {over ? t(copy.overPlan, { d: dur(done - d.planned) }) : d.planned ? t(copy.ofPlan, { pct: Math.round((done / d.planned) * 100) }) : t(copy.unplanned)}
        </div>
      </>
    );
  };
  return (
    <div className="chart" ref={tip.wrap}>
      <svg viewBox={`0 0 ${c.w} ${c.h}`} role="img" aria-label={t(copy.weekLabel)}>
        {c.grid.map((g) => (
          <g key={g.minutes}>
            <line className="gridl" x1={c.left} x2={c.w - 6} y1={g.y} y2={g.y} />
            <text className="axis" x={c.left - 8} y={g.y + 4} textAnchor="end">{t(strings.observatory.duration.hours, { h: hoursAxis(g.minutes) })}</text>
          </g>
        ))}
        {c.bars.map((b, i) => {
          const d = b.day;
          return (
            <g
              key={b.date}
              className="barg"
              style={{ ["--i" as string]: i }}
              onMouseEnter={(e) => tip.show(e, breakdown(d), (r, w) => ({ left: Math.min(w.width - 180, Math.max(0, r.left - w.left + r.width / 2 - 85)), top: 0 }))}
              onMouseLeave={tip.hide}
            >
              <rect className="hit" x={b.hit.x} y={b.hit.y} width={b.hit.w} height={b.hit.h} rx={12} />
              <rect className="bar-p gr" x={b.planned.x} y={b.planned.y} width={b.planned.w} height={b.planned.h} rx={12} />
              <g className="gr">
                <rect className="bar-d" x={b.done.x} y={b.done.y} width={b.done.w} height={b.done.h} rx={9} style={b.today ? { opacity: 0.75 } : undefined} />
                <rect x={b.done.x} y={b.focusMark} width={b.done.w} height={2} rx={1} style={{ fill: "var(--on-primary)", opacity: 0.35 }} />
                {b.over ? <rect className="bar-o" x={b.over.x} y={b.over.y} width={b.over.w} height={b.over.h} rx={9} /> : null}
              </g>
              {b.doneMinutes > 0 ? <text className="vlabel" x={b.cx} y={b.labelY} textAnchor="middle">{dur(b.doneMinutes)}</text> : null}
              <text className="axis" x={b.cx} y={c.axisY} textAnchor="middle" style={b.today ? { fill: "var(--primary)", fontWeight: 700 } : undefined}>{label(d)}</text>
            </g>
          );
        })}
        {c.avg ? (
          <>
            <line className="avg" x1={c.left} x2={c.w - 6} y1={c.avg.y} y2={c.avg.y} />
            <text x={c.w - 8} y={c.avg.y - 6} textAnchor="end" style={{ fill: "var(--accent)", fontSize: 10.5, fontWeight: 700 }}>{t(copy.avg, { d: dur(c.avg.minutes) })}</text>
          </>
        ) : null}
      </svg>
      {tip.view}
    </div>
  );
}

/* ----------------------------------------------------------------- donut */

export type LabelledPart = DonutPart & { label: string };

/** "Where the time went": arcs by minutes with the week's total in the middle. */
export function Donut({ parts }: { parts: readonly LabelledPart[] }) {
  const { t } = useTranslation();
  const { arcs, total } = donutArcs(parts);
  const mid = DONUT.size / 2;
  const labelOf = new Map(parts.map((p) => [p.key, p.label]));
  return (
    <div className="row" style={{ gap: 20, flexWrap: "wrap" }}>
      <svg viewBox={`0 0 ${DONUT.size} ${DONUT.size}`} style={{ width: 150, height: 150, flex: "none" }} role="img" aria-label={t(copy.donutLabel, { d: dur(total) })}>
        {arcs.map((a) => (
          <circle
            key={a.key}
            cx={mid} cy={mid} r={DONUT.r} fill="none"
            style={{ stroke: a.color, filter: `drop-shadow(0 0 4px color-mix(in srgb,${a.color} 50%,transparent))` }}
            strokeWidth={DONUT.stroke} strokeDasharray={a.dash} strokeDashoffset={a.offset} strokeLinecap="round" transform={`rotate(-90 ${mid} ${mid})`}
          >
            <title>{labelOf.get(a.key)}</title>
          </circle>
        ))}
        <text x={mid} y={78} textAnchor="middle" style={{ fontFamily: "var(--serif)", fontSize: 26, fill: "var(--fg)" }}>{dur(total).replace(" ", "")}</text>
        <text x={mid} y={96} textAnchor="middle" style={{ fontSize: 10, fill: "var(--muted)", letterSpacing: ".1em" }}>{t(copy.thisWeekCaps)}</text>
      </svg>
      <div style={{ flex: 1, minWidth: 160, display: "grid", gap: 7 }}>
        {parts.map((p) => (
          <div key={p.key} className="row" style={{ fontSize: 13.5, gap: 8 }}>
            <i style={{ width: 10, height: 10, borderRadius: 3, background: p.color, boxShadow: `0 0 8px ${p.color}` }} />
            <span style={{ flex: 1 }}>{p.label}</span>
            <b style={{ fontWeight: 600 }}>{dur(p.minutes)}</b>
          </div>
        ))}
      </div>
    </div>
  );
}

/* ----------------------------------------------------------------- swarm */

const TONE_FILL = { over: "var(--primary)", under: "var(--accent)", close: "var(--success)" } as const;

/** "How long things really take": one lane per kind, a dot per finished task. */
export function Swarm({ rows, tolerance, kindLabel }: { rows: readonly KindRow[]; tolerance: number; kindLabel: (kind: string) => string }) {
  const { t } = useTranslation();
  const s = swarm(rows, tolerance);
  const tip = useTip();
  const bottom = s.h - 26;
  return (
    <div className="chart" ref={tip.wrap}>
      <svg viewBox={`0 0 ${s.w} ${s.h}`} className="swarm" role="img" aria-label={t(copy.swarmLabel)}>
        <rect className="zone" x={s.zone.x} y={0} width={s.zone.w} height={bottom} rx={6} />
        {s.ticks.map((tk) => <text key={tk.value} className="axis" x={tk.x} y={s.h - 8} textAnchor="middle">{ratioText(tk.value)}</text>)}
        <line className="ideal" x1={s.ideal} x2={s.ideal} y1={0} y2={bottom} />
        {s.rows.map((row) => (
          <g key={row.kind}>
            <text className="lane-l" x={0} y={row.cy + 4} style={{ fill: "var(--fg)", fontSize: 13 }}>{kindLabel(row.kind)}</text>
            <text x={0} y={row.cy + 19} style={{ fill: "var(--faint)", fontSize: 10.5 }}>{t(row.count === 1 ? copy.tasksOne : copy.tasks, { n: row.count })}</text>
            <rect className="iqr" x={row.iqr.x} y={row.cy - 13} width={row.iqr.w} height={26} rx={13} />
            {row.dots.map((d) => (
              <circle
                key={d.id}
                className="dot"
                cx={d.cx} cy={d.cy} r={4}
                style={{ fill: TONE_FILL[d.tone], opacity: 0.9, animation: "pagein .5s var(--out) both", animationDelay: `${d.delay}ms` }}
                onMouseEnter={(e) => tip.show(e, t(copy.dot, { title: d.title, ratio: ratioText(d.ratio) }), (r, w) => ({ left: Math.min(w.width - 200, Math.max(0, r.left - w.left - 80)), top: r.top - w.top - 44 }))}
                onMouseLeave={tip.hide}
              />
            ))}
            <path className="med" d={`M${row.median.x} ${row.cy - 9} l6 9 l-6 9 l-6 -9z`} />
            <text x={row.median.x} y={row.cy - 15} textAnchor="middle" style={{ fill: "var(--fg)", fontSize: 11.5, fontWeight: 700 }}>{ratioText(row.median.value)}</text>
          </g>
        ))}
      </svg>
      {tip.view}
    </div>
  );
}

/* ----------------------------------------------------------------- trend */

/** "Estimates within ±20%" by week, with a crosshair on hover. */
export function Trend({ points, tolerancePct }: { points: readonly TrendPoint[]; tolerancePct: number }) {
  const { t } = useTranslation();
  const g = trend(points);
  const tip = useTip();
  const [cross, setCross] = useState<number | null>(null);
  const last = g.points.at(-1);
  return (
    <div className="chart trend" ref={tip.wrap}>
      <svg viewBox={`0 0 ${g.w} ${g.h}`} role="img" aria-label={t(copy.trendLabel, { tol: tolerancePct })}>
        {g.grid.map((l) => (
          <g key={l.pct}>
            <line className="gridl" x1={8} x2={g.w - 12} y1={l.y} y2={l.y} />
            <text className="axis" x={g.w - 12} y={l.y - 3} textAnchor="end">{l.pct}%</text>
          </g>
        ))}
        {g.area ? <path className="area" d={g.area} /> : null}
        {g.line ? <path className="line" d={g.line} /> : null}
        {last ? (
          <>
            <circle className="endring" cx={last.x} cy={last.y} r={5} />
            <circle className="endpt" cx={last.x} cy={last.y} r={4.5} />
          </>
        ) : null}
        {g.points.map((p) => (
          <g
            key={p.week}
            onMouseEnter={(e) => {
              setCross(p.x);
              tip.show(e, <><b>{t(copy.weekOf, { date: monthDay(p.week) })}</b><div>{t(copy.within, { pct: p.pct, tol: tolerancePct })}</div></>, (r, w) => ({ left: Math.min(w.width - 170, Math.max(0, r.left - w.left - 60)), top: -10 }));
            }}
            onMouseLeave={() => { setCross(null); tip.hide(); }}
          >
            <rect x={p.x - 22} y={0} width={44} height={g.h} fill="transparent" />
            <text className="axis" x={p.x} y={g.h - 6} textAnchor="middle">{p.label ? monthDay(p.week) : ""}</text>
          </g>
        ))}
        <line className="cross" x1={cross ?? 0} x2={cross ?? 0} y1={g.top} y2={g.bottom} style={{ opacity: cross === null ? 0 : 1 }} />
      </svg>
      {tip.view}
    </div>
  );
}
