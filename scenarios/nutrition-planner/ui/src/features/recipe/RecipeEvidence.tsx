import { useEffect, useRef, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Info } from "lucide-react";
import { Link } from "react-router-dom";
import type { Recipe, RecipeMethod } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { getRecipeCoverage } from "../../api/nutrition";
import type { MealPortionsReview } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { CoverageTable, SwapNutrition } from "../nutrition/CoverageTable";
import { nutritionMassUnits, unitName, type NutritionMassUnit } from "../nutrition/nutrients";
import { PrepImpact } from "../week/WeekPrep";
import { formatShortDate, mealSlotLabel, shoppingFacts } from "../week/weekCopy";
import { ingredientQuantity, isValidYield, readableName, servingUnitForAmount } from "./methodGraph";
import { plannedPortions } from "./scaling";

const copy = strings.recipe;

export function RecipeSource({ recipe, method, showSource }: { recipe: Recipe; method?: RecipeMethod; showSource?: boolean }) {
  const { t } = useTranslation();
  const source = /^https?:\/\//i.test(recipe.sourceUrl) ? recipe.sourceUrl : "";
  const collection = new URLSearchParams({ selected: recipe.id });
  const curated = recipe.curatedSource;
  return <section className="recipe-source" aria-labelledby="recipe-source-heading">
    <h2 id="recipe-source-heading">{t(copy.sourceNotes)}</h2>
    {curated && <div className="recipe-source-note">
      <h3>{t(strings.explore.starter.original)}</h3>
      <p>{t(copy.revision, { revision: curated.revision.toString() })} · {t(strings.explore.starter.copyRights)}</p>
    </div>}
    <details className="recipe-evidence-row" open={showSource}>
      <summary>{t(copy.original)}<small>{recipe.originalText ? t(strings.capture.sourceRetained) : t(copy.noOriginal)}</small></summary>
      {recipe.originalText && <p className="recipe-prose" data-testid="recipe-original-text">{recipe.originalText}</p>}
      {source && <a href={source}>{t(copy.openSource)} <ArrowRight size={14} aria-hidden /></a>}
    </details>
    <details className="recipe-evidence-row">
      <summary>{t(copy.revision, { revision: recipe.revision.toString() })}<small>{method?.name || method?.id}</small></summary>
      <p>{t(copy.baseYield, { amount: recipe.canonicalYield || t(copy.yieldUnknown), unit: recipe.servingUnit || t(copy.servings) })}</p>
      {method && <p>{t(copy.stepTotal, { total: method.steps.length })}</p>}
    </details>
    <div className="recipe-source-note">
      <h3>{t(copy.personalNote)}</h3>
      <p className="recipe-prose">{recipe.notes || t(copy.noNotes)}</p>
    </div>
    <Link className="recipe-control" to={`/meals?${collection}`}>{t(copy.correctRecipe)} <ArrowRight size={16} aria-hidden /></Link>
  </section>;
}

export function RecipeNutrition({ recipe, workspaceId, quantity, scope, onScope }: {
  recipe: Recipe; workspaceId: string; quantity: string; scope: "serving" | "yield"; onScope: (scope: "serving" | "yield") => void;
}) {
  const { t } = useTranslation();
  const [displayMassUnit, setDisplayMassUnit] = useState<NutritionMassUnit>();
  const selectedQuantity = scope === "serving" ? "1" : quantity;
  const hasYield = isValidYield(recipe.canonicalYield);
  const evidence = useQuery({
    queryKey: ["recipe-coverage", workspaceId, recipe.id, recipe.revision.toString(), selectedQuantity],
    queryFn: () => getRecipeCoverage({ workspaceId, recipeId: recipe.id, recipeRevision: recipe.revision, quantity: selectedQuantity }),
    enabled: hasYield && isValidYield(selectedQuantity),
  });
  const allergens = Object.entries(recipe.allergenEvidence).sort(([a], [b]) => a.localeCompare(b));
  const incomplete = evidence.data?.nutrients.some((nutrient) => !nutrient.complete) || Boolean(evidence.data?.unresolved.length);
  return <section className="recipe-nutrition" aria-labelledby="recipe-evidence-heading">
    <h2 id="recipe-evidence-heading">{t(incomplete ? copy.evidenceIncomplete : copy.evidence)}</h2>
    {hasYield ? <>
      <div className="recipe-scope" role="group" aria-label={t(copy.nutritionAmount)}>
        <button type="button" aria-pressed={scope === "serving"} onClick={() => onScope("serving")}>{t(copy.perServing)}</button>
        <button type="button" aria-pressed={scope === "yield"} aria-label={t(copy.selectedYield, { amount: quantity, unit: servingUnitForAmount(recipe.servingUnit || t(copy.servings), quantity) })} onClick={() => onScope("yield")}>{t(copy.selectedYieldTab)}</button>
      </div>
      {evidence.isPending && <p role="status">{t(copy.loadingEvidence)}</p>}
      {evidence.isError && <p role="alert">{t(copy.evidenceError)} <button type="button" className="recipe-control" onClick={() => void evidence.refetch()}>{t(copy.retry)}</button></p>}
      {evidence.data && <div className="recipe-panel">
        <label className="recipe-nutrient-units">{t(copy.nutrientMassUnits)}
          <select className="recipe-control" value={displayMassUnit ?? ""}
            onChange={(event) => setDisplayMassUnit(nutritionMassUnits.find((unit) => unit === event.target.value))}>
            <option value="">{t(copy.standardNutrientUnits)}</option>
            {nutritionMassUnits.map((unit) => <option key={unit} value={unit}>{unitName(unit)}</option>)}
          </select>
        </label>
        <CoverageTable coverage={evidence.data} displayMassUnit={displayMassUnit} />
        <p className="recipe-target-scope">{t(copy.recipeTargetScope)}</p>
        {incomplete && <p className="recipe-display-note recipe-evidence-warning"><Info size={17} aria-hidden />{t(copy.evidenceSubtotal)}</p>}
      </div>}
    </> : <p>{t(copy.evidenceYield)}</p>}
    <details className="recipe-evidence-row">
      <summary>{t(copy.allergens)}</summary>
      {allergens.length ? <ul className="recipe-input-list">{allergens.map(([allergen, status]) => <li key={allergen}><span>{readableName(allergen)}</span><strong>{readableName(status)}</strong></li>)}</ul> : <p>{t(copy.noAllergens)}</p>}
    </details>
  </section>;
}

