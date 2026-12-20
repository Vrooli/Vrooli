import { ArrowRight, Check, Info } from "lucide-react";
import { useRef } from "react";
import type { DependentSwapChoice, PlanDraft, PrepMeal, PrepSlot, previewSwap } from "../../api/planning";
import { Plate } from "../../nooch/Plate";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { formatList, formatNumber } from "../../i18n/format";
import { MealMediaFrame } from "../media/mealMedia";
import { SwapNutrition } from "../nutrition/CoverageTable";
import { SwapDependentMeal } from "./SwapDependentMeal";
import { PrepImpact } from "./WeekPrep";
import { formatShortDate, mealSlotLabel, reviewDate, shoppingFacts } from "./weekCopy";

const copy = strings.week;

export type SwapPreview = Awaited<ReturnType<typeof previewSwap>>;
type Occurrence = PlanDraft["occurrences"][number];

function slotKey({ date, slotName }: { date: string; slotName?: string }) {
  return date + "|" + (slotName ?? "meal");
}

function slotTitle(slot: PrepSlot) {
  return formatShortDate(slot.date) + " · " + mealSlotLabel(slot.slotName);
}

function swapScope(review: SwapPreview, saved?: PlanDraft) {
  const changed = new Set([...review.preview.changes.map(slotKey), ...(review.preview.leftoverChanges ?? []).map((change) => slotKey(change.meal))]);
  const unchanged = (saved?.occurrences ?? []).filter((meal) => !changed.has(slotKey(meal)));
  return { changed, unchanged, locked: unchanged.filter((meal) => meal.locked) };
}

function SwapMealCard({ meal, prep, title, name, workspaceId, proposed = false }: {
  meal?: Occurrence; prep?: PrepMeal; title: string; name: string; workspaceId: string; proposed?: boolean;
}) {
  const { t } = useTranslation();
  const portions = meal?.householdQuantity || meal?.quantity;
  const servingText = (count: string) => t(count === "1" ? copy.portionOne : copy.portionOther, { amount: count });
  return <article className={`week-swap-meal-card${proposed ? " is-proposed" : ""}`}>
    <span>{title}</span>
    <MealMediaFrame workspaceId={workspaceId} recipeId={meal?.recipeId} recipeRevision={meal?.recipeRevision} className="week-swap-meal-art" label={name} fallbackText="" fallbackContent={<><Plate seed={meal?.recipeId ?? name} name={name} className="week-swap-plate" /><small>{t(strings.recipe.noPhoto)}</small></>} thumbnailOnly decorative />
    <h3>{name}</h3>
    {prep?.batchYield && portions ? <p>{t(copy.batchAllocation, { yield: servingText(prep.batchYield), amount: portions, slot: mealSlotLabel(meal.slotName ?? "meal") })}</p>
      : portions && <p>{servingText(portions)}</p>}
    {prep?.laterUses?.map((slot) => <p className="week-swap-meal-reservation" key={slotKey(slot)}>{t(copy.batchFor, { meal: slotTitle(slot) })}</p>)}
    {proposed && <p className="week-swap-meal-reservation">{t(copy.notApplied)}</p>}
  </article>;
}

