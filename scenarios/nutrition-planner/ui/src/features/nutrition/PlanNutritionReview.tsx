import type { TFunction } from "i18next";
import type { PlanDayNutritionFit, PlanNutritionTargetFit } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { nutrientName, unitName } from "./nutrients";
import "./coverage.css";

const copy = strings.planNutritionReview;
const dateFormat = { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" } as const;

const statusLabel = {
  within_bounds: copy.withinBounds,
  outside_bounds: copy.outsideBounds,
  incomplete: copy.incomplete,
  required_conflict: copy.requiredConflict,
  historical: copy.historical,
};

const searchLabel = {
  timed_out: copy.searchTimedOutTitle,
  bounded: copy.searchBoundedTitle,
  infeasible: copy.searchInfeasibleTitle,
};

const searchExplanation = {
  timed_out: copy.searchTimedOut,
  bounded: copy.searchBounded,
  infeasible: copy.searchInfeasible,
};

function boundText(t: TFunction, target: PlanNutritionTargetFit) {
  const unit = unitName(target.unit);
  if (target.lower === "unknown" && target.upper === "unknown") return t(copy.noBounds);
  if (target.lower === "unknown") return t(copy.atMost, { amount: target.upper, unit });
  if (target.upper === "unknown") {
    return target.provenance.toLowerCase().includes("adequate intake")
      ? t(copy.adequateIntake, { amount: target.lower, unit })
      : t(copy.atLeast, { amount: target.lower, unit });
  }
  return t(copy.range, { lower: target.lower, upper: target.upper, unit });
}

function totalText(t: TFunction, target: PlanNutritionTargetFit) {
  if (target.known === "unknown") return t(copy.noTotal);
  return t(target.complete ? copy.total : copy.subtotal, { amount: target.known, unit: unitName(target.unit) });
}

export function PlanNutritionReview({ days }: { days: PlanDayNutritionFit[] }) {
  const { t } = useTranslation();
  if (days.length === 0) return null;
  const blocked = days.some((day) => day.status === "required_conflict");
  const incomplete = days.some((day) => day.status !== "historical" && day.targets.some((target) => !target.complete));
  return (
    <section className="plan-nutrition-review" aria-label={t(copy.region)}>
      <header>
        <h2>{t(copy.heading)}</h2>
        {blocked && <p>{t(copy.reviewRequired)}</p>}
        {incomplete && <p>{t(copy.reviewIncomplete)}</p>}
      </header>
      {days.map((day) => {
        const search = day.search;
        const noVerifiedFit = day.targets.some((target) => target.enforcement === "required" && target.status !== "pass");
        const outcome = noVerifiedFit ? search?.outcome : undefined;
        return (
          <details key={day.date} open={days.length === 1 || undefined}>
            <summary>
              <strong>{formatDate(new Date(`${day.date}T12:00:00Z`), dateFormat)}</strong>
              <span data-status={outcome ?? day.status}>{t(outcome ? searchLabel[outcome] : statusLabel[day.status])}</span>
            </summary>
            {outcome && <p>{t(searchExplanation[outcome])}</p>}
            {!search && day.searchLimited && day.status !== "within_bounds" && <p>{t(copy.searchLimited)}</p>}
            <ul className="plan-nutrition-targets">
              {day.targets.map((target, index) => (
                <li key={`${target.nutrientId}-${index}`}>
                  <div><strong>{nutrientName(t, target.nutrientId)}</strong><span>{target.enforcement === "required" ? t(copy.required) : target.enforcement === "preferred" ? t(copy.preferred) : target.enforcement} · {boundText(t, target)}</span></div>
                  <p>{totalText(t, target)} · {target.reason}</p>
                  {target.unresolved.length !== 0 && <details><summary>{t(copy.missingEvidence, { amount: target.unresolved.length })}</summary><ul>{target.unresolved.map((item, i) => <li key={`${item}-${i}`}>{item}</li>)}</ul></details>}
                </li>
              ))}
            </ul>
            {search && <details className="plan-nutrition-search">
              <summary>{t(copy.searchDetails)}</summary>
              {!outcome && <p>{t(searchLabel[search.outcome])}</p>}
              <p>{t(copy.searchLimits, { choices: search.choiceLimit, beam: search.beamWidth, seconds: search.seconds })}</p>
            </details>}
          </details>
        );
      })}
    </section>
  );
}