export function RecipeScaleReview({ viewing, saved, unit, reset, action, children }: {
  viewing: string; saved?: string; unit: string; reset?: () => void; action: ReactNode; children?: ReactNode;
}) {
  const { t } = useTranslation();
  const viewingLabel = viewing && ingredientQuantity(viewing, servingUnitForAmount(unit, viewing));
  const savedLabel = saved && ingredientQuantity(saved, servingUnitForAmount(unit, saved));
  return <section className="recipe-scale" aria-labelledby="recipe-scale-heading">
    <h2 id="recipe-scale-heading">{t(copy.scaleHeading)}</h2>
    {viewingLabel && <p className="recipe-scale-basis">{t(savedLabel ? copy.viewingAndPlanned : copy.viewingOnly, { viewing: viewingLabel, saved: savedLabel })}</p>}
    <p>{t(copy.scaleEffects)}</p>
    <div className="recipe-scale-actions">
      {reset && <button type="button" className="recipe-control" onClick={reset}>{t(copy.resetBase)}</button>}
      {action}
    </div>
    {children}
  </section>;
}

export function RecipePortionComparison({ review, unit, busy, onApply, onCancel }: {
  review: MealPortionsReview; unit: string; busy: boolean; onApply: () => void; onCancel: () => void;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  const date = formatShortDate(review.before.date);
  const slot = review.before.slotName;
  const slotName = slot && mealSlotLabel(slot);
  const label = (amount = "") => `${amount} ${servingUnitForAmount(unit, amount)}`;
  return <section className="recipe-panel recipe-portion-comparison" aria-labelledby="recipe-plan-review-heading">
    <h3 id="recipe-plan-review-heading" tabIndex={-1} ref={heading}>{t(copy.reviewPlanChange)}</h3>
    <p>{date}{slotName && ` · ${slotName}`} · {review.before.recipeName}</p>
    <dl className="recipe-portion-pair">
      <div><dt>{t(copy.savedPortions)}</dt><dd>{label(plannedPortions(review.before))}</dd></div>
      <div><dt>{t(copy.proposedPortions)}</dt><dd>{label(plannedPortions(review.after))}</dd></div>
    </dl>
    {review.before.householdQuantity && <p>{t(copy.personalPortionsRetained, { amount: review.before.quantity, unit: servingUnitForAmount(unit, review.before.quantity ?? "") })}</p>}
    <div className="recipe-scale-actions">
      <button type="button" className="recipe-control" disabled={busy} onClick={onCancel}>{t(strings.actions.keepPlan)}</button>
      <button type="button" className="recipe-control recipe-primary" disabled={busy} onClick={onApply}>{t(busy ? copy.savingScale : copy.applyPortionChange)}</button>
    </div>
    <details className="recipe-evidence-row">
      <summary>{t(strings.week.shoppingImpact)}</summary>
      {review.shoppingChanges.length > 0 ? <ul className="recipe-shopping-impact">{review.shoppingChanges.map(({ key, before, after }) =>
        <li key={key}>
          <strong>{after?.label ?? before?.label}</strong>
          {before && <p>{t(strings.week.shoppingBefore, { facts: t(strings.week.shoppingLine, shoppingFacts(before)) })}</p>}
          {after && <p>{t(strings.week.shoppingLine, shoppingFacts(after))}</p>}
        </li>)}</ul>
        : <p>{t(copy.noScaleShoppingChanges)}</p>}
    </details>
    <details className="recipe-evidence-row">
      <summary>{t(strings.week.moreSwapImpact)}</summary>
      <PrepImpact changes={review.prepChanges} />
      <SwapNutrition changes={review.nutritionChanges} />
      {!review.prepChanges?.length && !review.nutritionChanges?.length && <p>{t(copy.noScalePrepChanges)}</p>}
    </details>
  </section>;
}
