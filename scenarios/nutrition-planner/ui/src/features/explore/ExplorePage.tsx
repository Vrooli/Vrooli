import { SwapNutrition } from "../nutrition/CoverageTable";
import { useEffect, useMemo, useRef, useState } from "react";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { mealSlotLabel } from "../meals/mealSlot";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { applyPlan, exploreRecipes, getPlan, previewSwap, type ExploreRecipe, type PlanDraft } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { SwapFeedback } from "../preferences/MealFeedback";
import { ensureWorkspace } from "../../api/workspace";
import { MealMediaFrame } from "../media/mealMedia";
import "./explore.css";

type LoadState = "loading" | "ready" | "error" | "offline";
type ExploreSwapReview = { recipe: ExploreRecipe; revision: bigint; preview: Awaited<ReturnType<typeof previewSwap>>["preview"] };

function SampleRecipe({ initiallyOpen }: { initiallyOpen: boolean }) {
  const { t } = useTranslation();
  const title = t(strings.explore.sampleRecipe);
  return <details className="explore-state explore-sample" open={initiallyOpen}>
    <summary>{t(strings.explore.viewSamples)}</summary>
    <div className="explore-sample-content">
      <MealMediaFrame className="explore-card-art" recipeId="nooch-starter-nooch-demo-lemon-chickpea-salad" recipeRevision={1} label={title} fallbackText={t(strings.explore.noPhoto)} thumbnailOnly />
      <div>
        <p className="explore-card-eyebrow">{t(strings.explore.sampleLabel)}</p>
        <h2>{title}</h2>
        <p>{t(strings.explore.sampleMethod)}</p>
        <p>{t(strings.explore.sampleScope)}</p>
      </div>
    </div>
  </details>;
}

function refreshedSlotHref(date: string, slot: string, revision: bigint, recipeId: string) {
  const params = new URLSearchParams({ date, slot, basePlanRevision: revision.toString(), expectedRecipeId: recipeId });
  if (recipeId) params.set("replace", "occurrence");
  return `/meals/explore?${params.toString()}`;
}

function FitEvidence({ recipe }: { recipe: ExploreRecipe }) {
  const { t } = useTranslation();
  return <>
    <ul aria-label={t(strings.explore.whyFits, { recipe: recipe.name })}>
      {recipe.fitReasons.map((reason) => <li key={`${reason.code}:${reason.rule}:${reason.reference}:${reason.methodId}`}>{reason.message}</li>)}
    </ul>
    <section aria-label={t(strings.explore.recipeMethods, { recipe: recipe.name })}>
      <h3>{t(strings.explore.methods)}</h3>
      <ul>
        {recipe.methodAssessments.map((method) => <li key={method.methodId}>
          {t(strings.explore.methodStatus, {
            method: method.methodName || method.methodId,
            status: t(method.status === "eligible" ? strings.explore.methodViable
              : method.status === "needs_information" ? strings.explore.methodUnknown : strings.explore.methodNotViable),
          })}
          {method.reasons.length > 0 && <ul>{method.reasons.map((reason, index) => <li key={`${reason.code}:${reason.reference}:${index}`}>{reason.message}</li>)}</ul>}
        </li>)}
      </ul>
    </section>
  </>;
}

