import { useId, type ReactNode } from "react";
import { Check, Heart } from "lucide-react";
import { Link } from "react-router-dom";
import type { ExploreRecipe } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { MealMediaFrame } from "../media/mealMedia";

import { methodMatches } from "./exploreFilters";

type SelectionProps = {
  recipe: ExploreRecipe;
  workspaceId: string;
  returnTo: string;
  planAction?: ReactNode;
  compact: boolean;
  contextAction?: ReactNode;
  evidence: ReactNode;
  quick: boolean;
  stovetop: boolean;
  busy: boolean;
  forkHref?: string;
  onFavorite: () => void;
  onAdapt: () => void;
  onChooseReplacement: () => void;
};

export function ExploreSelection({
  recipe, workspaceId, returnTo, planAction, compact, contextAction, evidence, quick, stovetop,
  busy, forkHref, onFavorite, onAdapt, onChooseReplacement,
}: SelectionProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const method = recipe.methodAssessments.find((option) => methodMatches(option, quick, stovetop));
  const timing = method?.activeMinutes === undefined ? "" : method.elapsedMinutes === undefined
    ? t(strings.recipe.knownActiveMinutes, { minutes: method.activeMinutes })
    : t(strings.explore.methodTiming, { active: method.activeMinutes, elapsed: method.elapsedMinutes });
  const revision = recipe.recipeRevision.toString();
  const recipeHref = `/recipes/${encodeURIComponent(recipe.recipeId)}/revisions/${revision}?return=${encodeURIComponent(returnTo)}`;
  const favoriteAction = <button type="button" className="explore-text-button" aria-pressed={Boolean(recipe.favorite)} onClick={onFavorite} disabled={busy}>
    <Heart size={17} fill={recipe.favorite ? "currentColor" : "none"} aria-hidden="true" />
    {t(strings.explore.favorite)}
  </button>;
  const starter = recipe.curatedSource;
  const choices = starter ? <div className="explore-starter-provenance">
    <p><strong>{t(strings.explore.starter.original)}</strong> · {t(strings.recipe.revision, { revision: starter.revision.toString() })}</p>
    <p>{t(strings.explore.starter.copyRights)}</p>
  </div> : <ul className="explore-choices">
    <li>
      <div><strong>{t(strings.explore.savedToMeals)}</strong><p>{t(strings.explore.privateRevision, { revision })}</p></div>
      <span className="explore-saved-mark"><Check size={16} aria-hidden="true" />{t(strings.explore.saved)}</span>
    </li>
    {!compact && <li>
      <div><strong>{t(strings.explore.favorite)}</strong><p>{t(strings.explore.favoriteHelp)}</p></div>
      {favoriteAction}
    </li>}
    {contextAction}
    <li>
      <div><strong>{t(strings.explore.replaceAnother)}</strong><p>{t(strings.explore.replaceAnotherHelp)}</p></div>
      <button type="button" className="explore-text-button" onClick={onChooseReplacement}>{t(strings.explore.chooseSlot)}</button>
    </li>
    <li>
      <div><strong>{t(strings.explore.adapt)}</strong><p>{t(strings.explore.adaptHelp)}</p></div>
      {forkHref
        ? <Link className="explore-text-button" to={forkHref}>{t(strings.explore.openDraft)}</Link>
        : <button type="button" className="explore-text-button" onClick={onAdapt} disabled={busy}>{t(strings.explore.adaptAction)}</button>}
    </li>
  </ul>;

  return <div className="explore-selection">
    <article aria-labelledby={headingId} className="explore-card explore-featured">
      <MealMediaFrame workspaceId={workspaceId} className="explore-card-art" recipeId={recipe.recipeId} recipeRevision={Number(recipe.recipeRevision)} label={recipe.name} fallbackText={t(strings.explore.noPhoto)} thumbnailOnly />
      <div className="explore-card-copy">
        <h2 id={headingId} tabIndex={-1}>{recipe.name}</h2>
        {timing && <p className="explore-timing">{timing}</p>}
        <p className="explore-revision">{t(strings.recipe.revision, { revision })}{method?.methodName && ` · ${method.methodName}`}</p>
        {recipe.summary && <p className="explore-card-summary" dir="auto">{recipe.summary}</p>}
        {!planAction && evidence}
      </div>
      <div className="explore-card-actions" aria-describedby={headingId}>
        {!compact && planAction}
        {!starter && <Link className="explore-text-button" to={recipeHref}>{t(strings.meals.openRecipe)}</Link>}
        {!starter && compact && favoriteAction}
      </div>
      {planAction && evidence}
    </article>
    {compact
      ? <details className="explore-collection explore-collection--compact" open>
        <summary>{t(starter ? strings.explore.starter.sourceHeading : strings.explore.keepInCollection)}</summary>{choices}
      </details>
      : <aside className="explore-collection" aria-label={t(starter ? strings.explore.starter.sourceHeading : strings.explore.keepInCollection)}>
        <h2>{t(starter ? strings.explore.starter.sourceHeading : strings.explore.keepInCollection)}</h2>{choices}
      </aside>}
  </div>;
}
