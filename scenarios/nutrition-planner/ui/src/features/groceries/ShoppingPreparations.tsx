import type { ShoppingMealAllocation, ShoppingPreparation } from "../../api/planning";
import { Link, useLocation } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { plannedRecipePath } from "../../lib/prepLinks";
import { isLocalPlanningDate } from "../../lib/priorityScope";
import { MealMediaFrame } from "../media/mealMedia";
import { mealSlotLabel } from "../week/weekCopy";
import "./shoppingPreparations.css";

const allocationKey = ({ date, slotName }: ShoppingMealAllocation) => `${date}:${slotName}`;

export function ShoppingPreparations({ workspaceId, preparations, compact }: {
  workspaceId: string;
  preparations: ShoppingPreparation[];
  compact: boolean;
}) {
  const { t } = useTranslation();
  const location = useLocation();
  const featured = preparations[0];
  if (!featured) return null;

  const copy = strings.shoppingPreparations;
  const multiple = preparations.length > 1;
  const dateLabel = (date: string) => isLocalPlanningDate(date) ? formatDate(new Date(`${date}T12:00:00Z`), {
    weekday: "long", ...(multiple ? { month: "short", day: "numeric" } : {}), timeZone: "UTC",
  }) : date;
  const mealLabel = (meal: ShoppingMealAllocation) => t(copy.occasion, { day: dateLabel(meal.date), slot: mealSlotLabel(meal.slotName) });
  const planned = (quantity: string) => quantity ? t(copy.planned, { quantity }) : t(strings.groceries.unknown);
  const returnPath = location.pathname + location.search + location.hash;

  function renderPreparation({ recipeId, recipeName, recipeRevision, source, prepQuantity, leftovers }: ShoppingPreparation) {
    return <div className="groceries-preparation" key={allocationKey(source)}>
      {recipeName && <div className="groceries-preparation-recipe">
        <p>{recipeRevision > 0n
          ? t(copy.pinnedRecipe, { recipe: recipeName, revision: recipeRevision.toString() }) : recipeName}</p>
        {recipeId && recipeRevision > 0n && <Link className="groceries-preparation-open-recipe" to={plannedRecipePath(recipeId, recipeRevision, source, returnPath)}>
          {t(copy.openRecipe)}
        </Link>}
      </div>}
      <dl className="groceries-preparation-allocations">
        <div>
          <dt><strong>{mealLabel(source)}</strong>
            {prepQuantity && <small>{t(prepQuantity === "1" ? copy.prepareOne : copy.prepare, { quantity: prepQuantity })}</small>}
          </dt>
          <dd>{planned(source.quantity)}</dd>
        </div>
        {leftovers.map((meal) => <div key={allocationKey(meal)}>
          <dt><strong>{mealLabel(meal)}</strong><small>{t(copy.fromBatch, { meal: mealLabel(source) })}</small></dt>
          <dd>{planned(meal.quantity)}</dd>
        </div>)}
      </dl>
    </div>;
  }

  return <>
    {!compact && <>
      <MealMediaFrame workspaceId={workspaceId} recipeId={featured.recipeId} recipeRevision={Number(featured.recipeRevision)}
        label={featured.recipeName} className="groceries-meal-art" fallbackText={t(strings.groceries.noMealPhoto, { meal: featured.recipeName })}
        showOnlyWhenAvailable />
      <h2 id="groceries-summary-heading">{t(multiple ? strings.groceries.plannedMeals : copy.heading)}</h2>
    </>}
    {preparations.slice(0, 3).map(renderPreparation)}
    {preparations.length > 3 && <details className="groceries-extra-meals">
      <summary>{t(strings.groceries.moreMeals, { count: preparations.length - 3 })}</summary>
      {preparations.slice(3).map(renderPreparation)}
    </details>}
  </>;
}
