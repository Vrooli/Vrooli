import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useMemo, useRef, useState } from "react";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { mealSlotLabel } from "../meals/mealSlot";
import { Link, useSearchParams } from "react-router-dom";
import { applyPlan, exploreRecipes, getPlan, previewSwap, type ExploreRecipe, type PlanDraft, type PlanOccurrence } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { SwapFeedback } from "../preferences/MealFeedback";
import { ensureWorkspace } from "../../api/workspace";
import { MealMediaFrame } from "../media/mealMedia";
import { forkRecipeDraft, getStarterRecipe, saveStarterRecipe, setRecipeFavorite } from "../../api/recipes";
import { ExploreFilters } from "./ExploreFilters";
import { ExploreSelection } from "./ExploreSelection";
import { StarterRecipeReview } from "./StarterRecipeReview";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { ExploreReplacementReview } from "./ExploreReplacementReview";
import { exploreFilterNames, methodMatches, type ExploreFilter } from "./exploreFilters";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Bookmark, Plus } from "lucide-react";
import "./explore.css";

type LoadState = "loading" | "ready" | "error" | "offline";
type StarterReview = { candidate: ExploreRecipe; recipe?: Recipe; loading?: boolean; busy?: boolean; error?: string };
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

function refreshedSlotHref(current: URLSearchParams, date: string, slot: string, revision: bigint, target?: PlanOccurrence) {
  const params = new URLSearchParams(current);
  params.set("date", date);
  params.set("slot", slot);
  params.set("basePlanRevision", revision.toString());
  params.set("expectedRecipeId", target?.recipeId ?? "");
  params.delete("occurrenceId");
  if (target?.recipeId) {
    params.set("replace", "occurrence");
    if (target.recipeRevision) params.set("expectedRecipeRevision", String(target.recipeRevision));
  } else {
    params.delete("replace");
    params.delete("expectedRecipeRevision");
  }
  return `/meals/explore?${params.toString()}`;
}

