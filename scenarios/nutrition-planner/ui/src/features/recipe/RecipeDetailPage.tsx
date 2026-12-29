import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { ArrowLeft, ChefHat, FileDown, Heart, Info, Minus, Plus } from "lucide-react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import type { Recipe, RecipeMethod } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { isPlannedCookSession, plannedCookSessionID, plannedCookSessionSource } from "../../lib/prepLinks";
import { ensureWorkspace } from "../../api/workspace";
import { applyPlan, getPlan, previewMealPortions } from "../../api/planning";
import { getRecipeRevision, setRecipeFavorite } from "../../api/recipes";
import { exportRecipePDF } from "../../api/portability";
import { listCookingSessions, startCookingSession, type CookingSession } from "../../api/cooking";
import { MealMediaFrame } from "../media/mealMedia";
import { buildMethodGraph, isValidYield, methodTiming, readableName, servingUnitForAmount, type MethodGraph } from "./methodGraph";
import { IngredientList, RecipeMap, StepDetails } from "./RecipeMap";
import { exceedsYield, plannedPortions } from "./scaling";
import { RecipeNutrition, RecipePortionComparison, RecipeScaleReview, RecipeSource } from "./RecipeEvidence";
import "./recipe.css";

const views = [
  { id: "read", label: strings.recipe.reading },
  { id: "map", label: strings.recipe.map },
  { id: "nutrition", label: strings.recipe.nutrition },
  { id: "notes", label: strings.recipe.notes },
] as const;
type View = typeof views[number]["id"];

function MethodRequirements({ method }: { method: RecipeMethod }) {
  const { t } = useTranslation();
  const requirements = [
    [t(strings.recipe.preparationType), method.preparationMode],
    [t(strings.recipe.requiredAppliances), method.requiredAppliances.join(", ")],
    [t(strings.recipe.requiredCookware), method.requiredCookware.join(", ")],
    [t(strings.recipe.requiredTools), method.requiredTools.join(", ")],
    [t(strings.recipe.requiredFunctions), method.requiredDeviceFunctions.join(", ")],
    [t(strings.capture.methodCapacity), method.maxBatchServings],
  ].filter(([, value]) => value);
  if (!requirements.length) return null;
  return <details className="recipe-panel"><summary>{t(strings.recipe.methodEquipment)}</summary>
    <dl className="recipe-step-settings">{requirements.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{readableName(value ?? "")}</dd></div>)}</dl>
  </details>;
}

function RecipeReading({ graph, checked, onCheck, onStepFocus, showDisplayScale }: { graph: MethodGraph; checked: ReadonlySet<string>; onCheck: (id: string) => void; onStepFocus: (index: number, node: HTMLHeadingElement | null) => void; showDisplayScale: boolean }) {
  const { t } = useTranslation();
  return <div className="recipe-reading">
    <section className="recipe-panel recipe-reading-ingredients">
      <h2>{t(strings.recipe.ingredients)}</h2>
      <IngredientList graph={graph} checklist={{ checked, onCheck }} />
    </section>
    <section className="recipe-reading-method"><h2>{t(strings.recipe.method)}</h2>
      {graph.steps.length > 0 && <ol className="recipe-step-cards">{graph.steps.map((action, index) =>
        <li className="recipe-reading-step" key={action.step.id}>
          <h3 tabIndex={-1} ref={(node) => onStepFocus(index, node)}><span>{action.number}.</span> {action.title}</h3>
          <StepDetails action={action} />
        </li>)}</ol>}
      {showDisplayScale && <p className="recipe-display-note"><Info size={17} aria-hidden /> {t(strings.recipe.displayScale)}</p>}
    </section>
  </div>;
}

function shiftYield(value: string, delta: number) {
  const [whole, fraction] = value.split(".");
  return [Number(whole) + delta, fraction].filter((part) => part !== undefined).join(".");
}

