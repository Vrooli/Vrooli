import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Link } from "react-router-dom";

import type { CoverageNutrient, CoverageSlice, DailyCoverage } from "../api/nutrition";
import { strings } from "../consts/strings";
import { i18n, useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";
import { listActivities } from "../api/activity";
import { useCaptureRevision } from "../layout/capture";
import { localDateString } from "../lib/dates";
import { Plate } from "./Plate";
import "./FuelCard.css";
import { NoochIcon } from "./icons";

/** The four secondary rows the card leads with, in reading order. Energy is the headline meter above them. */
const rowIds = ["protein", "carbohydrate", "fat", "fiber"] as const;
type RowId = (typeof rowIds)[number];

const rowColor: Record<RowId | "energy_kcal", string> = {
  energy_kcal: "var(--energy)",
  protein: "var(--protein)",
  carbohydrate: "var(--carbs)",
  fat: "var(--fat)",
  fiber: "var(--ink3)",
};

/** A coverage value may be the literal "unknown"; turn only real numbers into ones. */
function knownNumber(value: string | undefined): number | undefined {
  if (!value || value === "unknown") return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function nutrientOf(slice: CoverageSlice | undefined, id: string): CoverageNutrient | undefined {
  return slice?.nutrients.find((item) => item.nutrientId === id);
}

function EnergyCount({ value }: { value?: number }) {
  const [count, setCount] = useState(value);
  useEffect(() => {
    if (!value || typeof window.matchMedia !== "function" || !window.matchMedia("(prefers-reduced-motion: no-preference)").matches) {
      setCount(value);
      return;
    }
    const start = performance.now();
    let frame: number;
    const step = (now: number) => {
      const progress = Math.min(1, Math.max(0, (now - start) / 700));
      setCount(Math.round(value * (1 - (1 - progress) ** 3)));
      if (progress < 1) frame = requestAnimationFrame(step);
    };
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [value]);
  if (value === undefined) return <span className="num" style={{ fontSize: 52 }}>—</span>;
  return <span className="num" style={{ fontSize: 52 }}>
    <span aria-hidden="true">{formatNumber(count ?? value)}</span>
    <span className="sr-only">{formatNumber(value)} {i18n.t(strings.today.fuel.energy)}</span>
  </span>;
}

type MeterProps = {
  /** Amount already logged/eaten. */
  eat: number;
  /** Full amount the plan lands at (drawn as the lighter bar behind `eat`). */
  total: number;
  /** Scale ceiling; every bar is a percentage of this. */
  max: number;
  goal?: number;
  band?: [number, number];
  color: string;
  height: number;
};

export function Meter({ eat, total, max, goal, band, color, height }: MeterProps) {
  const pct = (value: number) => `${Math.max(0, Math.min(100, (value / max) * 100)).toFixed(2)}%`;
  const bandWidth = band ? Math.max(0, Math.min(100, ((band[1] - band[0]) / max) * 100)) : 0;
  return (
    <div className="meter" style={{ "--mc": color, "--mh": `${height}px` } as CSSProperties} aria-hidden="true">
      {band && <i className="m-band" style={{ left: pct(band[0]), width: `${bandWidth.toFixed(2)}%` }} />}
      <i className="m-plan" style={{ width: pct(total) }} />
      <i className="m-eat" style={{ width: pct(eat) }} />
      {goal !== undefined && <i className="m-goal" style={{ left: `calc(${pct(goal)} - 1px)` }} />}
    </div>
  );
}

export type FuelMeal = {
  recipeId: string;
  name: string;
  time?: string;
  eaten: boolean;
  nutrients: Record<string, number | undefined>;
  onOpen?: () => void;
};

export type FuelCardProps = {
  workspaceId?: string;
  day?: DailyCoverage;
  meals?: readonly FuelMeal[];
  className?: string;
  onMovement?: () => void;
};

type FuelId = RowId | "energy_kcal";
const label = (value?: number) => value === undefined ? "—" : formatNumber(Math.round(value));

// Empty routine slots appear in coverage as gaps even before there is food.
// Only a meal, intake, or nutrition source can establish a missing measurement.
function hasEvidence(slice?: CoverageSlice) {
  return Boolean(slice?.contributions.length || slice?.nutrients.some(item =>
    item.sources.length || knownNumber(item.known) !== undefined));
}

function readAmount(day: DailyCoverage | undefined, id: FuelId, meals: readonly FuelMeal[]) {
  const recorded = nutrientOf(day?.recorded, id);
  const planned = nutrientOf(day?.planned, id);
  const expected = nutrientOf(day?.expected, id);
  const target = planned?.targets[0] ?? expected?.targets[0] ?? recorded?.targets[0];
  const lower = knownNumber(target?.lower);
  const upper = knownNumber(target?.upper);
  const goal = lower !== undefined && upper !== undefined ? (lower + upper) / 2 : lower ?? upper;
  const band: [number, number] | undefined = lower !== undefined && upper !== undefined ? [lower, upper] : undefined;
  // No contributors means nothing was logged. A logged meal without usable evidence is different.
  const logged = hasEvidence(day?.recorded) || day?.mealIntakes.length || day?.preparedIntakes.length || meals.some(meal => meal.eaten);
  const hasFood = logged || meals.length || hasEvidence(day?.planned) || hasEvidence(day?.expected);
  const eat = knownNumber(recorded?.known) ?? (logged ? undefined : 0);
  const total = knownNumber(expected?.known) ?? knownNumber(planned?.known) ?? (hasFood ? undefined : 0);
  const max = Math.max(1, eat ?? 0, total ?? 0, upper ?? 0, (goal ?? 0) * (id === "energy_kcal" ? 1.18 : 1.2));
  return { id, eat, total, goal, lower, upper, band, max, recorded, planned, expected };
}

function useActivities(workspaceId?: string, date?: string) {
  const revision = useCaptureRevision("activity");
  const [history, setHistory] = useState<Awaited<ReturnType<typeof listActivities>>>([]);
  useEffect(() => {
    if (!workspaceId || !date) return;
    let active = true;
    void listActivities(workspaceId, date).then(entries => {
      if (active) setHistory(entries);
    }).catch(() => { if (active) setHistory([]); });
    return () => { active = false; };
  }, [workspaceId, date, revision]);
  return history.filter(entry => entry.date === date);
}

export function FuelCard({ workspaceId, day, meals = [], className, onMovement }: FuelCardProps) {
  const { t } = useTranslation();
  const copy = strings.today.fuel;
  const activities = useActivities(workspaceId, onMovement ? day?.date ?? localDateString() : undefined);
  const burned = activities.reduce((sum, entry) => sum + (knownNumber(entry.energyKcal) ?? 0), 0);
  const energy = readAmount(day, "energy_kcal", meals);
  const rows = rowIds.map(id => ({ ...readAmount(day, id, meals), id }));
  const tracked = (day?.planned?.nutrients ?? []).filter(item => item.unit === "mg" || item.unit === "ug");
  const covered = tracked.filter(item => item.complete && item.targets.length && item.targets.every(target => target.status === "pass")).length;
  const incomplete = meals.some(meal => Object.keys(meal.nutrients).length > 0 && meal.nutrients.energy_kcal === undefined)
    || energy.eat === undefined || (meals.length > 0 && energy.total === undefined);
  const [popover, setPopover] = useState<{ id: FuelId; anchor: HTMLElement }>();
  const dialog = useRef<HTMLDialogElement>(null);
  const selected = popover && readAmount(day, popover.id, meals);
  function trigger(id: FuelId) {
    return {
      "aria-haspopup": "dialog" as const,
      "aria-expanded": popover?.id === id,
      onClick: (event: React.MouseEvent<HTMLButtonElement>) => setPopover({ id, anchor: event.currentTarget }),
    };
  }
  useEffect(() => {
    const element = dialog.current;
    if (!popover || !element) return;
    element.showModal();
    const position = () => {
      const anchor = popover.anchor.getBoundingClientRect();
      element.style.left = `${Math.max(8, Math.min(anchor.left, innerWidth - element.offsetWidth - 8))}px`;
      element.style.top = `${Math.max(8, Math.min(anchor.bottom + 5, innerHeight - element.offsetHeight - 8))}px`;
    };
    position();
    window.addEventListener("resize", position);
    return () => {
      window.removeEventListener("resize", position);
      element.close();
      popover.anchor.focus({ preventScroll: true });
    };
  }, [popover]);
  const difference = selected?.total !== undefined && selected.goal !== undefined ? selected.total - selected.goal : undefined;
  const inside = selected?.total !== undefined && selected.goal !== undefined &&
    (selected.lower === undefined || selected.total >= selected.lower) &&
    (selected.upper === undefined || selected.total <= selected.upper);
  const unit = selected?.id === "energy_kcal" ? "kcal" : "g";
  const sources = [...new Set([...(selected?.recorded?.sources ?? []), ...(selected?.planned?.sources ?? [])].map(source => source.label).filter(Boolean))];

  return (
    <section className={`card pad fuel rise${className ? ` ${className}` : ""}`} data-testid="today-fuel-card">
      <div className="row between">
        <span className="sec">{t(copy.heading)}</span>
        <Link className="lnk sm" to="/nutrition#nutrition-targets">{t(copy.targets)} <NoochIcon name="chevr" size={14} /></Link>
      </div>
      <button type="button" className="fuel-k" {...trigger("energy_kcal")}>
        <EnergyCount value={energy.eat === undefined ? undefined : Math.round(energy.eat)} />
        <span className="col" style={{ gap: 1, paddingBottom: 5 }}>
          <span className="sm" style={{ fontWeight: 650 }}>
            {energy.goal !== undefined ? t(copy.eatenOf, { goal: label(energy.goal) }) : t(copy.energy)}
          </span>
          {energy.total !== undefined && <span className="sm mut">{t(copy.landsAt, { value: label(energy.total) })}</span>}
        </span>
      </button>
      <button type="button" className="fuel-m" aria-label={t(copy.energy)} {...trigger("energy_kcal")}>
        <Meter
          eat={energy.eat ?? 0}
          total={energy.total ?? 0}
          max={energy.max}
          goal={energy.goal}
          band={energy.band}
          color={rowColor.energy_kcal}
          height={16}
        />
        <span className="fuel-key xs mut">
          <span><i className="k-e" />{t(copy.keyEaten)}</span>
          <span><i className="k-p" />{t(copy.keyPlanned)}</span>
          {incomplete && <span><i className="k-u" />{t(copy.keyUnknown)}</span>}
          {energy.band && <span><i className="k-g" />{t(copy.keyRange)}</span>}
        </span>
        {incomplete && <span className="xs" style={{ display: "block", marginTop: 8, color: "var(--warn)", fontWeight: 650 }}>{t(copy.unknown)}</span>}
      </button>
      <div className="col" style={{ gap: 2, marginTop: 6 }}>
        {rows.map((row) => (
          <button key={row.id} type="button" className="fuelrow" aria-label={t(copy[row.id])} {...trigger(row.id)}>
            <span className="row" style={{ gap: 7 }}>
              <i className="dot" style={{ color: rowColor[row.id] }} />
              <span className="sm" style={{ fontWeight: 650 }}>{t(copy[row.id])}</span>
            </span>
            <Meter eat={row.eat ?? 0} total={row.total ?? 0} max={row.max} goal={row.goal} color={rowColor[row.id]} height={8} />
            <span className="sm tnum" style={{ display: "inline-flex", justifyContent: "flex-end", gap: 4 }}>
              <b>{label(row.eat)}</b>
              <span className="mut">{row.goal !== undefined ? t(copy.rowOf, { goal: formatNumber(Math.round(row.goal)) }) : t(copy.rowUnit)}</span>
            </span>
          </button>
        ))}
      </div>
      {onMovement && <button type="button" className="fuel-burn quiet" onClick={onMovement}>
        <NoochIcon name="bolt" size={16} />
        <span className="sm">{activities.length ? <>{t(strings.layout.movement.title)} · {burned ? t(strings.layout.capture.kcal, { amount: label(burned) }) : activities.length}</> : t(strings.layout.movement.cta)}</span>
        <NoochIcon name="chevr" size={15} />
      </button>}
      <Link className="fuel-foot" to="/nutrition#nutrition-micros">
        <NoochIcon name="leaf" size={17} />
        <span className="sm">{tracked.length ? t(copy.micros, { covered: formatNumber(covered), total: formatNumber(tracked.length) }) : t(strings.nutritionPage.moreNutrients)}</span>
        <NoochIcon name="chevr" size={15} />
      </Link>
      {selected && <dialog ref={dialog} className="fuel-pop"
        aria-label={t(selected.id === "energy_kcal" ? copy.energy : copy[selected.id])}
        onCancel={() => setPopover(undefined)}
        onPointerDown={event => { if (event.target === dialog.current) setPopover(undefined); }}>
        <div>
          <header>
            {t(selected.id === "energy_kcal" ? copy.energy : copy[selected.id])} · {t(strings.layout.nav.today)}
            <button type="button" className="ib" aria-label={t(strings.layout.close)} onClick={() => setPopover(undefined)}>
              <NoochIcon name="x" size={16} />
            </button>
          </header>
          {meals.map((meal, i) => {
            const content = <>
              <Plate seed={meal.recipeId} name={meal.name} size={30} state={meal.eaten ? "eaten" : "full"} />
              <span>{meal.name}<small>{meal.eaten ? t(copy.keyEaten) : t(strings.nutritionPage.planned)} {meal.time}</small></span>
              <b className="tnum">{label(meal.nutrients[selected.id])}</b>
            </>;
            const key = meal.recipeId + String(i);
            return meal.onOpen ? <button key={key} type="button" className="fuel-item" onClick={() => {
              setPopover(undefined);
              meal.onOpen?.();
            }}>{content}</button> : <div key={key} className="fuel-item">{content}</div>;
          })}
          {!meals.length && sources.map(source => <div key={source} className="fuel-item">
            <NoochIcon name="plus" size={15} /><span>{source}</span>
          </div>)}
          <div className="fuel-item">
            <span>{t(copy.keyEaten)}</span><b>{label(selected.eat)} {unit}</b>
          </div>
          {selected.id === "energy_kcal" && activities.map(entry => <div key={entry.id} className="fuel-item">
            <NoochIcon name="bolt" size={16} /><span>{entry.description}</span>
            {entry.energyKcal && <b>+{entry.energyKcal}</b>}
          </div>)}
          <div className="fuel-item fuel-total">
            <span>{t(strings.nutritionPage.expected)} <b>{label(selected.total)} {unit}</b>
              {selected.goal !== undefined && <small>{t(copy.targets)} · {selected.band
                ? selected.band.map(value => formatNumber(value)).join("–") : formatNumber(selected.goal)} {unit}</small>}
            </span>
            {difference !== undefined && <span className={inside ? "chip ok" : "chip warn"}>
              {difference >= 0 ? "+" : "−"}{label(Math.abs(difference))} {unit}
            </span>}
          </div>
          {incomplete && <p className="xs mut">{t(copy.unknown)}</p>}
          {selected.id === "energy_kcal" && onMovement && <button className="fuel-item" type="button"
            onClick={() => { setPopover(undefined); onMovement(); }}>
            <NoochIcon name="bolt" size={20} /><span>{t(strings.layout.movement.log)}<small>{t(strings.layout.movement.cta)}</small></span>
          </button>}
        </div>
      </dialog>}
    </section>
  );
}
