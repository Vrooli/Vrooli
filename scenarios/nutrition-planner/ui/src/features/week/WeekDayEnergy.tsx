import type { CoverageNutrient, DailyCoverage } from "../../api/nutrition";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { nutrientName, unitName } from "../nutrition/nutrients";

export function WeekDayEnergy({ day, energy, id }: { day: DailyCoverage; energy: CoverageNutrient; id: string }) {
  const { t } = useTranslation();
  const known = Number(energy.known);
  const amount = formatNumber(known, { maximumFractionDigits: 0 });
  const label = t(strings.layout.capture.kcal, { amount });
  return <>
    <span id={id} className="week-energy" data-warning={!energy.complete || energy.targets.some(target => target.status !== "pass") || undefined}>
      <span aria-hidden="true">{energy.complete ? amount : "≥" + amount}</span>
      <span className="sr-only">{label}{!energy.complete && " · " + t(strings.nutritionPage.incompleteEvidence)}</span>
    </span>
    {day.planned?.nutrients.filter(item => item.nutrientId === "energy_kcal" || item.nutrientId === "protein").map(item => {
      const target = item.targets[0];
      const goal = Number(target?.lower) > 0 ? Number(target?.lower) : Number(target?.upper);
      const value = Number(item.known);
      if (!item.complete || !item.known || !Number.isFinite(value) || !(goal > 0)) return null;
      const max = Math.max(goal * 1.2, Number(target?.upper) || 0);
      return <span key={item.nutrientId} className="week-day-meter" data-nutrient={item.nutrientId}
        title={nutrientName(t, item.nutrientId) + " · " + formatNumber(value) + " " + unitName(item.unit)} aria-hidden="true">
        <span style={{ inlineSize: `${Math.min(100, value / max * 100)}%` }} />
        <i style={{ insetInlineStart: `${goal / max * 100}%` }} />
      </span>;
    })}
  </>;
}
