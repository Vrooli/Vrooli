import { useRef } from "react";
import { Trans } from "react-i18next";
import { Link } from "react-router-dom";

import type { DailyCoverage } from "../../api/nutrition";
import type { PlanDraft } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { Meter } from "../../nooch/FuelCard";
import { NoochIcon } from "../../nooch/icons";
import { Plate } from "../../nooch/Plate";
import { useCoverage } from "../nutrition/useCoverage";
import "./todayWeekStrip.css";

function numberOf(value?: string) {
  return value?.trim() && Number.isFinite(Number(value)) ? Number(value) : undefined;
}

function dayEnergy(day: DailyCoverage | undefined, hasMeals: boolean) {
  const energy = (scope: "expected" | "recorded" | "planned") =>
    day?.[scope]?.nutrients.find(item => item.nutrientId === "energy_kcal");
  const recorded = energy("recorded");
  const planned = energy("planned");
  // Expected already includes intake and the remaining planned portions.
  const forecast = hasMeals ? energy("expected") ?? planned : recorded;
  const total = numberOf(forecast?.known);
  if (total === undefined || (!hasMeals && !total)) return undefined;
  const target = forecast?.targets[0] ?? planned?.targets[0];
  const upper = numberOf(target?.upper);
  const goal = numberOf(target?.lower) ?? upper;
  return { total, eat: numberOf(recorded?.known) ?? 0, goal, upper, complete: forecast?.complete };
}

type Props = {
  workspaceId: string;
  dates: string[];
  draft?: PlanDraft;
  state: "loading" | "ready" | "error";
  refresh: number;
  eatenSlots: ReadonlySet<string>;
  onRetry: () => void;
};

export function TodayWeekStrip({ workspaceId, dates, draft, state, refresh, eatenSlots, onRetry }: Props) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  const copy = strings.today.week;
  const coverage = useCoverage(workspaceId, dates[0] ?? "", dates[6] ?? "", draft, refresh, state === "ready");
  const meals = draft?.occurrences.filter(item => item.recipeId && dates.includes(item.date)) ?? [];
  const days = dates.map(date => {
    const items = meals.filter(item => item.date === date);
    const preview = items.find(item => item.slotName === "dinner") ?? items[0];
    const day = coverage.state === "ready" ? coverage.days.find(item => item.date === date) : undefined;
    return { date, preview, energy: dayEnergy(day, Boolean(preview)) };
  });
  const max = Math.max(1, ...days.flatMap(({ energy }) =>
    [energy?.total ?? 0, energy?.goal ?? 0, energy?.upper ?? 0])) * 1.15;
  const active = draft?.prep?.unknownMeals ? undefined : draft?.prep?.activeMinutes;
  return <section className="today-week-section card rise wstrip" aria-labelledby="today-week-heading">
    <header>
      <h2 className="d3" id="today-week-heading" ref={heading} tabIndex={-1}>{t(copy.heading)}</h2>
      {state === "ready" && meals.length > 0 && <span className="sm mut">
        <Trans t={t} i18nKey={strings.week.assignedMeals} count={meals.length}
          values={{ countText: formatNumber(meals.length) }} components={{ count: <strong /> }} />
        {active ? " · " + t(strings.recipe.activeMinutes, { minutes: formatNumber(active) }) : null}
      </span>}
      <Link className="lnk sm" to="/week">{t(copy.open)}<NoochIcon name="chevr" size={14} /></Link>
    </header>
    {state === "loading" && <p role="status" className="sm mut">{t(copy.loading)}</p>}
    {state === "error" && <div role="status" className="sm">
      <p>{t(copy.unavailable)}</p>
      <button type="button" className="lnk" onClick={() => { heading.current?.focus(); onRetry(); }}>{t(copy.retry)}</button>
    </div>}
    {state === "ready" && <ol className="ws-days" aria-label={t(copy.heading)}>
      {days.map(({ date, preview, energy }, index) => {
        const weekday = formatDate(new Date(date + "T12:00:00"), { weekday: "short" });
        const amount = energy && formatNumber(energy.total, { maximumFractionDigits: 0 });
        return <li key={date}>
          <Link className={index === 0 ? "ws-day on" : "ws-day"} to={`/week?range=day&date=${date}`}
            aria-label={t(copy.dayMeal, { day: weekday, meal: preview?.recipeName ?? t(copy.noMealLower) })}
            aria-describedby={energy ? "strip-kcal-" + date : undefined}>
            <span className="xs">{index === 0 ? t(strings.today.board.today) : weekday} <span className="mut2">{formatNumber(Number(date.slice(-2)))}</span></span>
            {preview ? <Plate seed={preview.recipeId} name={preview.recipeName} size={70}
              state={index === 0 && eatenSlots.has(preview.slotName ?? "meal") ? "eaten" : "full"} /> :
              <span className="ws-none"><NoochIcon name="plus" size={20} /></span>}
            <strong className="sm clip2">{preview?.recipeName ?? t(copy.noMeal)}</strong>
            {energy && <div className="ws-k">
              <Meter eat={energy.eat} total={energy.total} max={max} goal={energy.goal} height={5} color="var(--energy)" />
              <span className="xs mut tnum" aria-hidden="true">{!energy.complete && "≥"}{amount}</span>
              <span id={"strip-kcal-" + date} className="sr-only">{t(strings.layout.capture.kcal, { amount })}
                {!energy.complete && " · " + t(strings.nutritionPage.incompleteEvidence)}</span>
            </div>}
          </Link>
        </li>;
      })}
    </ol>}
  </section>;
}
