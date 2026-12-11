import type { DailyCoverage } from "../../api/nutrition";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";
import { nutrientName, unitName } from "../nutrition/nutrients";

function amount(value: string | undefined) {
  if (!value || value === "unknown") return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? formatNumber(parsed, { maximumFractionDigits: 1 }) : undefined;
}

function targetFor(day: DailyCoverage, nutrientId: string) {
  return day.planned?.nutrients.find((item) => item.nutrientId === nutrientId);
}

function formatTarget(target: ReturnType<typeof targetFor>) {
  const bound = target?.targets[0];
  if (!target || !bound) return "—";
  const known = amount(target.known);
  const lower = amount(bound.lower);
  const upper = amount(bound.upper);
  if (!known) return "—";
  const unit = unitName(target.unit);
  const range = lower && upper && lower === upper ? lower : lower && upper ? `${lower}–${upper}` : lower ? `≥ ${lower}` : upper ? `≤ ${upper}` : undefined;
  return `${known} ${unit}${range ? ` / ${range} ${unit}` : ""}`;
}

function targetAttentionCount(day: DailyCoverage) {
  return new Set((day.planned?.nutrients ?? [])
    .filter((item) => !item.complete || item.targets.some((target) => target.status !== "pass"))
    .map((item) => item.nutrientId)).size;
}

function targetPasses(day: DailyCoverage, nutrientId: string) {
  const target = targetFor(day, nutrientId);
  return Boolean(target && target.complete && target.targets.length > 0 && target.targets.every((item) => item.status === "pass"));
}

export function SavedWeekNutrition({ days, onReview }: { days: DailyCoverage[]; onReview: () => void }) {
  const { t } = useTranslation();
  const copy = strings.week.savedNutrition;
  if (days.length === 0) return null;
  const priorityTargetsFit = days.every((day) => targetPasses(day, "energy_kcal") && targetPasses(day, "protein"));
  return <section
    className="saved-week-nutrition"
    aria-labelledby="saved-week-nutrition-heading"
    data-testid="week-nutrition-summary"
    data-priority-targets-fit={priorityTargetsFit ? "true" : "false"}
  >
    <header>
      <div>
        <h2 id="saved-week-nutrition-heading">{t(copy.heading)}</h2>
        <p>{t(copy.help)}</p>
      </div>
      <button type="button" onClick={onReview}>{t(copy.fullReview)}</button>
    </header>
    <div className="saved-week-nutrition-days" role="list">
      {days.map((day) => {
        const energy = targetFor(day, "energy_kcal");
        const protein = targetFor(day, "protein");
        const attention = targetAttentionCount(day);
        const date = formatDate(new Date(`${day.date}T12:00:00Z`), { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" });
        return <article key={day.date} role="listitem" data-needs-attention={attention > 0}>
          <h3>{date}</h3>
          <dl>
            <div><dt>{nutrientName(t, "energy_kcal")}</dt><dd>{formatTarget(energy)}</dd></div>
            <div><dt>{nutrientName(t, "protein")}</dt><dd>{formatTarget(protein)}</dd></div>
          </dl>
          <p>{attention ? t(copy.attention, { amount: formatNumber(attention) }) : t(copy.onTarget)}</p>
        </article>;
      })}
    </div>
  </section>;
}
