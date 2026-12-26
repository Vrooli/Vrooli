import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { useMealCoverage } from "./useMealCoverage";
import { listIntakes, type DailyCoverage, type IntakeEvent } from "../../api/nutrition";
import { getRecipeRevision } from "../../api/recipes";
import type { PlanOccurrence, PrepTask } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { clockMinute, minuteClock } from "../../lib/dates";
import type { PlateIngredient } from "../../nooch/plate";
import { Plate } from "../../nooch/Plate";
import { NoochIcon } from "../../nooch/icons";
import { nutrientName } from "../nutrition/nutrients";
import "./timeline.css";

type Meal = { ingredients?: readonly PlateIngredient[]; item: PlanOccurrence; label: string; minute?: number; sortMinute: number; tasks?: PrepTask[] };
type Props = {
  workspaceId: string;
  date: string;
  now: number;
  day?: DailyCoverage;
  coverageState: "loading" | "error" | "ready";
  meals: Meal[];
  supplements: { name: string; times: string[]; id: string }[];
  fast?: { opens: number; closes: number };
  busy: boolean;
  openCapture?: () => void;
  openMeal: (item: PlanOccurrence) => void;
  toggle: (item: PlanOccurrence) => void;
};

function localMinute(at = new Date()) {
  return at.getHours() * 60 + at.getMinutes();
}

function stamp(minute: number, estimated = false) {
  const time = formatDate(new Date(2020, 0, 1, 0, minute), { hour: "numeric", ...(minute % 60 ? { minute: "2-digit" } : {}) }).toLocaleLowerCase();
  return <time dateTime={minuteClock(minute)}>{estimated && "≈"}{time}</time>;
}

function MealCalories({ workspaceId, recipeId, revision, quantity }: {
  workspaceId: string; recipeId: string; revision: bigint; quantity: string;
}) {
  const { t } = useTranslation();
  const data = useMealCoverage(workspaceId, recipeId, revision, quantity);
  const energy = data?.nutrients.find(n => n.nutrientId === "energy_kcal");
  if (!energy?.known || !energy.complete || !Number.isFinite(Number(energy.known))) return null;
  return <span className="sm tnum mut kc">{t(strings.today.board.factKcal, { value: formatNumber(Math.round(Number(energy.known))) })}</span>;
}

function RecordedMeal({ workspaceId, recipeId, revision, quantity, minute }: {
  workspaceId: string; recipeId: string; revision: bigint; quantity: string; minute?: number;
}) {
  const { t } = useTranslation();
  const { data } = useQuery({
    queryKey: ["recorded-recipe", workspaceId, recipeId, revision.toString()],
    queryFn: () => getRecipeRevision(workspaceId, recipeId, revision),
    enabled: Boolean(recipeId && revision > 0n), staleTime: Infinity, retry: false,
  });
  return <Link className="li done" to="/nutrition#nutrition-today">
    <span className="t-col">{minute !== undefined ? stamp(minute) : "—"}</span>
    <Plate seed={recipeId} name={data?.name} state="eaten" size={54} tick={false} />
    <span className="grow col">
      <span className="xs mut">{t(strings.nutritionPage.recorded)}</span>
      <span className="h clip">{data?.name || t(strings.today.board.eaten)}</span>
      <span className="sm mut">{t(Number(quantity) === 1 ? strings.week.portionOne : strings.week.portionOther, { amount: quantity })}</span>
    </span>
    <MealCalories workspaceId={workspaceId} recipeId={recipeId} revision={revision} quantity={quantity} />
  </Link>;
}

function activeLogs(events: IntakeEvent[], date: string) {
  const replaced = new Set(events.map(event => event.correctionOf).filter(Boolean));
  return events.filter(event => event.date === date && !replaced.has(event.id));
}