function weekContaining(date: string) {
  const seed = date ? new Date(`${date}T12:00:00`) : new Date();
  const monday = new Date(seed);
  monday.setDate(seed.getDate() - (seed.getDay() + 6) % 7);
  const sunday = new Date(monday);
  sunday.setDate(monday.getDate() + 6);
  const localDay = (day: Date) => new Intl.DateTimeFormat("sv-SE", { year: "numeric", month: "2-digit", day: "2-digit" }).format(day);
  return { fromDate: localDay(monday), toDate: localDay(sunday) };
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
  const [searchParams, setSearchParams] = useSearchParams();
  const compact = useMediaQuery("(max-width: 767px)");
  const [state, setState] = useState<LoadState>("loading");
  const [error, setError] = useState("");
  const [candidates, setCandidates] = useState<ExploreRecipe[]>([]);
  const [starterReview, setStarterReview] = useState<StarterReview>();
  const [starterOpen, setStarterOpen] = useState(false);
  const [starterSaved, setStarterSaved] = useState("");
  const starterTrigger = useRef<HTMLButtonElement>(null);
  const replacementTrigger = useRef<HTMLButtonElement>(null);
  const starterReceipt = useRef<HTMLParagraphElement>(null);
  const [refreshDiscovery, setRefreshDiscovery] = useState(0);
  const [blockingReasons, setBlockingReasons] = useState<ExploreRecipe["fitReasons"]>([]);
  const [savedRecipeCount, setSavedRecipeCount] = useState(0);
  const [workspaceId, setWorkspaceId] = useState("");
  const requestedWorkspace = searchParams.get("workspace");
  const [profileConfigured, setProfileConfigured] = useState(false);
  const [profileRevision, setProfileRevision] = useState(0n);
  const [householdServings, setHouseholdServings] = useState(1);
  const [planRevision, setPlanRevision] = useState(0n);
  const [currentTarget, setCurrentTarget] = useState<PlanOccurrence>();
  const currentRecipeId = currentTarget?.recipeId ?? "";
  const query = searchParams.get("q") ?? "";
  const selectedId = searchParams.get("selected");
  const [collectionBusy, setCollectionBusy] = useState(false);
  const [collectionError, setCollectionError] = useState("");
  const [forks, setForks] = useState<Record<string, string>>({});
  const forkKeys = useRef(new Map<string, string>());
  const [targets, setTargets] = useState<{ revision: bigint; occurrences: PlanOccurrence[] }>();
  const [targetError, setTargetError] = useState("");
  const [targetsLoading, setTargetsLoading] = useState(false);
  const [targetsOpen, setTargetsOpen] = useState(false);
  const [swapFeedback, setSwapFeedback] = useState<PreferenceMeal>();
  const [actionMessage, setActionMessage] = useState("");
  const [actionError, setActionError] = useState("");
  const [savingRecipe, setSavingRecipe] = useState("");
  const [staleContext, setStaleContext] = useState<{ currentRecipeName: string; target?: PlanOccurrence; revision: bigint }>();
  const [swapReview, setSwapReview] = useState<ExploreSwapReview>();
  const focusSelection = useRef(false);
  const date = searchParams.get("date") ?? "";
  const slot = searchParams.get("slot") ?? "";
  const scopedSlot = Boolean(date && slot);
  const requestedReplacement = searchParams.has("occurrenceId") || Boolean(searchParams.get("replace"));
  const replacing = Boolean(currentRecipeId) || requestedReplacement;
  const hasExpectedTarget = searchParams.has("expectedRecipeId");
  const expectedRecipeId = searchParams.get("expectedRecipeId") ?? "";
  const expectedRecipeRevision = searchParams.get("expectedRecipeRevision");
  const requestedPlanRevision = searchParams.get("basePlanRevision");
  const ingredientContext = (searchParams.get("ingredients") ?? "").split(",").map((value) => value.trim()).filter(Boolean);
  const activeRuleContext = (searchParams.get("rules") ?? "").split(",").map((value) => value.trim()).filter(Boolean);
  const requestedSamples = searchParams.get("samples") === "1";
  const activeFilters = new Set(exploreFilterNames.filter((filter) => searchParams.getAll("filter").includes(filter) && (filter !== "ingredients" || ingredientContext.length > 0)));
  const quick = activeFilters.has("quick");
  const stovetop = activeFilters.has("stovetop");
  const slotHref = (target: PlanOccurrence, revision: bigint, recipeId?: string) => {
    const params = new URLSearchParams(searchParams);
    if (recipeId) params.set("selected", recipeId);
    return refreshedSlotHref(params, target.date, target.slotName || "dinner", revision, target);
  };
  function updateGallery(next: (params: URLSearchParams) => void, replace = false) {
    const params = new URLSearchParams(searchParams);
    next(params);
    setSearchParams(params, { replace, preventScrollReset: true });
  }
  const dayLabel = date ? new Date(`${date}T12:00:00`).toLocaleDateString(getCurrentLocale(), { weekday: "long" }) : "";
  const localSlot = mealSlotLabel(t, slot);
  const slotLabel = date && slot ? t(strings.explore.slotDay, { day: dayLabel, slot: localSlot }) : localSlot;

  useEffect(() => {
    let mounted = true;
    setState("loading");
    void ensureWorkspace().then(async (workspace) => {
      const [result, current] = await Promise.all([
        exploreRecipes(workspace.id, date || undefined, slot || undefined),
        date && slot ? getPlan({ workspaceId: workspace.id, fromDate: date, toDate: date }, { fresh: true }) : undefined,
      ]);
      return { workspace, result, current };
    }).then(({ workspace, result, current }) => {
      if (mounted) {
        setWorkspaceId(workspace.id);
        setCandidates([...result.candidates, ...result.starterCandidates]);
        setBlockingReasons(result.blockingReasons);
        setSavedRecipeCount(result.savedRecipeCount);
        setProfileConfigured(result.profileConfigured);
        setProfileRevision(result.profileRevision);
        setHouseholdServings(result.householdServings ?? 1);
        const revision = current?.draft.currentRevision ?? result.planRevision;
        setPlanRevision(revision);
        const latestSlot = current?.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
        const latestRecipeId = latestSlot?.recipeId ?? "";
        setCurrentTarget(latestSlot);
        if (current && hasExpectedTarget && (latestRecipeId !== expectedRecipeId || (expectedRecipeRevision && String(latestSlot?.recipeRevision) !== expectedRecipeRevision))) {
          setStaleContext({ target: latestSlot, currentRecipeName: latestSlot?.recipeName ?? t(strings.explore.noMeal), revision });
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
  }, [date, expectedRecipeId, expectedRecipeRevision, hasExpectedTarget, requestedPlanRevision, requestedWorkspace, refreshDiscovery, slot, t]);

  useEffect(() => {
    if (state === "ready" && starterSaved) starterReceipt.current?.focus();
  }, [state, starterSaved]);

  const alternatives = useMemo(() => replacing ? candidates.filter((recipe) => recipe.recipeId !== currentRecipeId || recipe.recipeId === selectedId) : candidates, [candidates, currentRecipeId, replacing, selectedId]);
  const showSamples = !date && !slot && !replacing && ingredientContext.length === 0 && activeRuleContext.length === 0
    && (requestedSamples || alternatives.length === 0);
  const needle = query.trim().toLocaleLowerCase();
  const requestedIngredients = new Set(ingredientContext.map((name) => name.toLocaleLowerCase()));
  const filtered = alternatives.filter((recipe) => {
    const ingredientNames = recipe.ingredientNames ?? [];
    return (!needle || [recipe.name, recipe.summary, ...ingredientNames].some((value) => value.toLocaleLowerCase().includes(needle)))
      && (!(quick || stovetop) || recipe.methodAssessments.some((method) => methodMatches(method, quick, stovetop)))
      && (!activeFilters.has("favorites") || recipe.favorite)
      && (!activeFilters.has("ingredients") || [...ingredientNames, ...recipe.ingredientIds ?? []].some((name) => requestedIngredients.has(name.trim().toLocaleLowerCase())));
  });
  const selected = filtered.find((recipe) => recipe.recipeId === selectedId) ?? filtered[0];
  useEffect(() => {
    if (!focusSelection.current) return;
    focusSelection.current = false;
    document.querySelector<HTMLElement>(".explore-featured h2")?.focus();
  }, [selected?.recipeId]);
  const more = filtered.filter((recipe) => recipe !== selected);
  const contextLabel = scopedSlot ? t(strings.explore.contextTitle, { slot: slotLabel }) : t(strings.explore.discover);
  const selectionParams = new URLSearchParams(searchParams);
  if (selected && (selectedId || filtered.length > 1)) selectionParams.set("selected", selected.recipeId);
  const latestSlotHref = staleContext && refreshedSlotHref(selectionParams, date, slot, staleContext.revision, staleContext.target);
  const returnTo = `/meals/explore${selectionParams.size ? `?${selectionParams}` : ""}`;
  const exitContext = new URLSearchParams(selectionParams);
  for (const key of (scopedSlot
    ? ["date", "slot", "basePlanRevision", "expectedRecipeId", "expectedRecipeRevision", "occurrenceId", "replace"]
    : ["ingredients", "rules"])) exitContext.delete(key);
  if (!scopedSlot) exitContext.delete("filter", "ingredients");
  const discoveryHref = `/meals/explore${exitContext.size ? `?${exitContext}` : ""}`;

  async function openStarter(candidate: ExploreRecipe) {
    const source = candidate.curatedSource;
    if (!source) return;
    setStarterSaved("");
    setStarterReview({ candidate, loading: true });
    setStarterOpen(true);
    try {
      const recipe = await getStarterRecipe({ workspaceId, sourceKey: source.key, sourceRevision: source.revision });
      setStarterReview((current) => current?.candidate === candidate ? { candidate, recipe } : current);
    } catch {
      setStarterReview((current) => current?.candidate === candidate ? { candidate, error: t(strings.explore.starter.previewFailed) } : current);
    }
  }

  async function confirmStarter() {
    const recipe = starterReview?.recipe;
    const source = recipe?.curatedSource;
    if (!starterOpen || !starterReview || starterReview.busy || !source) return;
    setStarterReview({ ...starterReview, busy: true, error: undefined });
    try {
      const saved = await saveStarterRecipe({ workspaceId, sourceKey: source.key, sourceRevision: source.revision });
      setStarterOpen(false);
      setStarterSaved(t(strings.explore.starter.saved, { name: saved.name }));
      updateGallery((params) => params.set("selected", saved.id), true);
      setRefreshDiscovery((value) => value + 1);
    } catch {
      setStarterReview({ ...starterReview, busy: false, error: t(strings.explore.starter.saveFailed) });
    }
  }

  async function changeFavorite(recipe: ExploreRecipe) {
    setCollectionError("");
    setCollectionBusy(true);
    try {
      const favorite = await setRecipeFavorite(workspaceId, recipe.recipeId, !recipe.favorite);
      setCandidates((items) => items.map((item) => item.recipeId === recipe.recipeId ? { ...item, favorite } : item));
    } catch {
      setCollectionError(t(strings.explore.favoriteFailed));
    } finally { setCollectionBusy(false); }
  }

  async function adaptRecipe(recipe: ExploreRecipe) {
    const source = `${recipe.recipeId}:${recipe.recipeRevision}`;
    const idempotencyKey = forkKeys.current.get(source) ?? crypto.randomUUID();
    forkKeys.current.set(source, idempotencyKey);
    setCollectionError("");
    setCollectionBusy(true);
    try {
      const draft = await forkRecipeDraft({ workspaceId, sourceId: recipe.recipeId, sourceRevision: recipe.recipeRevision, name: t(strings.explore.adaptName, { name: recipe.name }), idempotencyKey });
      setForks((current) => ({ ...current, [source]: `/meals?status=drafts&selected=${encodeURIComponent(draft.id)}` }));
    } catch {
      setCollectionError(t(strings.explore.adaptFailed));
    } finally { setCollectionBusy(false); }
  }

  async function chooseReplacement() {
    setTargetsOpen(true);
    setTargets(undefined);
    setTargetError("");
    setTargetsLoading(true);
    try {
      const current = await getPlan({ workspaceId, ...weekContaining(date) }, { fresh: true });
      setTargets({
        revision: current.draft.currentRevision,
        occurrences: current.draft.occurrences.filter((occurrence) => occurrence.recipeId && !occurrence.locked && occurrence.recipeId !== selected?.recipeId),
      });
    } catch {
      setTargetError(t(strings.explore.targetsFailed));
    } finally { setTargetsLoading(false); }
  }

  function commitContext(target: PlanOccurrence, revision: bigint) {
    setPlanRevision(revision);
    setCurrentTarget(target);
    const params = new URLSearchParams(slotHref(target, revision, target.recipeId).split("?")[1]);
    setSearchParams(params, { replace: true, preventScrollReset: true });
  }

  async function refreshAfterConflict(reason: unknown) {
    if (!(reason instanceof ConnectError) || reason.code !== Code.Aborted) return;
    try {
      const current = await getPlan({ workspaceId, fromDate: date, toDate: date }, { fresh: true });
      const target = current.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
      setStaleContext({ target, currentRecipeName: target?.recipeName || t(strings.explore.noMeal), revision: current.draft.currentRevision });
    } catch {
      // Keep the original conflict visible if the newest plan cannot be loaded.
    }
  }

  async function addToOpenSlot(recipe: ExploreRecipe) {
    if (!date || !slot || !workspaceId) return;
    setSavingRecipe(recipe.recipeId); setActionError(""); setActionMessage(""); setSwapFeedback(undefined);
    try {
      // ApplyPlan validates the full saved draft, including locked occurrences
      // on other dates. Read the complete supported date domain so this focused
      // slot update retains those occurrences and their snapshots.
      const current = await getPlan({ workspaceId, fromDate: "0001-01-01", toDate: "9999-12-31" }, { fresh: true });
      const target = current.draft.occurrences.find((item) => item.date === date && (item.slotName || "dinner") === slot);
      if (target?.recipeId) {
        if (target.recipeId === recipe.recipeId && target.recipeRevision === Number(recipe.recipeRevision)) {
          setActionMessage(t(strings.explore.alreadySaved, { recipe: recipe.name, slot: localSlot, date }));
          return;
        }
        setActionError(t(strings.explore.slotNowOccupied));
        setPlanRevision(current.draft.currentRevision);
        setStaleContext({ target, currentRecipeName: target.recipeName || t(strings.explore.savedMeal), revision: current.draft.currentRevision });
        return;
      }
      const occurrence = { date, slotName: slot, mode: "fixed", recipeId: recipe.recipeId, recipeRevision: Number(recipe.recipeRevision), recipeName: recipe.name, reason: recipe.fitReasons.map((reason) => reason.message).join(" "), locked: false, userSelected: true };
      const retainedGap = current.draft.unresolved.find((item) => item.date === date && item.slotName === slot && item.code === "dependent_leftover_unresolved");
      const nextDraft: PlanDraft = {
        ...current.draft,
        unresolved: current.draft.unresolved.filter((item) => item !== retainedGap),
        occurrences: [
          ...current.draft.occurrences.filter((item) => !(item.date === date && (item.slotName || "dinner") === slot && !item.recipeId)),
          { ...occurrence, quantity: retainedGap?.quantity ?? "1", householdQuantity: retainedGap ? retainedGap.householdQuantity : householdServings > 1 ? String(householdServings) : undefined },
        ],
        inputReferences: [...new Set([
          ...current.draft.inputReferences.filter((reference) => !reference.startsWith("profile:")),
          `recipe:${recipe.recipeId}:${recipe.recipeRevision.toString()}`,
          `profile:${profileRevision.toString()}`,
        ])],
      };
      const result = await applyPlan({ workspaceId, expectedRevision: current.draft.currentRevision, draft: nextDraft });
      setActionMessage(t(strings.explore.added, { recipe: recipe.name, slot: localSlot, date }));
      commitContext(occurrence, result.revision);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? t(strings.explore.retryAdd, { message: reason.message }) : t(strings.explore.staleAdd));
      await refreshAfterConflict(reason);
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
      await refreshAfterConflict(reason);
    } finally { setSavingRecipe(""); }
  }

  async function confirmReplacement() {
    if (!swapReview || !workspaceId) return;
    setSavingRecipe(swapReview.recipe.recipeId); setActionError("");
    try {
      const result = await applyPlan({ workspaceId, expectedRevision: swapReview.revision, draft: swapReview.preview.draft });
      const previous = mealFromSwapChanges(swapReview.preview.changes, date, slot);
      if (previous?.recipeId && previous.recipeId !== swapReview.recipe.recipeId) setSwapFeedback(previous);
      setActionMessage(t(strings.explore.replaced, { recipe: swapReview.recipe.name, slot: localSlot, date }));
      const applied = swapReview.preview.draft.occurrences.find((item) => item.date === date && item.slotName === slot);
      if (applied) commitContext(applied, result.revision);
      setSwapReview(undefined);
    } catch (reason: unknown) {
      setActionError(reason instanceof Error ? t(strings.explore.retryReplace, { message: reason.message }) : t(strings.explore.staleReplace));
      await refreshAfterConflict(reason);
      setSwapReview(undefined);
    } finally { setSavingRecipe(""); }
  }

  function dismissReplacement() {
    setSwapReview(undefined);
    requestAnimationFrame(() => replacementTrigger.current?.focus());
  }

  const planAction = selected?.curatedSource
    ? <button type="button" className="explore-primary-action" ref={starterTrigger} aria-describedby="explore-plan-name" onClick={() => void openStarter(selected)}>
        <Bookmark size={16} aria-hidden="true" />{t(strings.explore.starter.reviewAction)}
      </button>
    : selected && scopedSlot && (currentRecipeId === selected.recipeId
              ? <p className="explore-planned">{t(strings.explore.alreadyPlanned, { slot: slotLabel })}</p>
              : <button type="button" className="explore-primary-action" aria-describedby="explore-plan-name"
                  ref={replacing ? replacementTrigger : undefined}
                  disabled={Boolean(savingRecipe || swapReview || staleContext || currentTarget?.locked)}
                  onClick={() => void (replacing ? prepareReplacement(selected) : addToOpenSlot(selected))}>
                  {replacing
                    ? savingRecipe ? t(strings.explore.previewPending) : t(strings.explore.previewSlot, { slot: slotLabel })
                    : savingRecipe ? t(strings.explore.adding) : t(strings.explore.addToSlot, { slot: slotLabel })}
                </button>);

  return <section aria-labelledby="explore-heading" className={scopedSlot ? "explore-page explore-page--slot" : "explore-page"}>
    <header className="explore-heading">
      <div><h1 id="explore-heading">{t(strings.explore.heading)}</h1><span>{t(strings.explore.eyebrow)}</span></div>
    </header>
    <div className="explore-nav">
      <nav className="explore-tabs" aria-label={t(strings.explore.sections)}><Link to="/meals">{t(strings.meals.collectionTitle)}</Link><span aria-current="page">{t(strings.recipe.explore)}</span></nav>
      <Link className="explore-text-button" to="/meals#meal-name"><Plus size={16} aria-hidden="true" />{t(strings.meals.addMeal)}</Link>
    </div>
    {(scopedSlot || ingredientContext.length > 0 || activeRuleContext.length > 0) && <section aria-label={t(strings.explore.context)} className="explore-context">
      <p><span aria-hidden="true">ⓘ</span><strong>{contextLabel}</strong></p>
      {scopedSlot && <span>{t(replacing ? strings.explore.replacementContext : strings.explore.openSlotContext)}</span>}
      {state === "ready" && scopedSlot && !replacing && householdServings > 1 && <p className="explore-portions">{t(strings.household.prepAndPersonal, { amount: householdServings, personal: 1 })}</p>}
      {scopedSlot ? <details className="explore-context-details">
        <summary>{t(strings.explore.selectionDetails)}</summary>
        <p>{t(strings.explore.selectionCriteria)}</p>
        {ingredientContext.length > 0 && <p><strong>{t(strings.explore.useSoon)}</strong> {ingredientContext.join(", ")}</p>}
        {activeRuleContext.length > 0 && <p><strong>{t(strings.explore.activeFoodRules)}</strong> {activeRuleContext.join(", ")}</p>}
        <Link to={discoveryHref}>{t(strings.explore.leaveSlot)}</Link>
      </details> : <>
        {ingredientContext.length > 0 && <p><strong>{t(strings.explore.useSoon)}</strong> {ingredientContext.join(", ")}</p>}
        {activeRuleContext.length > 0 && <p><strong>{t(strings.explore.activeFoodRules)}</strong> {activeRuleContext.join(", ")}</p>}
        {ingredientContext.length > 0 && <><span>{t(strings.explore.ingredientReminder)}</span><Link to={discoveryHref}>{t(strings.explore.leaveIngredients)}</Link></>}
      </>}
    </section>}
    {state === "loading" && <div role="status" className="explore-loading"><span>{t(strings.explore.checking)}</span><div aria-hidden="true"><i /><i /><i /></div></div>}
    {(state === "error" || state === "offline") && <div className={`explore-state ${state === "offline" ? "is-warning" : "is-error"}`}><p role="alert">{error}</p><button type="button" onClick={() => window.location.reload()}>{t(strings.explore.retry)}</button></div>}
    {state === "ready" && <>
      {actionError && !latestSlotHref && <p role="alert" className="explore-state is-error">{actionError}</p>}
      {staleContext && latestSlotHref && <p role="alert" className="explore-state is-warning">{t(strings.explore.staleSlot, { recipe: staleContext.currentRecipeName })} <Link to={latestSlotHref}>{t(strings.explore.latestSlot)}</Link></p>}
      {actionMessage && <p role="status" className="explore-state is-success">{actionMessage} <Link to={`/week?date=${encodeURIComponent(date)}`}>{t(strings.explore.reviewWeek)}</Link></p>}
      {swapFeedback && <SwapFeedback key={`${swapFeedback.date}:${swapFeedback.slotName}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {swapReview && <ExploreReplacementReview recipeName={swapReview.recipe.name} date={date} slotName={localSlot}
        preview={swapReview.preview} busy={Boolean(savingRecipe)}
        onConfirm={() => void confirmReplacement()} onClose={dismissReplacement} />}
      {!profileConfigured && <p className="explore-state is-warning">{t(strings.explore.setupMissing)}</p>}
      {showSamples && <SampleRecipe key={String(requestedSamples)} initiallyOpen={requestedSamples} />}
      {starterSaved && <p role="status" ref={starterReceipt} tabIndex={-1} className="explore-state is-success">{starterSaved}</p>}
      {collectionError && <p role="alert" className="explore-state is-error">{collectionError}</p>}
      <ExploreFilters query={query} active={activeFilters} hasIngredients={ingredientContext.length > 0}
        onSearch={(value) => updateGallery((params) => { if (value) params.set("q", value); else params.delete("q"); }, true)}
        onToggle={(filter: ExploreFilter) => updateGallery((params) => {
          params.delete("filter");
          if (activeFilters.has(filter)) activeFilters.delete(filter); else activeFilters.add(filter);
          for (const name of activeFilters) params.append("filter", name);
        })} />
      {alternatives.length === 0 ? <div className="explore-state"><h2>{savedRecipeCount === 0 ? t(strings.explore.noSavedMeals) : replacing && currentRecipeId ? t(strings.explore.noAlternatives) : t(strings.explore.noFit)}</h2><p>{savedRecipeCount === 0 ? t(strings.explore.addBeforePlanning) : t(strings.explore.reviewBeforePlanning)}</p>{blockingReasons.length > 0 && <ul aria-label={t(strings.explore.excludedReasons)}>{blockingReasons.map((reason) => <li key={`${reason.code}:${reason.rule}:${reason.reference}:${reason.methodId}`}>{reason.message}{reason.rule ? ` · ${reason.rule}` : ""}</li>)}</ul>}<Link to="/meals">{t(strings.explore.reviewSaved)}</Link></div>
        : !selected ? <div role="status" className="explore-state">
          <p>{t(query && activeFilters.size === 0 ? strings.explore.noSearchMatches : strings.explore.noFilterMatches, { query })}</p>
          {activeFilters.size > 0 && <button type="button" onClick={() => updateGallery((params) => params.delete("filter"))}>{t(strings.explore.clearFilters)}</button>}
        </div> : <>
          <ExploreSelection key={selected.recipeId} recipe={selected} workspaceId={workspaceId} returnTo={returnTo}
            quick={quick} stovetop={stovetop} busy={collectionBusy}
            forkHref={forks[`${selected.recipeId}:${selected.recipeRevision}`]}
            onFavorite={() => void changeFavorite(selected)}
            onAdapt={() => void adaptRecipe(selected)} onChooseReplacement={() => void chooseReplacement()}
            compact={compact} planAction={planAction}
            contextAction={scopedSlot && <li><div><strong>{t(strings.explore.planningTarget)}</strong>
              <p>{slotLabel} · {currentTarget?.recipeName || t(strings.explore.openTarget)}{currentTarget?.locked && ` · ${t(strings.explore.locked)}`}</p></div></li>}
            evidence={scopedSlot
              ? <details className="explore-card-evidence"><summary>{t(strings.explore.fitAndPreparation)}</summary><div className="explore-card-copy"><FitEvidence recipe={selected} /></div></details>
              : <FitEvidence recipe={selected} />} />
          <span className="sr-only" id="explore-plan-name">{selected.name}</span>
          {more.length > 0 && <section className="explore-more" aria-labelledby="explore-more-heading">
            <h2 id="explore-more-heading">{t(strings.explore.moreMeals)}</h2>
            <ul>{more.map((recipe) => <li key={recipe.recipeId}>
              <button type="button" className="explore-more-card" aria-label={recipe.name} onClick={() => {
                focusSelection.current = true;
                updateGallery((params) => params.set("selected", recipe.recipeId));
              }}>
                <MealMediaFrame workspaceId={workspaceId} className="explore-card-art" recipeId={recipe.recipeId} recipeRevision={Number(recipe.recipeRevision)} label={recipe.name} fallbackText={t(strings.explore.noPhoto)} thumbnailOnly />
                <span>{recipe.name}{recipe.curatedSource && <small>{t(strings.explore.starter.label)}</small>}</span>
              </button>
            </li>)}</ul>
          </section>}
        </>}
      {compact && planAction && <div className="explore-phone-plan">{planAction}</div>}
      <ResponsiveDialog open={targetsOpen} onClose={() => setTargetsOpen(false)} title={t(strings.explore.chooseSlot)} closeLabel={t(strings.actions.cancel)}>
        <p>{t(strings.explore.chooseSlotHelp)}</p>
        {targetsLoading && <p role="status">{t(strings.explore.checking)}</p>}
        {targetError && <p role="alert">{targetError}</p>}
        {targets && (targets.occurrences.length === 0 ? <p>{t(strings.explore.noReplaceableSlots)}</p> : <ul className="explore-target-list">
          {targets.occurrences.map((target) => <li key={`${target.date}:${target.slotName}`}>
            <Link to={slotHref(target, targets.revision, selected?.recipeId)} onClick={() => { setTargetsOpen(false); setActionMessage(""); setActionError(""); }}>
              <strong>{t(strings.explore.slotDay, { day: new Date(`${target.date}T12:00:00`).toLocaleDateString(getCurrentLocale(), { weekday: "long" }), slot: mealSlotLabel(t, target.slotName ?? "dinner") })}</strong>
              <span>{target.recipeName}</span>
            </Link>
          </li>)}
        </ul>)}
      </ResponsiveDialog>
    </>}
      {starterReview && <StarterRecipeReview open={starterOpen} title={starterReview.candidate.name} state={starterReview} trigger={starterTrigger}
        onClose={() => setStarterOpen(false)} onSave={() => void confirmStarter()} onRetry={() => void openStarter(starterReview.candidate)} />}
  </section>;
}
