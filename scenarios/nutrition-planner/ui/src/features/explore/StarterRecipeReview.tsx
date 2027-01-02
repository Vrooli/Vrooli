import { useRef, type RefObject } from "react";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { MealMediaFrame } from "../media/mealMedia";

const copy = strings.explore.starter;

type ReviewState = { recipe?: Recipe; loading?: boolean; busy?: boolean; error?: string };

export function StarterRecipeReview({ open, title, state, trigger, onClose, onSave, onRetry, saveLabel }: {
  open: boolean;
  title: string;
  state: ReviewState;
  trigger: RefObject<HTMLButtonElement>;
  onClose: () => void;
  onSave: () => void;
  onRetry: () => void;
  saveLabel?: string;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLSpanElement>(null);
  const recipe = state.recipe;
  const source = recipe?.curatedSource;
  return <ResponsiveDialog open={open} title={<span ref={heading} tabIndex={-1}>{title}</span>}
    ariaLabel={title} initialFocusRef={heading} returnFocusRef={trigger} onClose={() => { if (!state.busy) onClose(); }}
    closeLabel={t(strings.actions.cancel)} size="lg" contentPadding="comfortable"
    footer={recipe && <OverlayActionBar className="explore-starter-actions" actions={[
      { id: "save-recipe", label: state.busy ? t(copy.saving) : saveLabel ?? t(copy.save), onSelect: onSave, disabled: state.busy, primary: true },
    ]} />}>
    {state.loading && <p role="status">{t(copy.loading)}</p>}
    {state.error && <p className="explore-starter-error" role="alert">{state.error} {!recipe && <button type="button" onClick={onRetry}>{t(strings.explore.retry)}</button>}</p>}
    {recipe && source && <div className="explore-starter-review">
      <MealMediaFrame className="explore-card-art" recipeId={recipe.id} recipeRevision={Number(recipe.revision)} label={title} ingredients={recipe.ingredients} fallbackText={t(strings.explore.noPhoto)} thumbnailOnly />
      <div className="explore-starter-provenance">
        <p><strong>{t(copy.original)}</strong> · {t(strings.recipe.revision, { revision: source.revision.toString() })}</p>
        <p>{t(copy.copyRights)}</p>
        <p>{t(copy.ingredientEvidence)}</p>
      </div>
      <p className="explore-starter-notes">{recipe.notes}</p>
      <div className="explore-starter-recipe">
        <section aria-label={t(copy.ingredients)}>
          <h3>{t(copy.ingredients)}</h3>
          <p>{t(strings.recipe.baseYield, { amount: recipe.canonicalYield, unit: recipe.servingUnit })}</p>
          <ul>{recipe.ingredients.map((ingredient) => <li key={ingredient.id}>
            <span>{ingredient.name}</span><span>{ingredient.amount} {ingredient.unit}</span>
          </li>)}</ul>
        </section>
        <section aria-label={t(strings.explore.methods)}>
          <h3>{t(strings.explore.methods)}</h3>
          {recipe.methods.map((method) => <details key={method.id} open={recipe.methods.length === 1}>
            <summary>{method.name}</summary>
            <ol>{method.steps.map((step) => <li key={step.id}>{step.instruction}</li>)}</ol>
          </details>)}
        </section>
      </div>
    </div>}
  </ResponsiveDialog>;
}