export function TodayTimeline({ workspaceId, date, now, day, coverageState, meals, supplements, fast, busy, openCapture, openMeal, toggle }: Props) {
  const { t } = useTranslation();
  const logs = useQuery({
    queryKey: ["today-intakes", workspaceId, date],
    queryFn: async () => activeLogs(await listIntakes(workspaceId), date),
    enabled: Boolean(workspaceId), retry: false,
  });
  const rows: { key: string; minute: number; content: ReactNode }[] = [];
  const prepared = day?.preparedIntakes ?? [];
  const reversed = new Set(prepared.map(entry => entry.correctionOf));
  const slots = new Set(meals.map(({ item }) => item.slotName ?? "meal"));
  const batches = prepared.filter(entry => !entry.correctionOf && !reversed.has(entry.id));
  for (const entry of [...(day?.mealIntakes ?? []), ...batches]) {
    if (slots.has(entry.slotName)) continue;
    const minute = "recordedAt" in entry ? localMinute(new Date(entry.recordedAt)) : entry.eatenMinute;
    const at = minute !== undefined && Number.isFinite(minute) ? minute : undefined;
    rows.push({ key: "receipt-" + ("id" in entry ? entry.id : entry.slotName), minute: at ?? 1440, content:
      <RecordedMeal workspaceId={workspaceId} recipeId={entry.recipeId} revision={entry.recipeRevision}
        minute={at} quantity={entry.quantity} /> });
  }
  for (const { item, ingredients, minute, sortMinute, label, tasks = [] } of meals) {
    const slot = item.slotName ?? "meal";
    const recorded = day?.mealIntakes.find(entry => entry.slotName === slot);
    const batch = batches.find(entry => entry.slotName === slot);
    const eaten = Boolean(recorded || batch);
    const batchMinute = batch && localMinute(new Date(batch.recordedAt));
    const at = recorded?.eatenMinute ?? (Number.isFinite(batchMinute) ? batchMinute : eaten ? undefined : minute);
    const timing = tasks.length && !eaten && !item.leftoverSourceDate ? t(strings.today.timing, {
      active: tasks.reduce((total, task) => total + task.activeMinutes, 0),
      elapsed: Math.max(...tasks.map(task => task.startMinute + task.activeMinutes + task.passiveMinutes))
        - Math.min(...tasks.map(task => task.startMinute)),
    }) : undefined;
    const revision = recorded?.recipeRevision ?? batch?.recipeRevision ?? BigInt(item.recipeRevision ?? 0);
    const recipeId = recorded?.recipeId ?? batch?.recipeId ?? item.recipeId;
    const sub = eaten ? strings.today.board.eaten : item.leftoverSourceDate ? strings.today.board.leftovers : strings.today.board.planned;
    rows.push({ key: "meal-" + slot, minute: at ?? sortMinute, content:
      <div className={`li${eaten ? " done" : ""}`}>
        <span className="t-col tnum">{at !== undefined ? stamp(at) : eaten ? "—" : stamp(sortMinute, true)}</span>
        <Plate seed={recipeId || item.recipeName || slot} name={item.recipeName} ingredients={ingredients} state={eaten ? "eaten" : "full"} size={54} tick={false} />
        <button type="button" className="grow col timeline-meal" disabled={!item.recipeId} onClick={() => openMeal(item)}>
          <span className="xs mut">{label}{item.locked && " · " + t(strings.today.swap.locked)}</span>
          <span className="h clip"><span className="strike">{item.recipeName || t(strings.today.day.openSlot)}</span></span>
          <span className="sm mut clip">{timing ?? t(recipeId !== item.recipeId ? strings.today.intake.previousMeal : sub)}</span>
        </button>
        <MealCalories workspaceId={workspaceId} recipeId={recipeId} revision={revision} quantity={recorded?.quantity ?? batch?.quantity ?? item.quantity ?? "1"} />
        {batch && !recorded ? <Link className="ib sm" to="/today?scope=recorded#today-nutrition" aria-label={t(strings.today.day.reviewPrepared)}><NoochIcon name="chevr" size={16} /></Link>
          : item.recipeId && item.recipeRevision && item.recipeRevision > 0
            ? <button type="button" className={`chk${eaten ? " on" : ""}`} aria-pressed={eaten}
                aria-label={`${eaten ? t(strings.today.intake.undoEaten) : t(strings.today.intake.ateThis)}: ${item.recipeName}`}
                disabled={busy || coverageState !== "ready"} onClick={() => toggle(item)}>
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5" /></svg>
              </button>
            : <span className="chip">{t(strings.today.day.openSlot)}</span>}
      </div> });
  }
  for (const entry of logs.data ?? []) {
    const minute = localMinute(new Date(entry.recordedAt));
    const named = entry.reason && entry.reason !== "user-recorded intake";
    rows.push({ key: "log-" + entry.id, minute: Number.isFinite(minute) ? minute : 1440, content:
      <Link to="/nutrition#intake-amount" className="li done">
        <span className="t-col">{Number.isFinite(minute) ? stamp(minute) : "—"}</span>
        <span className="glyph hatch"><NoochIcon name="plus" size={20} /></span>
        <span className="grow col">
          <span className="xs mut">{t(strings.nutritionPage.recorded)}</span>
          <span className="h clip">{named ? entry.reason : nutrientName(t, entry.nutrientId)}</span>
          <span className="sm mut">{entry.amount} {entry.unit}</span>
        </span>
        <NoochIcon name="chevr" size={16} />
      </Link> });
  }
  for (const supplement of supplements) {
    for (const time of supplement.times) {
      const minute = clockMinute(time);
      if (minute === undefined) continue;
      rows.push({ key: `supp-${supplement.id}-${time}`, minute, content:
        <Link className="li" to="/nutrition#nutrition-supplement-intake">
          <span className="t-col">{stamp(minute)}</span><span className="glyph"><NoochIcon name="pill" size={22} /></span>
          <span className="grow col"><span className="h clip">{supplement.name}</span><span className="sm mut">{t(strings.today.supplements.expectedToday)}</span></span>
          <NoochIcon name="chevr" size={16} />
        </Link> });
    }
  }
  if (fast) rows.push({ key: "fast", minute: fast.closes, content:
    <Link className="li fastrow" to="/nutrition#nutrition-fasting">
      <span className="t-col">{stamp(fast.closes)}</span><span className="glyph"><NoochIcon name="fast" size={22} /></span>
      <span className="grow col"><span className="h">{t(strings.today.board.fasting)}</span>
        <span className="sm mut">{stamp(fast.closes)} – {stamp(fast.opens)}</span></span>
    </Link> });
  const empty = !rows.length;
  rows.push({ key: "now", minute: now, content: <div className="nowline"><span className="tnum">{stamp(now)}</span><i /></div> });
  rows.sort((a, b) => a.minute - b.minute);
  return <section className="card daylist rise" aria-label={t(strings.today.board.today)}>
    <div className="row between">
      <h3 className="d3">{t(strings.today.board.today)}</h3>
      <button type="button" className="btn sm ghost" onClick={openCapture}><NoochIcon name="plus" size={16} />{t(strings.today.board.addAte)}</button>
    </div>
    <div className="timeline-body">
      {rows.map(row => <div key={row.key}>{row.content}</div>)}
      {empty && <p className="sm mut">{t(logs.isError || coverageState === "error" ? strings.today.day.nutrientsUnavailable
        : logs.isPending || coverageState === "loading" ? strings.today.day.loading
        : strings.weekNutritionDay.noIntake)}</p>}
    </div>
  </section>;
}
