import type { PlanDayNutritionFit, PlanNutritionTargetFit } from "../../api/planning";
import { useTranslation } from "../../i18n";
import { nutrientName, unitName } from "./nutrients";
import "./coverage.css";

const dateLabel = new Intl.DateTimeFormat(undefined, { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" });

const statusLabel = {
  within_bounds: "Within configured bounds",
  outside_bounds: "Outside a configured bound",
  incomplete: "More evidence needed",
  required_conflict: "Required bound missed",
  historical: "Past plan",
};

function boundText(target: PlanNutritionTargetFit) {
  const unit = unitName(target.unit);
  if (target.lower === "unknown") return `At most ${target.upper} ${unit}`;
  if (target.upper === "unknown") return `At least ${target.lower} ${unit}`;
  return `${target.lower}–${target.upper} ${unit}`;
}

export function PlanNutritionReview({ days }: { days: PlanDayNutritionFit[] }) {
  const { t } = useTranslation();
  if (days.length === 0) return null;
  const blocked = days.some((day) => day.status === "required_conflict");
  const incomplete = days.some((day) => day.status === "incomplete");
  return (
    <section className="plan-nutrition-review" aria-label="Draft nutrition targets">
      <header>
        <h2>Daily nutrition targets</h2>
        {blocked
          ? <p>Review the required bounds before saving this draft. Adjust the meal choices or targets and generate a new draft.</p>
          : incomplete && <p>Some meals or nutrient values are missing. Known subtotals can still help you review this draft.</p>}
      </header>
      {days.map((day) => (
        <details key={day.date} open={days.length === 1 || undefined}>
          <summary>
            <strong>{dateLabel.format(new Date(`${day.date}T12:00:00Z`))}</strong>
            <span data-status={day.status}>{statusLabel[day.status]}</span>
          </summary>
          {day.searchLimited && day.status !== "within_bounds" && <p>The search tested a limited set of meal combinations.</p>}
          <ul className="plan-nutrition-targets">
            {day.targets.map((target, index) => (
              <li key={`${target.nutrientId}-${index}`}>
                <div><strong>{nutrientName(t, target.nutrientId)}</strong><span>{target.enforcement} · {boundText(target)}</span></div>
                <p>{target.known === "unknown" ? "No confirmed total" : `${target.complete ? "Total" : "Known subtotal"} ${target.known} ${unitName(target.unit)}`} · {target.reason}</p>
                {target.unresolved.length !== 0 && <details><summary>Missing evidence ({target.unresolved.length})</summary><ul>{target.unresolved.map((item, i) => <li key={`${item}-${i}`}>{item}</li>)}</ul></details>}
              </li>
            ))}
          </ul>
        </details>
      ))}
    </section>
  );
}