export function ExplorePage() {
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const location = useLocation();
  const [state, setState] = useState<LoadState>("loading");
  const [error, setError] = useState("");
  const [candidates, setCandidates] = useState<ExploreRecipe[]>([]);
  const [blockingReasons, setBlockingReasons] = useState<ExploreRecipe["fitReasons"]>([]);
  const [savedRecipeCount, setSavedRecipeCount] = useState(0);
  const [workspaceId, setWorkspaceId] = useState("");
  const [profileConfigured, setProfileConfigured] = useState(false);
  const [profileRevision, setProfileRevision] = useState(0n);
  const [householdServings, setHouseholdServings] = useState(1);
  const [planRevision, setPlanRevision] = useState(0n);
  const [currentRecipeId, setCurrentRecipeId] = useState("");
  const [query, setQuery] = useState("");
  const [swapFeedback, setSwapFeedback] = useState<PreferenceMeal>();
  const [actionMessage, setActionMessage] = useState("");
  const [actionError, setActionError] = useState("");
  const [savingRecipe, setSavingRecipe] = useState("");
  const [staleContext, setStaleContext] = useState<{ currentRecipeId: string; currentRecipeName: string; href: string }>();
  const [swapReview, setSwapReview] = useState<ExploreSwapReview>();
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (swapReview) reviewHeading.current?.focus();
  }, [swapReview]);
  const date = searchParams.get("date") ?? "";
  const slot = searchParams.get("slot") ?? "";
  const scopedSlot = Boolean(date && slot);
  const replacing = searchParams.has("occurrenceId") || Boolean(searchParams.get("replace"));
  const hasExpectedTarget = searchParams.has("expectedRecipeId");
  const expectedRecipeId = searchParams.get("expectedRecipeId") ?? "";
  const ingredientContext = (searchParams.get("ingredients") ?? "").split(",").map((value) => value.trim()).filter(Boolean);
  const activeRuleContext = (searchParams.get("rules") ?? "").split(",").map((value) => value.trim()).filter(Boolean);
  const requestedSamples = searchParams.get("samples") === "1";
  const returnTo = `/meals/explore${location.search}`;
  const dayLabel = date ? new Date(`${date}T12:00:00`).toLocaleDateString(getCurrentLocale(), { weekday: "long" }) : "";
  const localSlot = mealSlotLabel(t, slot);
  const slotLabel = date && slot ? t(strings.explore.slotDay, { day: dayLabel, slot: localSlot }) : localSlot;
  const measurement = (value: string | undefined) => value && value !== "unknown" ? value : t(strings.explore.unknown);

  useEffect(() => {
    let mounted = true;
    setState("loading");
    void ensureWorkspace().then(async (workspace) => {
      const result = await exploreRecipes(workspace.id, date || undefined, slot || undefined);
      const current = date && slot && (hasExpectedTarget || replacing) ? await getPlan({ workspaceId: workspace.id, fromDate: date, toDate: date }) : undefined;
      return { workspace, result, current };
    }).then(({ workspace, result, current }) => {
      if (mounted) {
        setWorkspaceId(workspace.id);
        setCandidates(result.candidates);
        setBlockingReasons(result.blockingReasons);
        setSavedRecipeCount(result.savedRecipeCount);
        setProfileConfigured(result.profileConfigured);
        setProfileRevision(result.profileRevision);
        setHouseholdServings(result.householdServings ?? 1);
        const revision = current?.draft.currentRevision ?? result.planRevision;
        setPlanRevision(revision);
        const latestSlot = current?.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
        const latestRecipeId = latestSlot?.recipeId ?? "";
        setCurrentRecipeId(latestRecipeId);
        if (current && hasExpectedTarget && latestRecipeId !== expectedRecipeId) {
          setStaleContext({ currentRecipeId: latestRecipeId, currentRecipeName: latestSlot?.recipeName ?? t(strings.explore.noMeal), href: refreshedSlotHref(date, slot, revision, latestRecipeId) });
        } else {
          setStaleContext(undefined);
        }
        setState("ready");
      }
    }).catch((reason: unknown) => {
      if (mounted) {
        const offline = typeof navigator !== "undefined" && !navigator.onLine;
        setError(offline ? t(strings.explore.offline) : reason instanceof Error ? reason.message : t(strings.explore.loadFailed));
        setState(offline ? "offline" : "error");
      }
    });
    return () => { mounted = false; };
  }, [date, expectedRecipeId, hasExpectedTarget, replacing, slot, t]);

  const alternatives = useMemo(() => replacing ? candidates.filter((recipe) => recipe.recipeId !== currentRecipeId) : candidates, [candidates, currentRecipeId, replacing]);
  const showSamples = !date && !slot && !replacing && ingredientContext.length === 0 && activeRuleContext.length === 0
    && (requestedSamples || alternatives.length === 0);
  const filtered = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase();
    if (!needle) return alternatives;
    return alternatives.filter((recipe) => [recipe.name, recipe.summary, ...recipe.fitReasons.map((reason) => reason.message)].some((value) => value.toLocaleLowerCase().includes(needle)));
  }, [alternatives, query]);

  const contextLabel = scopedSlot ? t(strings.explore.contextTitle, { slot: slotLabel }) : t(strings.explore.discover);

  async function addToOpenSlot(recipe: ExploreRecipe) {
    if (!date || !slot || !workspaceId) return;
    setSavingRecipe(recipe.recipeId); setActionError(""); setActionMessage(""); setSwapFeedback(undefined);
    try {
      // ApplyPlan validates the full saved draft, including locked occurrences
      // on other dates. Read the complete supported date domain so this focused
      // slot update retains those occurrences and their snapshots.
      const current = await getPlan({ workspaceId, fromDate: "0001-01-01", toDate: "9999-12-31" });
      const target = current.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
      if (target?.recipeId) {
        if (target.recipeId === recipe.recipeId && target.recipeRevision === Number(recipe.recipeRevision)) {
          setActionMessage(t(strings.explore.alreadySaved, { recipe: recipe.name, slot: localSlot, date }));
          return;
        }
        setActionError(t(strings.explore.slotNowOccupied));
        setPlanRevision(current.draft.currentRevision);
        setStaleContext({ currentRecipeId: target.recipeId, currentRecipeName: target.recipeName || t(strings.explore.savedMeal), href: refreshedSlotHref(date, slot, current.draft.currentRevision, target.recipeId) });
        return;
      }
      const retainedGap = current.draft.unresolved.find((item) => item.date === date && item.slotName === slot && item.code === "dependent_leftover_unresolved");
      const nextDraft: PlanDraft = {
        ...current.draft,
        unresolved: current.draft.unresolved.filter((item) => item !== retainedGap),
        occurrences: [
          ...current.draft.occurrences.filter((item) => !(item.date === date && (item.slotName || "dinner") === slot && !item.recipeId)),
          { date, slotName: slot, mode: "fixed", quantity: retainedGap?.quantity ?? "1", householdQuantity: retainedGap ? retainedGap.householdQuantity : householdServings > 1 ? String(householdServings) : undefined, recipeId: recipe.recipeId, recipeRevision: Number(recipe.recipeRevision), recipeName: recipe.name, reason: recipe.fitReasons.map((reason) => reason.message).join(" "), locked: false, userSelected: true },
        ],
        inputReferences: [...new Set([
          ...current.draft.inputReferences.filter((reference) => !reference.startsWith("profile:")),
          `recipe:${recipe.recipeId}:${recipe.recipeRevision.toString()}`,
          `profile:${profileRevision.toString()}`,
        ])],
      };
      await applyPlan({ workspaceId, expectedRevision: current.draft.currentRevision, draft: nextDraft });
      setActionMessage(t(strings.explore.added, { recipe: recipe.name, slot: localSlot, date }));
      setPlanRevision(current.draft.currentRevision + 1n);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? t(strings.explore.retryAdd, { message: reason.message }) : t(strings.explore.staleAdd));
    } finally { setSavingRecipe(""); }
  }

  async function prepareReplacement(recipe: ExploreRecipe) {
    if (!date || !slot || !workspaceId || recipe.recipeId === currentRecipeId) return;
    setSavingRecipe(recipe.recipeId); setActionError(""); setActionMessage(""); setSwapFeedback(undefined);
    try {
      const result = await previewSwap({ workspaceId, expectedRevision: planRevision, date, slotName: slot, replacementRecipeId: recipe.recipeId });
      setSwapReview({ recipe, revision: result.revision, preview: result.preview });
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? t(strings.explore.retryPreview, { message: reason.message }) : t(strings.explore.stalePreview));
    } finally { setSavingRecipe(""); }
  }

  async function confirmReplacement() {
    if (!swapReview || !workspaceId) return;
    setSavingRecipe(swapReview.recipe.recipeId); setActionError("");
    try {
      await applyPlan({ workspaceId, expectedRevision: swapReview.revision, draft: swapReview.preview.draft });
      const previous = mealFromSwapChanges(swapReview.preview.changes, date, slot);
      if (previous?.recipeId && previous.recipeId !== swapReview.recipe.recipeId) setSwapFeedback(previous);
      setActionMessage(t(strings.explore.replaced, { recipe: swapReview.recipe.name, slot: localSlot, date }));
      setPlanRevision(swapReview.revision + 1n);
      setCurrentRecipeId(swapReview.recipe.recipeId);
      setSwapReview(undefined);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? t(strings.explore.retryReplace, { message: reason.message }) : t(strings.explore.staleReplace));
      setSwapReview(undefined);
    } finally { setSavingRecipe(""); }
  }

  return <section aria-labelledby="explore-heading" className={scopedSlot ? "explore-page explore-page--slot" : "explore-page"}>
    <header className="explore-heading">
      <div>
        {!scopedSlot && <p>{t(strings.explore.eyebrow)}</p>}
        <h1 id="explore-heading">{t(strings.explore.heading)}</h1>
        {!scopedSlot && <span>{t(strings.explore.intro)}</span>}
      </div>
      {!scopedSlot && <Link to="/meals">{t(strings.meals.collectionTitle)}</Link>}
    </header>
    <nav className="explore-tabs" aria-label={t(strings.explore.sections)}><Link to="/meals">{t(strings.meals.collectionTitle)}</Link><span aria-current="page">{t(strings.recipe.explore)}</span></nav>
    <section aria-label={t(strings.explore.context)} className="explore-context">
      <p><span aria-hidden="true">ⓘ</span><strong>{contextLabel}</strong></p>
      {ingredientContext.length > 0 && <p><strong>{t(strings.explore.useSoon)}</strong> {ingredientContext.join(", ")}</p>}
      {activeRuleContext.length > 0 && <p><strong>{t(strings.explore.activeFoodRules)}</strong> {activeRuleContext.join(", ")}</p>}
      {ingredientContext.length > 0 && <span>{t(strings.explore.ingredientReminder)}</span>}
      {scopedSlot && <span>{t(replacing ? strings.explore.replacementContext : strings.explore.openSlotContext)}</span>}
      {state === "ready" && scopedSlot && !replacing && householdServings > 1 && <p>{t(strings.household.prepAndPersonal, { amount: householdServings, personal: 1 })}</p>}
      {slot && <details className="explore-context-details">
        <summary>{t(strings.explore.selectionDetails)}</summary>
        <p>{t(strings.explore.selectionCriteria)}</p>
      </details>}
      {(date || slot) && <Link to="/meals/explore">{t(strings.explore.leaveSlot)}</Link>}
      {ingredientContext.length > 0 && <Link to="/meals/explore">{t(strings.explore.leaveIngredients)}</Link>}
    </section>
    {state === "loading" && <div role="status" className="explore-loading"><span>{t(strings.explore.checking)}</span><div aria-hidden="true"><i /><i /><i /></div></div>}
    {(state === "error" || state === "offline") && <div className={`explore-state ${state === "offline" ? "is-warning" : "is-error"}`}><p role="alert">{error}</p><button type="button" onClick={() => window.location.reload()}>{t(strings.explore.retry)}</button></div>}
    {state === "ready" && <>
      {actionError && <p role="alert" className="explore-state is-error">{actionError} {staleContext && <Link to={staleContext.href}>{t(strings.explore.latestSlot)}</Link>}</p>}
      {staleContext && <p role="alert" className="explore-state is-warning">{t(strings.explore.staleSlot, { recipe: staleContext.currentRecipeName })} <Link to={staleContext.href}>{t(strings.explore.latestSlot)}</Link></p>}
      {actionMessage && <p role="status" className="explore-state is-success">{actionMessage} <Link to={`/week?date=${encodeURIComponent(date)}`}>{t(strings.explore.reviewWeek)}</Link></p>}
      {swapFeedback && <SwapFeedback key={`${swapFeedback.date}:${swapFeedback.slotName}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {swapReview && <section role="dialog" aria-modal="true" aria-labelledby="replacement-review-heading" className="explore-review"><h2 id="replacement-review-heading" ref={reviewHeading} tabIndex={-1}>{t(strings.explore.reviewReplacement)}</h2><p>{t(strings.explore.replacementSummary, { recipe: swapReview.recipe.name, slot: localSlot, date })}</p><ul>{swapReview.preview.changes.map((change) => <li key={`${change.date}:${change.slotName}`}>{change.date} · {mealSlotLabel(t, change.slotName)}: {change.beforeName} → {change.afterName}</li>)}</ul>
        <SwapNutrition changes={swapReview.preview.nutritionChanges} />
        {swapReview.preview.shoppingChanges.length > 0 && <section aria-label={t(strings.explore.shoppingImpact)}><h3>{t(strings.explore.shoppingChanges)}</h3><ul>{swapReview.preview.shoppingChanges.map((change) => <li key={change.key}>{t(strings.explore.shoppingLine, {
          name: change.after?.label ?? change.before?.label ?? change.key,
          before: measurement(change.before?.need),
          after: measurement(change.after?.need),
          stock: measurement(change.after?.stock ?? change.before?.stock),
          price: measurement(change.after?.price ?? change.before?.price),
        })}</li>)}</ul></section>}
        {swapReview.preview.relatedOccurrences.length > 0 && <section aria-label={t(strings.explore.relatedMeals)}><h3>{t(strings.explore.relatedMealTitle)}</h3><ul>{swapReview.preview.relatedOccurrences.map((item) => <li key={`${item.date}:${item.slotName}`}>{t(strings.explore.relatedMeal, {
          date: item.date, slot: mealSlotLabel(t, item.slotName), recipe: item.recipeName, revision: item.recipeRevision,
          lock: item.locked ? ` · ${t(strings.explore.locked)}` : "",
        })}</li>)}</ul></section>}
        {swapReview.preview.preparedBatchImpacts.length > 0 && <section aria-label={t(strings.explore.preparedImpact)}><h3>{t(strings.explore.preparedPortions)}</h3><ul>{swapReview.preview.preparedBatchImpacts.map((item) => <li key={item.batchId}>{t(strings.explore.preparedMeal, { recipe: item.recipeName, amount: item.available, unit: item.unit })}</li>)}</ul></section>}
        <OverlayActionBar className="explore-review-actions" label={t(strings.actions.replacementLabel)} maxLabelLength={24} actions={[
          { id: "confirm-replacement", label: savingRecipe ? t(strings.actions.applying) : t(strings.actions.confirmReplacement), onSelect: () => void confirmReplacement(), disabled: Boolean(savingRecipe), primary: true },
          { id: "keep-current-meal", label: t(strings.actions.keepMeal), onSelect: () => setSwapReview(undefined), disabled: Boolean(savingRecipe) },
        ]} />
      </section>}
      {!profileConfigured && <p className="explore-state is-warning">{t(strings.explore.setupMissing)}</p>}
      {showSamples && <SampleRecipe key={String(requestedSamples)} initiallyOpen={requestedSamples} />}
      <div className="explore-tools"><label htmlFor="explore-search">{t(strings.explore.searchLabel)}<input id="explore-search" type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder={t(strings.explore.searchHint)} /></label>{!scopedSlot && <span>{t(strings.explore.resultsEvidence)}</span>}</div>
      {alternatives.length === 0 ? <div className="explore-state"><h2>{savedRecipeCount === 0 ? t(strings.explore.noSavedMeals) : replacing && currentRecipeId ? t(strings.explore.noAlternatives) : t(strings.explore.noFit)}</h2><p>{savedRecipeCount === 0 ? t(strings.explore.addBeforePlanning) : t(strings.explore.reviewBeforePlanning)}</p>{blockingReasons.length > 0 && <ul aria-label={t(strings.explore.excludedReasons)}>{blockingReasons.map((reason) => <li key={`${reason.code}:${reason.rule}:${reason.reference}`}>{reason.message}{reason.rule ? ` · ${reason.rule}` : ""}</li>)}</ul>}<Link to="/meals">{t(strings.explore.reviewSaved)}</Link></div>
        : filtered.length === 0 ? <div role="status" className="explore-state"><p>{t(strings.explore.noSearchMatches, { query })}</p><button type="button" onClick={() => setQuery("")}>{t(strings.explore.clearSearch)}</button></div>
          : <ul className="explore-grid">{filtered.map((recipe) => {
            const recipePath = encodeURIComponent(recipe.recipeId);
            const headingId = `explore-recipe-${recipePath}-${recipe.recipeRevision}`;
            const recipeHref = `/recipes/${recipePath}/revisions/${recipe.recipeRevision}?return=${encodeURIComponent(returnTo)}`;
            return <li key={headingId} className="explore-card">
              <MealMediaFrame workspaceId={workspaceId} className="explore-card-art" recipeId={recipe.recipeId} recipeRevision={Number(recipe.recipeRevision)} label={recipe.name} fallbackText={t(strings.explore.noPhoto)} thumbnailOnly />
              <div className="explore-card-copy">
                <p className="explore-card-eyebrow">{t(strings.recipe.revision, { revision: recipe.recipeRevision.toString() })}</p>
                <h2 id={headingId}>{recipe.name}</h2>
                {recipe.summary && <p className="explore-card-summary">{recipe.summary}</p>}
                {!scopedSlot && <FitEvidence recipe={recipe} />}
              </div>
              {scopedSlot ? <>
                <div className="explore-card-actions">
                  <button type="button" className="explore-primary-action" aria-describedby={headingId}
                    disabled={Boolean(savingRecipe || swapReview || staleContext)}
                    onClick={() => void (replacing ? prepareReplacement(recipe) : addToOpenSlot(recipe))}>
                    {replacing
                      ? savingRecipe === recipe.recipeId ? t(strings.explore.previewPending) : t(strings.explore.previewSlot, { slot: slotLabel })
                      : savingRecipe === recipe.recipeId ? t(strings.explore.adding) : t(strings.explore.addToSlot, { slot: slotLabel })}
                  </button>
                  <Link to={recipeHref}>{t(strings.meals.openRecipe)}</Link>
                </div>
                <details className="explore-card-evidence">
                  <summary>{t(strings.explore.fitAndPreparation)}</summary>
                  <div className="explore-card-copy"><FitEvidence recipe={recipe} /></div>
                </details>
              </> : <Link className="explore-primary-action" to={recipeHref}>{t(strings.meals.openRecipe)}</Link>}
            </li>;
          })}</ul>}
    </>}
  </section>;
}