export function SwapReview({ review, source, saved, workspaceId, fullReview, onBack, disabled, refreshing, repairError, onChooseDependent, onRetryRepairs }: {
  review: SwapPreview; source: PrepSlot; saved?: PlanDraft; workspaceId: string; fullReview: boolean; onBack: () => void; disabled: boolean;
  refreshing: boolean; repairError?: string; onChooseDependent?: (choice: DependentSwapChoice) => void; onRetryRepairs: () => void;
}) {
  const { t } = useTranslation();
  const repairHeading = useRef<HTMLHeadingElement>(null);
  const { preview, affectedDates } = review;
  const leftovers = preview.leftoverChanges ?? [];
  const sourceKey = slotKey(source);
  const editableLeftovers = leftovers.filter(({ locked, repairable }) => repairable && !locked);
  const related = preview.relatedOccurrences;
  const prepared = preview.preparedBatchImpacts;
  const { changed, unchanged, locked } = swapScope(review, saved);
  const proposed = new Map(preview.draft.occurrences.map((meal) => [slotKey(meal), meal]));
  const previous = new Map((saved?.occurrences ?? []).map((meal) => [slotKey(meal), meal]));
  const relatedWithoutLeftovers = related.filter((meal) => !leftovers.some((change) => slotKey(change.meal) === slotKey(meal)));
  const comparison = (meal: Occurrence) => slotTitle({ date: meal.date, slotName: meal.slotName ?? "meal" });
  const focusRepairs = () => {
    repairHeading.current?.focus();
  };

  return <>
    {leftovers.length > 0 && <section className="week-swap-dependency" aria-label={t(copy.leftoverChanges)}>
      <Info aria-hidden="true" />
      <div>
        <h3>{t(copy.leftoverChanges)}</h3>
        <ul>{leftovers.map(({ meal, formerSource, freshCooking, disposition, locked, quantity }) => <li key={slotKey(meal)}>
          <strong>{slotTitle(meal)}{proposed.get(slotKey(meal))?.recipeName && <> · {proposed.get(slotKey(meal))?.recipeName}</>}{locked && t(copy.relatedLocked)}</strong>
          <span>{t(disposition === "unresolved" ? copy.unresolvedSwapImpact : freshCooking ? copy.cookFreshImpact : copy.useReplacementImpact, {
            sourceDate: formatShortDate(formerSource.date), sourceSlot: mealSlotLabel(formerSource.slotName),
          })}{quantity && <> · {t(quantity === "1" ? copy.portionOne : copy.portionOther, { amount: quantity })}</>}</span>
        </li>)}</ul>
      </div>
    </section>}
    <div className={fullReview ? `week-swap-review-layout${editableLeftovers.length > 1 ? " has-many-repairs" : ""}` : undefined}>
      {fullReview && onChooseDependent && editableLeftovers.length > 0 && <section className="week-swap-scope week-swap-repairs" aria-label={t(copy.repairLeftovers)}>
        <h3 ref={repairHeading} tabIndex={-1}>{t(copy.repairLeftovers)}</h3>
        {editableLeftovers.map((change) => {
          const key = slotKey(change.meal);
          const original = previous.get(key);
          const next = proposed.get(key);
          return <SwapDependentMeal key={key} change={change} workspaceId={workspaceId} revision={review.revision}
            quantity={next?.householdQuantity || next?.quantity || original?.householdQuantity || original?.quantity} originalRecipeId={original?.recipeId} originalName={original?.recipeName}
            proposedRecipeId={next?.recipeId} proposedName={next?.recipeName} busy={disabled || refreshing} onChoose={onChooseDependent} />;
        })}
        {repairError && <div className="week-swap-repair-error">
          <p role="alert">{repairError}</p>
          <button type="button" className="week-quiet-button" disabled={disabled || refreshing} onClick={() => {
            focusRepairs();
            onRetryRepairs();
          }}>{t(copy.repairRetryPreview)}</button>
        </div>}
        {refreshing && <p role="status" className="week-swap-refreshing">{t(copy.repairRefreshing)}</p>}
      </section>}
      <div className="week-swap-review-cards" role="region" aria-label={t(copy.currentAndProposed)}>
        {preview.changes.filter((change) => slotKey(change) === sourceKey).map((change) => <div className="week-swap-review-pair" key={slotKey(change)}>
          <SwapMealCard meal={previous.get(slotKey(change))} prep={saved?.prep?.days.find(({ date }) => date === change.date)?.meals.find(({ slotName }) => slotName === change.slotName)}
            workspaceId={workspaceId} title={t(copy.currentMeal, { date: formatShortDate(change.date), slot: mealSlotLabel(change.slotName) })} name={change.beforeName || t(copy.unassigned)} />
          <SwapMealCard meal={proposed.get(slotKey(change))} workspaceId={workspaceId} title={t(copy.proposedMeal, { date: formatShortDate(change.date), slot: mealSlotLabel(change.slotName) })} name={change.afterName || t(copy.unassigned)} proposed />
        </div>)}
      </div>
      {fullReview && <section className="week-swap-scope week-swap-plan-scope" aria-label={t(copy.reviewScope)}>
        <h3>{t(copy.reviewScope)}</h3>
        <p>{t(copy.scopeCounts, { changed: formatNumber(changed.size), unchanged: formatNumber(unchanged.length), locked: formatNumber(locked.length) })}</p>
        {locked.length > 0 && <ul className="week-swap-locked">{locked.map((meal) => <li key={slotKey(meal)}>
          <Check aria-hidden="true" />{comparison(meal)} · {meal.recipeName || t(copy.unassigned)}
        </li>)}</ul>}
        <details className="week-swap-detail">
          <summary tabIndex={0}>{t(copy.shoppingImpact)}</summary>
          <section aria-label={t(copy.shoppingImpact)}>
            {preview.shoppingChanges.length ? <ul className="week-swap-facts">{preview.shoppingChanges.map(({ key, before, after }) => {
              const line = after ?? before;
              if (!line) return null;
              return <li key={key}><strong>{t(before && after ? copy.shoppingChanged : after ? copy.shoppingAdded : copy.shoppingRemoved)} {line.label}</strong>
                {before && after && <p>{t(copy.shoppingBefore, { facts: t(copy.shoppingLine, shoppingFacts(before)) })}</p>}
                <p>{t(copy.shoppingLine, shoppingFacts(line))}</p>
              </li>;
            })}</ul> : <p>{t(copy.noShoppingChanges, { dates: getCurrentLocale() === "en" ? affectedDates.join(", ") : formatList(affectedDates.map(reviewDate)) })}</p>}
            <p>{t(copy.shoppingHelp)}</p>
          </section>
        </details>
        {Boolean(preview.prepChanges?.length || preview.nutritionChanges?.length || relatedWithoutLeftovers.length || prepared.length) && <details className="week-swap-detail">
          <summary tabIndex={0}>{t(copy.moreSwapImpact)}</summary>
          <PrepImpact changes={preview.prepChanges} />
          <SwapNutrition changes={preview.nutritionChanges} />
          {relatedWithoutLeftovers.length > 0 && <section>
            <h4>{t(copy.laterUses)}</h4><p>{t(copy.laterUsesHelp)}</p>
            <ul>{relatedWithoutLeftovers.map((meal) => <li key={slotKey(meal)}>{t(copy.relatedMeal, { date: reviewDate(meal.date), slot: mealSlotLabel(meal.slotName), recipe: meal.recipeName, revision: formatNumber(meal.recipeRevision) })}{meal.locked && t(copy.relatedLocked)}</li>)}</ul>
          </section>}
          {prepared.length > 0 && <section>
            <h4>{t(copy.preparedPortions)}</h4><p>{t(copy.preparedPortionsHelp)}</p>
            <ul>{prepared.map((item) => <li key={item.batchId}>{t(copy.preparedBatchLine, { recipe: item.recipeName, revision: formatNumber(item.recipeRevision), batch: item.batchId, amount: item.available, unit: item.unit })}</li>)}</ul>
          </section>}
        </details>}
        <details className="week-swap-detail">
          <summary tabIndex={0}>{t(copy.compareWeek)}</summary>
          <ul className="week-swap-facts">{[...previous.values()].map((meal) => {
            const key = slotKey(meal);
            const next = proposed.get(key);
            return <li key={key}><strong>{comparison(meal)}</strong>
              <p>{meal.recipeName || t(copy.unassigned)} <ArrowRight aria-hidden="true" /> {next?.recipeName || t(copy.unassigned)}{next?.locked && t(copy.relatedLocked)}</p>
            </li>;
          })}</ul>
        </details>
      </section>}
    </div>
    {!fullReview && <p className="week-swap-compact-note">{t(copy.singleSlotImpact)}</p>}
    <button type="button" className="week-quiet-button week-swap-back" onClick={onBack} disabled={disabled || refreshing}>{t(copy.changeReplacement)}</button>
  </>;
}
