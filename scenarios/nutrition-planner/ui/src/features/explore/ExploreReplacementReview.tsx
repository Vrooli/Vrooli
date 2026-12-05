import { useRef } from "react";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import type { previewSwap } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { mealSlotLabel } from "../meals/mealSlot";
import { SwapNutrition } from "../nutrition/CoverageTable";

export function ExploreReplacementReview({ recipeName, date, slotName, preview, busy, onConfirm, onClose }: {
  recipeName: string;
  date: string;
  slotName: string;
  preview: Awaited<ReturnType<typeof previewSwap>>["preview"];
  busy: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLSpanElement>(null);
  const title = t(strings.explore.reviewReplacement);
  const measurement = (value: string | undefined) => value && value !== "unknown" ? value : t(strings.explore.unknown);
  return <ResponsiveDialog open title={<span ref={heading} tabIndex={-1}>{title}</span>} ariaLabel={title}
    initialFocusRef={heading} onClose={() => { if (!busy) onClose(); }} closeLabel={t(strings.actions.cancel)}
    contentPadding="comfortable" size="lg"
    footer={<OverlayActionBar className="explore-replacement-actions" label={t(strings.actions.replacementLabel)} maxLabelLength={24} actions={[
      { id: "confirm-replacement", label: busy ? t(strings.actions.applying) : t(strings.actions.confirmReplacement), onSelect: onConfirm, disabled: busy, primary: true },
      { id: "keep-current-meal", label: t(strings.actions.keepMeal), onSelect: onClose, disabled: busy },
    ]} />}>
    <div className="explore-impact">
      <p>{t(strings.explore.replacementSummary, { recipe: recipeName, slot: slotName, date })}</p><ul>{preview.changes.map((change) => <li key={`${change.date}:${change.slotName}`}>{change.date} · {mealSlotLabel(t, change.slotName)}: {change.beforeName} → {change.afterName}</li>)}</ul>
        <SwapNutrition changes={preview.nutritionChanges} />
        {preview.shoppingChanges.length > 0 && <section aria-label={t(strings.explore.shoppingImpact)}><h3>{t(strings.explore.shoppingChanges)}</h3><ul>{preview.shoppingChanges.map((change) => <li key={change.key}>{t(strings.explore.shoppingLine, {
          name: change.after?.label ?? change.before?.label ?? change.key,
          before: measurement(change.before?.need),
          after: measurement(change.after?.need),
          stock: measurement(change.after?.stock ?? change.before?.stock),
          price: measurement(change.after?.price ?? change.before?.price),
        })}</li>)}</ul></section>}
        {preview.relatedOccurrences.length > 0 && <section aria-label={t(strings.explore.relatedMeals)}><h3>{t(strings.explore.relatedMealTitle)}</h3><ul>{preview.relatedOccurrences.map((item) => <li key={`${item.date}:${item.slotName}`}>{t(strings.explore.relatedMeal, {
          date: item.date, slot: mealSlotLabel(t, item.slotName), recipe: item.recipeName, revision: item.recipeRevision,
          lock: item.locked ? ` · ${t(strings.explore.locked)}` : "",
        })}</li>)}</ul></section>}
        {preview.preparedBatchImpacts.length > 0 && <section aria-label={t(strings.explore.preparedImpact)}><h3>{t(strings.explore.preparedPortions)}</h3><ul>{preview.preparedBatchImpacts.map((item) => <li key={item.batchId}>{t(strings.explore.preparedMeal, { recipe: item.recipeName, amount: item.available, unit: item.unit })}</li>)}</ul></section>}
    </div>
  </ResponsiveDialog>;
}