export function RecipeDetailPage() {
  const { id, revision } = useParams();
  const [query] = useSearchParams();
  return <RecipeDetail key={`${id}:${revision}:${query}`} />;
}

function RecipeDetail() {
  const { id = "", revision = "" } = useParams();
  const { t, i18n } = useTranslation();
  const [query] = useSearchParams();
  const requestedMethod = query.get("method");
  const requestedYield = query.get("yield") ?? "";
  const requestedReturn = query.get("return") ?? "";
  const sourceDate = query.get("sourceDate") ?? "";
  const sourceSlot = query.get("sourceSlot") ?? "";
  const hasPlannedSource = /^\d{4}-\d{2}-\d{2}$/.test(sourceDate) && sourceSlot.length > 0 && sourceSlot.length <= 100;
  const returnPath = /^\/(meals|week|today|kitchen)(?:[/?#]|$)/.test(requestedReturn) ? requestedReturn : "/meals";
  const backLabel = returnPath.startsWith("/meals/explore") ? t(strings.recipe.explore) : returnPath.startsWith("/week") ? t(strings.layout.nav.week) : returnPath.startsWith("/today") ? t(strings.layout.nav.today) : returnPath.startsWith("/kitchen") ? t(strings.layout.nav.kitchen) : t(strings.layout.nav.meals);
  const navigate = useNavigate();
  const [workspaceId, setWorkspaceId] = useState("");
  const [recipe, setRecipe] = useState<Recipe>();
  const [selectedMethodId, setSelectedMethodId] = useState("");
  const [view, setView] = useState<View>("map");
  const [nutritionScope, setNutritionScope] = useState<"serving" | "yield">("serving");
  const [scaleSaved, setScaleSaved] = useState("");
  const [focusedStep, setFocusedStep] = useState<number>();
  const [checkedIngredients, setCheckedIngredients] = useState<ReadonlySet<string>>(() => new Set());
  const [yieldAmount, setYieldAmount] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [starting, setStarting] = useState(false);
  const [sessions, setSessions] = useState<CookingSession[]>([]);
  const [paper, setPaper] = useState<string>(() => /-(US|CA)(-|$)/i.test(navigator.language) ? "LETTER" : "A4");
  const [exporting, setExporting] = useState(false);
  const [download, setDownload] = useState<{ url: string; filename: string }>();
  const focusStep = useRef<number>();
  const headings = useRef(new Map<number, HTMLHeadingElement>());

  useEffect(() => {
    const request = new AbortController();
    setState("loading");
    setError("");
    setRecipe(undefined);
    setFocusedStep(undefined);
    setCheckedIngredients(new Set());
    setSessions([]);
    setDownload(undefined);
    if (!/^\d{1,19}$/.test(revision) || BigInt(revision) < 1n || BigInt(revision) > 9223372036854775807n || !id) {
      setError(t(strings.recipe.invalidLink));
      setState("error");
      return;
    }
    void ensureWorkspace().then(async (workspace) => {
      const loaded = await getRecipeRevision(workspace.id, id, BigInt(revision));
      if (request.signal.aborted) return;
      setWorkspaceId(workspace.id);
      setRecipe(loaded);
      setSelectedMethodId(loaded.methods.find((method) => method.id === requestedMethod)?.id ?? loaded.methods[0]?.id ?? "");
      setYieldAmount(isValidYield(loaded.canonicalYield) && isValidYield(requestedYield) ? requestedYield : loaded.canonicalYield);
      setState("ready");
      void listCookingSessions(workspace.id).then((cooking) => {
        if (!request.signal.aborted) setSessions(cooking);
      }).catch(() => undefined);
    }).catch((reason: unknown) => {
      if (!request.signal.aborted) {
        setError(reason instanceof Error ? reason.message : t(strings.recipe.loadError));
        setState("error");
      }
    });
    return () => request.abort();
  }, [id, revision, requestedMethod, requestedYield, t]);

  useEffect(() => () => { if (download) URL.revokeObjectURL(download.url); }, [download]);

  const canonicalYield = recipe?.canonicalYield ?? "";
  const hasYield = isValidYield(canonicalYield);
  const validYield = !hasYield || isValidYield(yieldAmount);
  const displayYield = hasYield ? validYield ? yieldAmount.trim() : canonicalYield : "";
  const method = recipe?.methods.find((candidate) => candidate.id === selectedMethodId) ?? recipe?.methods[0];
  const overCapacity = validYield && Boolean(method?.maxBatchServings && exceedsYield(displayYield, method.maxBatchServings));
  const graph = useMemo(() => recipe ? buildMethodGraph(recipe, method, displayYield) : undefined, [recipe, method, displayYield]);

  const plan = useQuery({
    queryKey: ["recipe-plan-source", workspaceId, sourceDate],
    queryFn: () => getPlan({ workspaceId, fromDate: sourceDate, toDate: sourceDate }, { fresh: true }),
    enabled: Boolean(workspaceId && recipe && hasPlannedSource),
    retry: false,
  });
  const savedMeal = plan.data?.draft.occurrences.find((meal) => (meal.slotName || "meal") === sourceSlot &&
    meal.recipeId === id && meal.recipeRevision !== undefined && BigInt(meal.recipeRevision) === recipe?.revision);
  const currentPortions = scaleSaved || plannedPortions(savedMeal);
  const canReview = Boolean(savedMeal && currentPortions && method && hasYield && validYield && !overCapacity
    && !scaleSaved && Number(displayYield) !== Number(currentPortions));
  const preview = useMutation({
    mutationFn: async () => {
      if (!recipe || !method || !plan.data || !canReview) throw new Error(t(strings.recipe.planUnavailable));
      return previewMealPortions({ workspaceId, expectedRevision: plan.data.draft.currentRevision,
        meal: { date: sourceDate, slotName: sourceSlot }, recipeId: recipe.id, recipeRevision: recipe.revision,
        methodId: method.id, portions: displayYield });
    },
    onError: (reason) => {
      if (ConnectError.from(reason).code === Code.Aborted) void plan.refetch();
    },
  });
  const apply = useMutation({
    mutationFn: async () => {
      if (!preview.data) throw new Error(t(strings.recipe.planUnavailable));
      return applyPlan({ workspaceId, expectedRevision: preview.data.revision, draft: preview.data.draft });
    },
    onSuccess: () => {
      setScaleSaved(plannedPortions(preview.data?.after) || displayYield);
      preview.reset();
      void plan.refetch();
    },
    onError: (reason) => {
      if (ConnectError.from(reason).code === Code.Aborted) {
        preview.reset();
        void plan.refetch();
      }
    },
  });
  const favorite = useMutation({
    mutationFn: async (pinned: Recipe) => {
      const favorite = await setRecipeFavorite(workspaceId, pinned.id, !pinned.favorite);
      return { pinned, favorite };
    },
    onSuccess: ({ pinned, favorite }) => {
      setRecipe((current) => current?.id === pinned.id ? { ...current, favorite } : current);
    },
  });
  const planBusy = apply.isPending || preview.isPending;
  const scaleHeading = useRef<HTMLDivElement>(null);
  const requestScaleFocus = useRef(false);
  useEffect(() => {
    if (view === "nutrition" && requestScaleFocus.current) {
      scaleHeading.current?.focus();
      requestScaleFocus.current = false;
    }
  }, [view]);

  useEffect(() => {
    if (view === "read" && focusStep.current !== undefined) {
      const heading = headings.current.get(focusStep.current);
      heading?.focus();
      focusStep.current = undefined;
    }
  }, [view]);

  if (state === "loading") return <section className="recipe-page"><p role="status">{t(strings.recipe.loading)}</p></section>;
  if (state === "error" || !recipe || !graph) return <section className="recipe-page" aria-labelledby="recipe-detail-heading">
    <Link className="recipe-back" to={returnPath}><ArrowLeft size={16} aria-hidden /> {backLabel}</Link>
    <h1 id="recipe-detail-heading">{t(strings.recipe.unavailable)}</h1><p role="alert">{error}</p>
  </section>;

  const pinned = recipe;
  const resumable = sessions.find((session) => (session.status === "active" || session.status === "paused") && session.recipeId === id && session.recipeRevision === pinned.revision && session.methodId === method?.id && (!hasYield || Number(session.scale) === Number(displayYield)) && (hasPlannedSource ? isPlannedCookSession(session.id, sourceDate, sourceSlot) : !session.id.startsWith("planned.")));
  const earlierCookingSessions = sessions.filter((session) => (session.status === "active" || session.status === "paused")
    && session.recipeId === id && session.recipeRevision !== pinned.revision);
  const sessionHistory = sessions.filter((session) => session.recipeId === id && (session.status === "finished" || session.status === "abandoned"));
  const cookQuery = new URLSearchParams(returnPath === "/meals" ? {} : { return: returnPath });
  if (hasPlannedSource) {
    cookQuery.set("sourceDate", sourceDate);
    cookQuery.set("sourceSlot", sourceSlot);
  }
  const cookPath = (sessionId: string) => `/cook/${encodeURIComponent(sessionId)}${cookQuery.size ? `?${cookQuery}` : ""}`;
  function earlierSessionRecipePath(session: CookingSession) {
    const params = new URLSearchParams({ method: session.methodId, yield: session.scale, return: returnPath });
    const source = plannedCookSessionSource(session.id);
    if (source) {
      params.set("sourceDate", source.date);
      params.set("sourceSlot", source.slot);
    }
    return `/recipes/${encodeURIComponent(session.recipeId)}/revisions/${session.recipeRevision}?${params}`;
  }
  const timing = methodTiming(graph);
  const initialDisplayYield = isValidYield(requestedYield) ? requestedYield : canonicalYield;
  const readyToEat = method?.preparationMode === "ready_to_eat";
  const methodName = method?.composition ? t(strings.mealComposition.assembly) : method?.name || method?.id;
  function openStep(index: number) {
    focusStep.current = index;
    setFocusedStep(index);
    setView("read");
  }

  function tabKey(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const keys: Record<string, number> = { ArrowRight: (index + 1) % views.length, ArrowLeft: (index + views.length - 1) % views.length, Home: 0, End: views.length - 1 };
    const next = views[keys[event.key] ?? -1];
    if (!next) return;
    event.preventDefault();
    setView(next.id);
    document.getElementById(`recipe-tab-${next.id}`)?.focus();
  }

  async function startCooking(startAnother = false) {
    if (!method || !validYield || overCapacity) return;
    setStarting(true); setError("");
    try {
      const plannedID = hasPlannedSource ? plannedCookSessionID(sourceDate, sourceSlot) : "";
      const sessionId = hasPlannedSource && !startAnother && !sessions.some((existing) => existing.id === plannedID) ? plannedID : crypto.randomUUID();
      const session = await startCookingSession({ workspaceId, sessionId, recipeId: pinned.id, recipeRevision: pinned.revision, methodId: method.id, scale: displayYield || "1" });
      await navigate(cookPath(session.id), { state: session.version === 1n ? { newCookingSessionId: session.id } : undefined });
    } catch (reason: unknown) { setError(reason instanceof Error ? reason.message : t(strings.recipe.startError)); }
    finally { setStarting(false); }
  }

  async function resumeCooking() {
    if (!resumable || starting) return;
    setStarting(true); setError("");
    try {
      const session = await startCookingSession({ workspaceId, sessionId: resumable.id, recipeId: resumable.recipeId,
        recipeRevision: resumable.recipeRevision, methodId: resumable.methodId, scale: resumable.scale });
      await navigate(cookPath(session.id));
    } catch (reason: unknown) { setError(reason instanceof Error ? reason.message : t(strings.recipe.startError)); }
    finally { setStarting(false); }
  }

  async function downloadPDF() {
    setExporting(true); setError(""); setDownload(undefined);
    try {
      const result = await exportRecipePDF({ workspaceId, recipeId: pinned.id, recipeRevision: pinned.revision, methodId: method?.id, displayYield: hasYield ? displayYield : undefined, pageSize: paper });
      const bytes = new Uint8Array(result.content);
      const url = URL.createObjectURL(new Blob([bytes.buffer], { type: "application/pdf" }));
      setDownload({ url, filename: result.filename });
      const link = document.createElement("a");
      link.href = url;
      link.download = result.filename;
      document.body.appendChild(link);
      link.click();
      link.remove();
    } catch (reason: unknown) { setError(reason instanceof Error ? reason.message : t(strings.recipe.exportError)); }
    finally { setExporting(false); }
  }

  function updateYield(value: string) {
    setYieldAmount(value);
    setScaleSaved("");
    preview.reset();
    apply.reset();
    setDownload(undefined);
  }

  function checkIngredient(ingredientId: string) {
    setCheckedIngredients((before) => {
      const next = new Set(before);
      if (next.has(ingredientId)) next.delete(ingredientId);
      else next.add(ingredientId);
      return next;
    });
  }

  const evidenceView = view === "nutrition";
  const mapView = view === "map";
  const readingView = view === "read";
  const unit = pinned.servingUnit || t(strings.recipe.servings);
  const less = shiftYield(displayYield, -1);
  const more = shiftYield(displayYield, 1);
  const back = <Link to={returnPath} className="recipe-back"><ArrowLeft size={16} aria-hidden /> {backLabel}</Link>;
  const revisionLabel = <p className="recipe-revision">{pinned.sourceType === "starter" ? t(strings.meals.starterRecipe) : t(strings.recipe.kind)} · {t(strings.recipe.revision, { revision: pinned.revision.toString() })}{pinned.archived && <> · {t(strings.meals.archivedStatus)}</>}</p>;
  const media = <MealMediaFrame workspaceId={workspaceId} className="recipe-hero-media" recipeId={pinned.id} recipeRevision={Number(pinned.revision)} label={pinned.name} ingredients={pinned.ingredients} fallbackText={t(strings.recipe.noPhoto)} decorative showOnlyWhenAvailable={mapView} />;
  const weekPath = "/week?" + new URLSearchParams({ workspace: workspaceId, ...(hasPlannedSource ? { date: sourceDate, start: sourceDate, view: "time-cost", range: "day" } : {}) }).toString();
  function reviewScale() {
    if (planBusy) return;
    if (view !== "nutrition") {
      requestScaleFocus.current = true;
      setView("nutrition");
    }
    apply.reset();
    if (canReview) preview.mutate();
  }

  const actions = <div className="recipe-actions">
    {resumable
      ? <><button type="button" data-testid={selectors.cookActions.resume} className="recipe-control recipe-primary" disabled={starting} onClick={() => void resumeCooking()}><ChefHat size={17} aria-hidden /> {t(strings.recipe.resumeCook)}</button>
        <button type="button" className="recipe-control" disabled={!method || readyToEat || starting || !validYield || overCapacity} onClick={() => void startCooking(true)}>{starting ? t(strings.recipe.startingCook) : t(strings.recipe.startAnotherCook)}</button></>
      : <button type="button" data-testid={selectors.recipeActions.startCooking} className="recipe-control recipe-primary" disabled={!method || readyToEat || starting || !validYield || overCapacity} onClick={() => void startCooking()}><ChefHat size={17} aria-hidden /> {starting ? t(strings.recipe.startingCook) : t(strings.recipe.startCook)}</button>}
    {readingView && hasPlannedSource && <button type="button" className="recipe-control recipe-plan-action" onClick={reviewScale} disabled={planBusy}>{t(strings.recipe.applyToMeal)}</button>}
    {readingView && <button type="button" className="recipe-control recipe-favorite" aria-pressed={pinned.favorite} disabled={favorite.isPending} onClick={() => favorite.mutate(pinned)}>
      <Heart size={17} fill={pinned.favorite ? "currentColor" : "none"} aria-hidden /> {t(strings.recipe.favorite)}
    </button>}
    <details className="recipe-export">
      <summary className="recipe-control"><FileDown size={17} aria-hidden /> {t(strings.recipe.pdf)}</summary>
      <div className="recipe-export-popover">
        <label>{t(strings.recipe.paper)}<select className="recipe-control" value={paper} disabled={exporting} onChange={(event) => { setPaper(event.target.value); setDownload(undefined); }}><option value="LETTER">{t(strings.recipe.letter)}</option><option value="A4">{t(strings.recipe.a4)}</option></select></label>
        <button type="button" className="recipe-control" disabled={exporting || !validYield} onClick={() => void downloadPDF()}>{exporting ? t(strings.recipe.downloading) : t(strings.recipe.download)}</button>
        <div role="status" className="recipe-export-status">
          {download && <>{t(strings.recipe.pdfReady)} <a href={download.url} download={download.filename}>{t(strings.recipe.downloadAgain)}</a></>}
        </div>
      </div>
    </details>
  </div>;
  const settings = (hasYield || pinned.methods.length > 1) && <div className="recipe-settings">
    {hasYield && <div className="recipe-serving-control">
      <label htmlFor="recipe-display-yield">{t(strings.recipe.displayedServings)}</label>
      <div className="recipe-serving-input">
        {readingView && <button type="button" className="recipe-control" aria-label={t(strings.recipe.fewerServings)} disabled={exporting || starting || planBusy || !validYield || !isValidYield(less)} onClick={() => updateYield(less)}><Minus size={15} aria-hidden /></button>}
        <input id="recipe-display-yield" className="recipe-control recipe-yield" inputMode="decimal" value={yieldAmount} disabled={exporting || starting || planBusy} aria-invalid={!validYield} aria-describedby={readingView ? "recipe-base-yield" : undefined} onChange={(event) => updateYield(event.target.value)} />
        {readingView && <>
          <button type="button" className="recipe-control" aria-label={t(strings.recipe.moreServings)} disabled={exporting || starting || planBusy || !validYield || !isValidYield(more)} onClick={() => updateYield(more)}><Plus size={15} aria-hidden /></button>
          <button type="button" className="recipe-control recipe-reset" disabled={exporting || starting || planBusy || yieldAmount === initialDisplayYield} onClick={() => updateYield(initialDisplayYield)}>{t(strings.recipe.resetServings)}</button>
        </>}
      </div>
      {readingView && <p id="recipe-base-yield">{t(strings.recipe.baseYield, { amount: canonicalYield, unit: servingUnitForAmount(unit, canonicalYield) })}</p>}
    </div>}
    {pinned.methods.length > 1 && <label>{t(strings.recipe.preparationMethod)}<select className="recipe-control" value={method?.id ?? ""} disabled={exporting || starting || planBusy} onChange={(event) => { setSelectedMethodId(event.target.value); setFocusedStep(undefined); setDownload(undefined); preview.reset(); apply.reset(); }}>
      {pinned.methods.map((candidate) => <option key={candidate.id} value={candidate.id}>{candidate.name || candidate.id}</option>)}
    </select></label>}
    {!validYield && <p className="recipe-warning" role="status">{t(strings.recipe.positiveYield)}</p>}
    {overCapacity && <p className="recipe-warning" role="status">{t(strings.recipe.methodCapacityExceeded, { amount: method?.maxBatchServings, unit: servingUnitForAmount(unit, method?.maxBatchServings ?? "") })}</p>}
  </div>;

  return <section aria-labelledby="recipe-detail-heading" className="recipe-page recipe-detail" data-view={view} data-yield-known={Boolean(pinned.canonicalYield)} data-testid={selectors.pages.recipe}>
    {!mapView && back}
    <header className="recipe-hero">
      {mapView && <div className="recipe-map-context">{back}{revisionLabel}</div>}
      <div className="recipe-hero-copy">
        {!mapView && revisionLabel}
        <h1 id="recipe-detail-heading">{pinned.name}</h1>
        <p className="recipe-hero-meta">{[methodName, hasYield ? `${displayYield} ${servingUnitForAmount(unit, displayYield)}` : t(strings.recipe.yieldUnknown), graph.steps.length > 1 ? t(strings.recipe.stepTotal, { total: graph.steps.length }) : graph.steps.length === 1 ? t(strings.recipe.stepSingle) : ""].filter(Boolean).join(" · ")}</p>
      </div>
      {readingView && media}
      {readingView && <p className="recipe-timing">
        {timing.active === undefined ? t(strings.recipe.timeUnknown) : <>
          <strong>{t(timing.complete ? strings.recipe.activeMinutes : strings.recipe.knownActiveMinutes, { minutes: timing.active })}</strong>
          {timing.elapsed !== undefined && <span>{t(strings.recipe.elapsedMinutes, { minutes: timing.elapsed })}</span>}
        </>}
      </p>}
      {readingView && settings}
      {readingView && actions}
    </header>
    {!mapView && (error || favorite.isError) && <p role="alert" className="recipe-warning">{error || t(strings.recipe.favoriteError)}</p>}
    {earlierCookingSessions.length > 0 && <section className="recipe-panel" aria-labelledby="recipe-earlier-cooks-title">
      <h2 id="recipe-earlier-cooks-title">{t(strings.recipe.earlierCooksTitle)}</h2>
      <ul>{earlierCookingSessions.map((item) => <li key={item.id}>
        <span>{t(item.status === "paused" ? strings.recipe.earlierCookPaused : strings.recipe.earlierCookActive, { revision: item.recipeRevision.toString() })}</span>
        <Link to={earlierSessionRecipePath(item)}>{t(strings.recipe.openEarlierCook, { revision: item.recipeRevision.toString() })}</Link>
      </li>)}</ul>
    </section>}
    {sessionHistory.length > 0 && <section className="recipe-panel" aria-labelledby="recipe-cooking-history-title">
      <h2 id="recipe-cooking-history-title">{t(strings.cook.sessionHistory)}</h2>
      <ul>{sessionHistory.map((item) => {
        const status = item.status === "finished" ? t(strings.cook.cookingFinished) : t(strings.cook.sessionAbandoned);
        const updatedAt = new Date(item.updatedAt);
        const date = Number.isNaN(updatedAt.getTime()) ? "" : new Intl.DateTimeFormat(i18n.resolvedLanguage || i18n.language, { dateStyle: "medium" }).format(updatedAt);
        return <li key={item.id}>
          <span>{status} · {t(strings.recipe.revision, { revision: item.recipeRevision.toString() })}{date && ` · ${date}`}</span>
          <Link to={cookPath(item.id)}>{t(strings.cook.viewSessionRecord)}</Link>
        </li>;
      })}</ul>
    </section>}
    <div className="recipe-view-bar">
      <div role="tablist" aria-label={t(strings.recipe.views)} className="recipe-tabs">{views.map((tab, index) => <button type="button" role="tab" id={`recipe-tab-${tab.id}`} key={tab.id} data-testid={tab.id === "notes" ? "recipe-notes-tab" : undefined} aria-selected={view === tab.id} aria-controls="recipe-tab-panel" tabIndex={view === tab.id ? 0 : -1} onClick={() => setView(tab.id)} onKeyDown={(event) => tabKey(event, index)}>{t(tab.label)}</button>)}</div>
      {(mapView || evidenceView) && settings}
    </div>
    <div className="recipe-tab-panel" id="recipe-tab-panel" role="tabpanel" aria-labelledby={`recipe-tab-${view}`}>
      {mapView && <RecipeMap graph={graph} onOpenStep={openStep} focusedStep={focusedStep} />}
      {readingView && method?.composition && <section className="recipe-component-pins" aria-labelledby="recipe-component-pins">
        <h2 id="recipe-component-pins">{t(strings.mealComposition.pinnedComponents)}</h2>
        <ul>{method.composition.choices.map(({ slot, source, sourceName, servings }) => source && <li key={slot}>
          <Link to={`/recipes/${encodeURIComponent(source.recipeId)}/revisions/${source.revision}?workspace=${encodeURIComponent(workspaceId)}`}>
            {sourceName || source.recipeId}
          </Link>
          <span>{t(strings.mealComposition.pinnedPortion, { servings, revision: source.revision.toString() })}</span>
        </li>)}</ul>
      </section>}
      {readingView && <RecipeReading graph={graph} checked={checkedIngredients} onCheck={checkIngredient} showDisplayScale={hasYield} onStepFocus={(index, node) => { if (node) headings.current.set(index, node); else headings.current.delete(index); }} />}
      {(view === "map" || view === "read") && <>
        {!graph.steps.length && <p>{readyToEat ? t(strings.recipe.readyToEat) : t(strings.recipe.noMethod)}</p>}
        {method && <MethodRequirements method={method} />}
      </>}
      {evidenceView && <div className="recipe-evidence">
        <RecipeNutrition recipe={pinned} workspaceId={workspaceId} quantity={displayYield} scope={nutritionScope} onScope={setNutritionScope} />
        <div className="recipe-evidence-rail">
          <RecipeSource recipe={pinned} method={method} />
          <div ref={scaleHeading} tabIndex={-1} className="recipe-scale-focus">
            <RecipeScaleReview viewing={displayYield} saved={currentPortions} unit={unit}
              reset={hasYield && Number(displayYield) !== Number(canonicalYield) && !planBusy ? () => updateYield(canonicalYield) : undefined}
              action={!preview.data && (hasPlannedSource
                ? canReview ? <button type="button" className="recipe-control recipe-primary" disabled={planBusy} onClick={reviewScale}>{t(preview.isPending ? strings.recipe.loadingScale : strings.recipe.reviewPlanChange)}</button>
                  : currentPortions && !scaleSaved ? <Link className="recipe-control" to={weekPath}>{t(strings.recipe.openPlannedMeal)}</Link> : null
                : <Link className="recipe-control" to={weekPath}>{t(strings.recipe.openWeekForScale)}</Link>)}>
              {hasPlannedSource && plan.isPending && <p role="status">{t(strings.recipe.loadingPlanSource)}</p>}
              {hasPlannedSource && !plan.isPending && !savedMeal && <p role="status">{t(strings.recipe.planUnavailable)} <Link to={weekPath}>{t(strings.recipe.openPlannedMeal)}</Link></p>}
              {scaleSaved && <p role="status" className="recipe-display-note">{t(strings.recipe.scaleSaved)} <Link to={weekPath}>{t(strings.recipe.openPlannedMeal)}</Link></p>}
              {(apply.isError || preview.isError) && <p role="alert" className="recipe-warning">
                {apply.isError ? t(strings.recipe.applyScaleError)
                  : ConnectError.from(preview.error).code === Code.FailedPrecondition ? ConnectError.from(preview.error).rawMessage : t(strings.recipe.previewScaleError)}
                {" "}<Link to={weekPath}>{t(strings.recipe.openPlannedMeal)}</Link>
              </p>}
              {preview.data && <RecipePortionComparison review={preview.data} unit={unit} busy={apply.isPending}
                onCancel={() => { preview.reset(); apply.reset(); scaleHeading.current?.focus(); }} onApply={() => apply.mutate()} />}
            </RecipeScaleReview>
          </div>
        </div>
      </div>}
      {view === "notes" && <RecipeSource recipe={pinned} method={method} showSource />}

    </div>
    {mapView && <div className="recipe-map-resources">
      {actions}
      {media}
      {error && <p role="alert" className="recipe-warning">{error}</p>}
    </div>}
  </section>;
}
