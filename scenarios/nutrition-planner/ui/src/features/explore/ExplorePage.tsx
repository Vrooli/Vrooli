import { SwapNutrition } from "../nutrition/CoverageTable";
import { useEffect, useMemo, useRef, useState } from "react";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { applyPlan, exploreRecipes, getPlan, previewSwap, type ExploreRecipe, type PlanDraft } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { SwapFeedback } from "../preferences/MealFeedback";
import { ensureWorkspace } from "../../api/workspace";
import { MealMediaFrame } from "../media/mealMedia";
import "./explore.css";

type LoadState = "loading" | "ready" | "error" | "offline";
type ExploreSwapReview = { recipe: ExploreRecipe; revision: bigint; preview: Awaited<ReturnType<typeof previewSwap>>["preview"] };

function refreshedSlotHref(date: string, slot: string, revision: bigint, recipeId: string) {
  const params = new URLSearchParams({ date, slot, basePlanRevision: revision.toString(), expectedRecipeId: recipeId });
  if (recipeId) params.set("replace", "occurrence");
  return `/meals/explore?${params.toString()}`;
}

function FitEvidence({ recipe }: { recipe: ExploreRecipe }) {
  return <>
    <ul aria-label={`Why ${recipe.name} fits`}>
      {recipe.fitReasons.map((reason) => <li key={`${reason.code}:${reason.rule}:${reason.reference}:${reason.methodId}`}>{reason.message}</li>)}
    </ul>
    <section aria-label={`Preparation methods for ${recipe.name}`}>
      <h3>Preparation methods</h3>
      <ul>
        {recipe.methodAssessments.map((method) => <li key={method.methodId}>
          <strong>{method.methodName || method.methodId}</strong>: {method.status === "eligible" ? "Viable" : method.status === "needs_information" ? "Needs information" : "Not viable"}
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
  const returnTo = `/meals/explore${location.search}`;
  const dayLabel = date ? new Date(`${date}T12:00:00`).toLocaleDateString(undefined, { weekday: "long" }) : "";
  const slotLabel = date && slot ? `${dayLabel} ${slot}` : slot;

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
        setBlockingReasons(result.blockingReasons ?? []);
        setSavedRecipeCount(result.savedRecipeCount ?? result.candidates.length);
        setProfileConfigured(result.profileConfigured);
        setProfileRevision(result.profileRevision);
        setHouseholdServings(result.householdServings ?? 1);
        const revision = current?.draft.currentRevision ?? result.planRevision;
        setPlanRevision(revision);
        const latestSlot = current?.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
        const latestRecipeId = latestSlot?.recipeId ?? "";
        setCurrentRecipeId(latestRecipeId);
        if (current && hasExpectedTarget && latestRecipeId !== expectedRecipeId) {
          setStaleContext({ currentRecipeId: latestRecipeId, currentRecipeName: latestSlot?.recipeName ?? "no meal", href: refreshedSlotHref(date, slot, revision, latestRecipeId) });
        } else {
          setStaleContext(undefined);
        }
        setState("ready");
      }
    }).catch((reason: unknown) => {
      if (mounted) {
        const offline = typeof navigator !== "undefined" && navigator.onLine === false;
        setError(offline ? "Explore is offline. Reconnect to check your saved recipes and planning context." : reason instanceof Error ? reason.message : "Explore could not load saved meals.");
        setState(offline ? "offline" : "error");
      }
    });
    return () => { mounted = false; };
  }, [date, expectedRecipeId, hasExpectedTarget, replacing, slot]);

  const alternatives = useMemo(() => replacing ? candidates.filter((recipe) => recipe.recipeId !== currentRecipeId) : candidates, [candidates, currentRecipeId, replacing]);
  const filtered = useMemo(() => {
    const needle = query.trim().toLocaleLowerCase();
    if (!needle) return alternatives;
    return alternatives.filter((recipe) => [recipe.name, recipe.summary, ...recipe.fitReasons.map((reason) => reason.message)].some((value) => value.toLocaleLowerCase().includes(needle)));
  }, [alternatives, query]);

  const contextLabel = scopedSlot ? `Planning ${slotLabel}` : "Discover meals from your saved collection";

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
          setActionMessage(`${recipe.name} is already saved in ${slot} on ${date}.`);
          return;
        }
        setActionError("This slot now has a planned meal. Refresh the plan context and preview a replacement before changing it.");
        setPlanRevision(current.draft.currentRevision);
        setStaleContext({ currentRecipeId: target.recipeId, currentRecipeName: target.recipeName || "a saved meal", href: refreshedSlotHref(date, slot, current.draft.currentRevision, target.recipeId) });
        return;
      }
      const nextDraft: PlanDraft = {
        ...current.draft,
        occurrences: [
          ...current.draft.occurrences.filter((item) => !(item.date === date && (item.slotName || "dinner") === slot && !item.recipeId)),
          { date, slotName: slot, mode: "fixed", quantity: "1", householdQuantity: householdServings > 1 ? String(householdServings) : undefined, recipeId: recipe.recipeId, recipeRevision: Number(recipe.recipeRevision), recipeName: recipe.name, reason: recipe.fitReasons.map((reason) => reason.message).join(" "), locked: false, userSelected: true },
        ],
        inputReferences: [...new Set([
          ...current.draft.inputReferences.filter((reference) => !reference.startsWith("profile:")),
          `recipe:${recipe.recipeId}:${recipe.recipeRevision.toString()}`,
          `profile:${profileRevision.toString()}`,
        ])],
      };
      await applyPlan({ workspaceId, expectedRevision: current.draft.currentRevision, draft: nextDraft });
      setActionMessage(`${recipe.name} was added to ${slot} on ${date}.`);
      setPlanRevision(current.draft.currentRevision + 1n);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? `${reason.message} Refresh Explore before trying again.` : "The plan changed before this meal could be added. Refresh Explore and review the slot again.");
    } finally { setSavingRecipe(""); }
  }

  async function prepareReplacement(recipe: ExploreRecipe) {
    if (!date || !slot || !workspaceId || recipe.recipeId === currentRecipeId) return;
    setSavingRecipe(recipe.recipeId); setActionError(""); setActionMessage(""); setSwapFeedback(undefined);
    try {
      const result = await previewSwap({ workspaceId, expectedRevision: planRevision, date, slotName: slot, replacementRecipeId: recipe.recipeId });
      setSwapReview({ recipe, revision: result.revision, preview: result.preview });
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? `${reason.message} Refresh Explore and review the current plan.` : "The plan changed before a replacement could be previewed.");
    } finally { setSavingRecipe(""); }
  }

  async function confirmReplacement() {
    if (!swapReview || !workspaceId) return;
    setSavingRecipe(swapReview.recipe.recipeId); setActionError("");
    try {
      await applyPlan({ workspaceId, expectedRevision: swapReview.revision, draft: swapReview.preview.draft });
      const previous = mealFromSwapChanges(swapReview.preview.changes, date, slot);
      if (previous?.recipeId && previous.recipeId !== swapReview.recipe.recipeId) setSwapFeedback(previous);
      setActionMessage(`${swapReview.recipe.name} replaced the meal in ${slot} on ${date}.`);
      setPlanRevision(swapReview.revision + 1n);
      setCurrentRecipeId(swapReview.recipe.recipeId);
      setSwapReview(undefined);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? `${reason.message} Nothing was replaced. Refresh the plan and preview again.` : "The plan changed before confirmation. Nothing was replaced.");
      setSwapReview(undefined);
    } finally { setSavingRecipe(""); }
  }

  return <section aria-labelledby="explore-heading" className={scopedSlot ? "explore-page explore-page--slot" : "explore-page"}>
    <header className="explore-heading">
      <div>
        {!scopedSlot && <p>Your collection and ideas for your week</p>}
        <h1 id="explore-heading">Meals worth making</h1>
        {!scopedSlot && <span>Explore checks saved meals against your current food rules and kitchen. Nutrition, price, and stock stay unknown unless their evidence is available.</span>}
      </div>
      {!scopedSlot && <Link to="/meals">Your meals</Link>}
    </header>
    <nav className="explore-tabs" aria-label="Meals sections"><Link to="/meals">Your meals</Link><span aria-current="page">Explore</span></nav>
    <section aria-label="Planning context" className="explore-context">
      <p><span aria-hidden="true">ⓘ</span><strong>{contextLabel}</strong></p>
      {ingredientContext.length > 0 && <p><strong>Use soon ingredients:</strong> {ingredientContext.join(", ")}</p>}
      {activeRuleContext.length > 0 && <p><strong>Active food rules:</strong> {activeRuleContext.join(", ")}</p>}
      {ingredientContext.length > 0 && <span>Saved meals are still checked against your active food rules. Ingredient context is a reminder; stock amounts and meal matches are not inferred.</span>}
      {scopedSlot && <span>{t(replacing ? strings.explore.replacementContext : strings.explore.openSlotContext)}</span>}
      {state === "ready" && scopedSlot && !replacing && householdServings > 1 && <p>{t(strings.household.prepAndPersonal, { amount: householdServings, personal: 1 })}</p>}
      {slot && <details className="explore-context-details">
        <summary>{t(strings.explore.selectionDetails)}</summary>
        <p>{t(strings.explore.selectionCriteria)}</p>
      </details>}
      {(date || slot) && <Link to="/meals/explore">Browse without this slot context</Link>}
      {ingredientContext.length > 0 && <Link to="/meals/explore">Browse without ingredient context</Link>}
    </section>
    {state === "loading" && <div role="status" className="explore-loading"><span>Checking saved meals against your setup…</span><div aria-hidden="true"><i /><i /><i /></div></div>}
    {(state === "error" || state === "offline") && <div className={`explore-state ${state === "offline" ? "is-warning" : "is-error"}`}><p role="alert">{error}</p><button type="button" onClick={() => window.location.reload()}>Try again</button></div>}
    {state === "ready" && <>
      {actionError && <p role="alert" className="explore-state is-error">{actionError} {staleContext && <Link to={staleContext.href}>Review the latest slot</Link>}</p>}
      {staleContext && <p role="alert" className="explore-state is-warning">This slot changed since you opened Explore. It now contains {staleContext.currentRecipeName}; your previous choice is not applied. <Link to={staleContext.href}>Review the latest slot</Link></p>}
      {actionMessage && <p role="status" className="explore-state is-success">{actionMessage} <Link to={`/week?date=${encodeURIComponent(date)}`}>Review your week</Link></p>}
      {swapFeedback && <SwapFeedback key={`${swapFeedback.date}:${swapFeedback.slotName}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {swapReview && <section role="dialog" aria-modal="true" aria-labelledby="replacement-review-heading" className="explore-review"><h2 id="replacement-review-heading" ref={reviewHeading} tabIndex={-1}>Review this replacement</h2><p>{swapReview.recipe.name} will replace the planned meal in {slot} on {date}. The plan has not changed.</p><ul>{swapReview.preview.changes.map((change) => <li key={`${change.date}:${change.slotName}`}>{change.date} · {change.slotName}: {change.beforeName} → {change.afterName}</li>)}</ul>
        <SwapNutrition changes={swapReview.preview.nutritionChanges} />
        {swapReview.preview.shoppingChanges.length > 0 && <section aria-label="Shopping impact"><h3>Shopping changes</h3><ul>{swapReview.preview.shoppingChanges.map((change) => <li key={change.key}>{change.after?.label ?? change.before?.label ?? change.key}: need {change.before?.need ?? "unknown"} → {change.after?.need ?? "unknown"}; stock and cost remain {change.after?.stock ?? change.before?.stock ?? "unknown"} / {change.after?.price ?? change.before?.price ?? "unknown"}.</li>)}</ul></section>}
        {swapReview.preview.relatedOccurrences.length > 0 && <section aria-label="Related planned meals"><h3>Related occurrences to review</h3><ul>{swapReview.preview.relatedOccurrences.map((item) => <li key={`${item.date}:${item.slotName}`}>{item.date} · {item.slotName}: {item.recipeName}, revision {item.recipeRevision}{item.locked ? " · locked" : ""}. This occurrence is not changed by the preview.</li>)}</ul></section>}
        {swapReview.preview.preparedBatchImpacts.length > 0 && <section aria-label="Prepared meal impact"><h3>Prepared portions</h3><ul>{swapReview.preview.preparedBatchImpacts.map((item) => <li key={item.batchId}>{item.recipeName}: {item.available} {item.unit} prepared; review before replacing.</li>)}</ul></section>}
        <OverlayActionBar className="explore-review-actions" label={t(strings.actions.replacementLabel)} maxLabelLength={24} actions={[
          { id: "confirm-replacement", label: savingRecipe ? t(strings.actions.applying) : t(strings.actions.confirmReplacement), onSelect: () => void confirmReplacement(), disabled: Boolean(savingRecipe), primary: true },
          { id: "keep-current-meal", label: t(strings.actions.keepMeal), onSelect: () => setSwapReview(undefined), disabled: Boolean(savingRecipe) },
        ]} />
      </section>}
      {!profileConfigured && <p className="explore-state is-warning">Setup is not applied yet. These saved meals are checked only against the evidence on each recipe; they do not reflect food rules you have not entered.</p>}
      <div className="explore-tools"><label htmlFor="explore-search">Search eligible saved meals<input id="explore-search" type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search: meal or ingredient" /></label>{!scopedSlot && <span>Results reflect saved recipe evidence</span>}</div>
      {alternatives.length === 0 ? <div className="explore-state"><h2>{savedRecipeCount === 0 ? "No saved meals to explore yet" : replacing && currentRecipeId ? "No other saved meals fit this slot" : "No saved meals fit yet"}</h2><p>{savedRecipeCount === 0 ? "Explore only uses recipes saved in this workspace. Add a meal to your collection before planning." : "Review your saved meals and food rules before choosing a meal."}</p>{blockingReasons.length > 0 && <ul aria-label="Why saved meals were excluded">{blockingReasons.map((reason) => <li key={`${reason.code}:${reason.rule}:${reason.reference}`}>{reason.message}{reason.rule ? ` · ${reason.rule}` : ""}</li>)}</ul>}<Link to="/meals">Review saved meals</Link></div>
        : filtered.length === 0 ? <div role="status" className="explore-state"><p>No eligible saved meals match “{query}”.</p><button type="button" onClick={() => setQuery("")}>Clear search</button></div>
          : <ul className="explore-grid">{filtered.map((recipe) => {
            const recipePath = encodeURIComponent(recipe.recipeId);
            const headingId = `explore-recipe-${recipePath}-${recipe.recipeRevision}`;
            const recipeHref = `/recipes/${recipePath}/revisions/${recipe.recipeRevision}?return=${encodeURIComponent(returnTo)}`;
            return <li key={headingId} className="explore-card">
              <MealMediaFrame workspaceId={workspaceId} className="explore-card-art" recipeId={recipe.recipeId} recipeRevision={Number(recipe.recipeRevision)} label={recipe.name} fallbackText="Recipe photo unavailable" thumbnailOnly />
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
                      ? savingRecipe === recipe.recipeId ? "Preparing preview…" : `Preview replacing ${slotLabel}`
                      : savingRecipe === recipe.recipeId ? "Adding…" : `＋ Add to ${slotLabel}`}
                  </button>
                  <Link to={recipeHref}>Open recipe</Link>
                </div>
                <details className="explore-card-evidence">
                  <summary>{t(strings.explore.fitAndPreparation)}</summary>
                  <div className="explore-card-copy"><FitEvidence recipe={recipe} /></div>
                </details>
              </> : <Link className="explore-primary-action" to={recipeHref}>Open recipe</Link>}
            </li>;
          })}</ul>}
    </>}
  </section>;
}
