import { Link } from "react-router-dom";
import type { CatalogRevision } from "../../api/catalog";
import type { MealIntake } from "../../api/nutrition";
import type { PlanOccurrence, PrepSlot } from "../../api/planning";
import type { SupplementSchedule } from "../../api/supplement";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatList } from "../../i18n/format";
import { scheduledSupplementNutrients } from "../../lib/supplementNutrition";
import { weekMealId, type WeekBatchAllocation } from "./weekAllocations";
import { mealSlotLabel, slotOrder, userControlledSlotLabel } from "./weekCopy";

const copy = strings.weekNutritionDay;
const snackSlot = "snack";

function MealNutritionEntry({ slot, meal, intake, batch, showRemaining }: {
  slot: string;
  meal?: PlanOccurrence;
  intake?: MealIntake;
  batch?: WeekBatchAllocation;
  showRemaining: boolean;
}) {
  const { t } = useTranslation();
  const matchesPlan = intake && meal && intake.recipeId === meal.recipeId && Number(intake.recipeRevision) === meal.recipeRevision;
  const namedMeal = (target: PrepSlot) => t(strings.week.namedAllocationSlot, {
    day: formatDate(new Date(`${target.date}T12:00:00Z`), { weekday: "long", timeZone: "UTC" }), slot: mealSlotLabel(target.slotName),
  });
  const allocations = meal && batch ? [{ date: meal.date, slotName: slot, portions: batch.ownPortions }, ...batch.laterMeals] : [];
  const allocationText = allocations.map((target) => t(target.portions ? copy.namedPortions : copy.unknownPortions, {
    amount: target.portions, meal: namedMeal(target),
  }));
  const source = meal?.leftoverSourceDate && meal.leftoverSourceSlot
    ? { date: meal.leftoverSourceDate, slotName: meal.leftoverSourceSlot } : undefined;

  return <div className="week-nutrition-entry">
    {meal && <span>{meal.recipeName || t(userControlledSlotLabel(meal) ?? copy.unassigned)}</span>}
    {meal?.recipeName && meal.quantity && <small>{t(batch ? copy.plannedFromBatch : copy.plannedPortions, {
      amount: meal.quantity, yield: batch?.yield,
    })}</small>}
    {allocationText.length > 0 && <small className="week-nutrition-allocations">{formatList(allocationText, { type: "unit", style: "short" })}</small>}
    {source && <small>{t(strings.week.batchFrom, { meal: namedMeal(source) })}</small>}
    {intake && <small>{t(meal?.recipeId && !matchesPlan ? copy.otherRecordedPortions : copy.recordedPortions, { amount: intake.quantity })}</small>}
    {showRemaining && intake && matchesPlan && Number(intake.remainingQuantity) > 0 &&
      <small>{t(strings.today.intake.remaining, { amount: intake.remainingQuantity })}</small>}
  </div>;
}

export function WeekNutritionDay({ meals, intakes, evidenceReady, showRemaining, schedules, catalog, batches, addSnackPath, workspaceId }: {
  meals: PlanOccurrence[];
  intakes: MealIntake[];
  evidenceReady: boolean;
  showRemaining: boolean;
  schedules: SupplementSchedule[];
  catalog: CatalogRevision[];
  batches?: Map<string, WeekBatchAllocation>;
  addSnackPath: string;
  workspaceId: string;
}) {
  const { t } = useTranslation();
  const plannedBySlot = new Map(meals.map((meal) => [meal.slotName ?? "meal", meal]));
  const recordedBySlot = new Map(intakes.map((intake) => [intake.slotName, intake]));
  const slots = [...new Set([...plannedBySlot.keys(), ...recordedBySlot.keys()])].sort((a, b) => slotOrder(a) - slotOrder(b));
  const snack = plannedBySlot.get(snackSlot);
  const snackIntake = recordedBySlot.get(snackSlot);
  const nutritionPath = `/nutrition?${new URLSearchParams({ workspace: workspaceId }).toString()}`;
  const batchFor = (meal: PlanOccurrence | undefined, slot: string) => meal && batches?.get(weekMealId({ date: meal.date, slotName: slot }));

  return <div className="week-nutrition-day">
    {evidenceReady && slots.length === 0 && schedules.length === 0 && <p>{t(copy.noEntries)}</p>}
    <ol aria-label={t(copy.timeline)}>
      {slots.filter((slot) => slot !== snackSlot).map((slot) => {
        const meal = plannedBySlot.get(slot);
        return <li key={slot}>
          <strong>{mealSlotLabel(slot)}</strong>
          <MealNutritionEntry slot={slot} meal={meal} intake={recordedBySlot.get(slot)} showRemaining={showRemaining} batch={batchFor(meal, slot)} />
        </li>;
      })}
      <li className="week-nutrition-support">
        <div>
          <strong>{t(copy.snacks)}</strong>
          {snack?.recipeId || (snack && userControlledSlotLabel(snack)) || snackIntake ? <MealNutritionEntry slot={snackSlot} meal={snack} intake={snackIntake} showRemaining={showRemaining} batch={batchFor(snack, snackSlot)} />
            : <small>{t(copy.noSnack)}</small>}
        </div>
        <div className="week-nutrition-actions">
          {!snack?.recipeId && <Link className="week-nutrition-action" to={addSnackPath} aria-label={t(copy.addSnack)}>{t(copy.add)}</Link>}
          <Link className="week-nutrition-action" to={`${nutritionPath}#nutrition-routine`} aria-label={t(copy.addRoutine)}>
            {t(snack?.recipeId ? copy.add : copy.routines)}
          </Link>
        </div>
      </li>
      <li className="week-nutrition-support">
        <div>
          <strong>{t(copy.supplements)}</strong>
          {schedules.length ? schedules.map((schedule) => <div className="week-nutrition-entry week-nutrition-supplement" key={`${schedule.id}:${schedule.revision}`}>
            <span>{scheduledSupplementNutrients(schedule, catalog)[0]?.productName ?? t(copy.supplement)}</span>
            <small>{t(copy.scheduledDose, { amount: schedule.dose, unit: schedule.doseUnit })}
              {schedule.localTimes.length > 0 && <> · {formatList(schedule.localTimes)}</>}
            </small>
          </div>) : <small>{t(copy.noSupplements)}</small>}
        </div>
        <Link className="week-nutrition-action" to={`${nutritionPath}#nutrition-supplements`}>{t(copy.supplementSchedules)}</Link>
      </li>
    </ol>
  </div>;
}
