import { useQuery } from "@tanstack/react-query";
import { exploreRecipes, type DependentSwapChoice, type LeftoverChange } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatShortDate, mealSlotLabel } from "./weekCopy";

const copy = strings.week;

export function SwapDependentMeal({ change, workspaceId, revision, quantity, originalRecipeId, originalName, proposedRecipeId, proposedName, busy, onChoose }: {
  change: LeftoverChange;
  workspaceId: string;
  revision: bigint;
  quantity?: string;
  originalRecipeId?: string;
  originalName?: string;
  proposedRecipeId?: string;
  proposedName?: string;
  busy: boolean;
  onChoose: (choice: DependentSwapChoice) => void;
}) {
  const { t } = useTranslation();
  const { meal, disposition } = change;
  const { date, slotName } = meal;
  const originalPortions = change.quantity || quantity;
  const portions = originalPortions && t(originalPortions === "1" ? copy.portionOne : copy.portionOther, { amount: originalPortions });
  const candidates = useQuery({
    queryKey: ["swap-dependent-candidates", workspaceId, revision.toString(), date, slotName],
    queryFn: () => exploreRecipes(workspaceId, date, slotName),
    retry: false,
  });
  const usable = (candidates.data?.candidates ?? []).filter(({ recipeId, recipeRevision }) => recipeId !== originalRecipeId && recipeRevision > 0n);
  const selected = disposition === "replacement" && usable.some(({ recipeId }) => recipeId === proposedRecipeId) ? proposedRecipeId : "";
  const choose = (choice: DependentSwapChoice) => {
    if (!busy) onChoose(choice);
  };

  return <fieldset className="week-swap-repair-meal">
    <legend>{formatShortDate(date)} · {mealSlotLabel(slotName)}</legend>
    <button type="button" className="week-swap-repair-option" aria-pressed={!disposition && change.freshCooking} aria-disabled={busy} onClick={() => choose(meal)}>
      {t(originalName ? copy.repairCookNamed : copy.repairCookFresh, { recipe: originalName })}
    </button>
    <label className="week-swap-repair-recipe" data-selected={disposition === "replacement"}>
      <span>{t(copy.repairChooseMeal)}</span>
      <select aria-disabled={busy || !usable.length} disabled={!usable.length} value={selected} onChange={(event) => {
        const candidate = usable.find(({ recipeId }) => recipeId === event.target.value);
        if (candidate) choose({ ...meal, replacementRecipeId: candidate.recipeId, replacementRecipeRevision: candidate.recipeRevision });
      }}>
        <option value="" disabled>{(disposition === "replacement" && proposedName) || t(copy.chooseMeal)}</option>
        {usable.map((candidate) => <option key={candidate.recipeId} value={candidate.recipeId}>{candidate.name}</option>)}
      </select>
    </label>
    {candidates.isPending && <p role="status">{t(copy.repairLoadingMeals)}</p>}
    {candidates.isError && <p role="status">{t(copy.repairMealsError)} <button type="button" className="week-quiet-button" onClick={() => void candidates.refetch()}>{t(copy.repairRetryMeals)}</button></p>}
    {candidates.isSuccess && usable.length === 0 && <p>{t(copy.repairNoMeals)}</p>}
    <button type="button" className="week-swap-repair-option" aria-pressed={disposition === "unresolved"} aria-disabled={busy} onClick={() => choose({ ...meal, leaveUnresolved: true })}>
      {portions ? t(copy.repairLeavePortions, { portions }) : t(copy.repairLeaveUnresolved)}
    </button>
  </fieldset>;
}
