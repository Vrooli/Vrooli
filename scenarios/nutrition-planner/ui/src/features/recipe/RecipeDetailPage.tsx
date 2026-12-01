import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, ArrowRight, ChefHat, FileDown, Info, Minus, Plus } from "lucide-react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import type { Recipe, RecipeMethod } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { isPlannedCookSession, plannedCookSessionID } from "../../lib/prepLinks";
import { ensureWorkspace } from "../../api/workspace";
import { getRecipeCoverage } from "../../api/nutrition";
import { CoverageTable } from "../nutrition/CoverageTable";
import { getRecipeRevision } from "../../api/recipes";
import { exportRecipePDF } from "../../api/portability";
import { listCookingSessions, startCookingSession, type CookingSession } from "../../api/cooking";
import { MealMediaFrame } from "../media/mealMedia";
import { buildMethodGraph, isValidYield, readableName, type MethodGraph } from "./methodGraph";
import { IngredientList, RecipeMap, StepDetails } from "./RecipeMap";
import { exceedsYield } from "./scaling";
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

function RecipeNotes({ recipe }: { recipe: Recipe }) {
  const { t } = useTranslation();
  const source = /^https?:\/\//i.test(recipe.sourceUrl) ? recipe.sourceUrl : "";
  return <div className="recipe-reading">
    <section className="recipe-panel"><h2>{t(strings.recipe.notes)}</h2><p className="recipe-prose">{recipe.notes || t(strings.recipe.noNotes)}</p>
      {source && <a href={source}>{t(strings.recipe.openSource)} <ArrowRight size={14} aria-hidden /></a>}
    </section>
    <section className="recipe-panel"><h2>{t(strings.recipe.original)}</h2><p className="recipe-prose">{recipe.originalText || t(strings.recipe.noOriginal)}</p></section>
  </div>;
}

function RecipeNutrition({ recipe, workspaceId, quantity }: { recipe: Recipe; workspaceId: string; quantity: string }) {
  const { t } = useTranslation();
  const [scope, setScope] = useState<"serving" | "yield">("yield");
  const selectedQuantity = scope === "serving" ? "1" : quantity;
  const query = useQuery({
    queryKey: ["recipe-coverage", workspaceId, recipe.id, recipe.revision.toString(), selectedQuantity],
    queryFn: () => getRecipeCoverage({ workspaceId, recipeId: recipe.id, recipeRevision: recipe.revision, quantity: selectedQuantity }),
    enabled: isValidYield(recipe.canonicalYield) && isValidYield(selectedQuantity),
  });
  const allergens = Object.entries(recipe.allergenEvidence).sort(([a], [b]) => a.localeCompare(b));
  return <section className="recipe-panel">
    <h2>{t(strings.recipe.evidence)}</h2>
    {isValidYield(recipe.canonicalYield) ? <>
      <label className="recipe-scope">{t(strings.recipe.nutritionAmount)}
        <select className="recipe-control" value={scope} onChange={(event) => setScope(event.target.value === "serving" ? "serving" : "yield")}>
          <option value="yield">{t(strings.recipe.selectedYield, { amount: quantity, unit: recipe.servingUnit || t(strings.recipe.servings) })}</option>
          <option value="serving">{t(strings.recipe.perServing)}</option>
        </select>
      </label>
      {query.isPending && <p role="status">{t(strings.recipe.loadingEvidence)}</p>}
      {query.isError && <p role="alert">{t(strings.recipe.evidenceError)} <button type="button" className="recipe-control" onClick={() => void query.refetch()}>{t(strings.recipe.retry)}</button></p>}
      {query.data && <CoverageTable coverage={query.data} />}
    </> : <p>{t(strings.recipe.evidenceYield)}</p>}
    <h3>{t(strings.recipe.allergens)}</h3>
    {allergens.length ? <ul className="recipe-input-list">{allergens.map(([allergen, status]) => <li key={allergen}><span>{readableName(allergen)}</span><strong>{readableName(status)}</strong></li>)}</ul> : <p>{t(strings.recipe.noAllergens)}</p>}
  </section>;
}

export function RecipeDetailPage() {
  const { id = "", revision = "" } = useParams();
  const { t } = useTranslation();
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

  useEffect(() => {
    if (view === "read" && focusStep.current !== undefined) {
      const heading = headings.current.get(focusStep.current);
      heading?.focus({ preventScroll: true });
      if (heading && typeof heading.scrollIntoView === "function") heading.scrollIntoView({ block: "nearest" });
      focusStep.current = undefined;
    }
  }, [view]);

  if (state === "loading") return <section className="recipe-page"><p role="status">{t(strings.recipe.loading)}</p></section>;
  if (state === "error" || !recipe || !graph) return <section className="recipe-page" aria-labelledby="recipe-detail-heading">
    <Link className="recipe-back" to={returnPath}><ArrowLeft size={16} aria-hidden /> {backLabel}</Link>
    <h1 id="recipe-detail-heading">{t(strings.recipe.unavailable)}</h1><p role="alert">{error}</p>
  </section>;

  const pinned = recipe;
  const resumable = sessions.find((session) => session.status === "active" && session.recipeId === id && session.recipeRevision === pinned.revision && session.methodId === method?.id && (!hasYield || Number(session.scale) === Number(displayYield)) && (hasPlannedSource ? isPlannedCookSession(session.id, sourceDate, sourceSlot) : !session.id.startsWith("planned.")));
  const cookQuery = new URLSearchParams(returnPath === "/meals" ? {} : { return: returnPath });
  if (hasPlannedSource) {
    cookQuery.set("sourceDate", sourceDate);
    cookQuery.set("sourceSlot", sourceSlot);
  }
  const cookPath = (sessionId: string) => `/cook/${encodeURIComponent(sessionId)}${cookQuery.size ? `?${cookQuery}` : ""}`;
  const activeMinutes = graph.steps.reduce((sum, { step }) => sum + (step.activeMinutes ?? 0), 0);
  const initialDisplayYield = isValidYield(requestedYield) ? requestedYield : canonicalYield;
  const readyToEat = method?.preparationMode === "ready_to_eat";
  const methodName = method?.name || method?.id;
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

  async function startCooking() {
    if (!method || !validYield || overCapacity) return;
    setStarting(true); setError("");
    try {
      const session = await startCookingSession({ workspaceId, sessionId: hasPlannedSource ? plannedCookSessionID(sourceDate, sourceSlot) : crypto.randomUUID(), recipeId: pinned.id, recipeRevision: pinned.revision, methodId: method.id, scale: displayYield || "1" });
      navigate(cookPath(session.id), { state: session.version === 1n ? { newCookingSessionId: session.id } : undefined });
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

  const mapView = view === "map";
  const readingView = view === "read";
  const unit = pinned.servingUnit || t(strings.recipe.servings);
  const less = shiftYield(displayYield, -1);
  const more = shiftYield(displayYield, 1);
  const back = <Link to={returnPath} className="recipe-back"><ArrowLeft size={16} aria-hidden /> {backLabel}</Link>;
  const revisionLabel = <p className="recipe-revision">{pinned.sourceType === "starter" ? t(strings.meals.starterRecipe) : t(strings.recipe.kind)} · {t(strings.recipe.revision, { revision: pinned.revision.toString() })}</p>;
  const media = <MealMediaFrame workspaceId={workspaceId} className="recipe-hero-media" recipeId={pinned.id} recipeRevision={Number(pinned.revision)} label={pinned.name} fallbackText={t(strings.recipe.noPhoto)} showOnlyWhenAvailable />;
  const actions = <div className="recipe-actions">
    {resumable
      ? <Link className="recipe-control recipe-primary" to={cookPath(resumable.id)}><ChefHat size={17} aria-hidden /> {t(strings.recipe.resumeCook)}</Link>
      : <button type="button" className="recipe-control recipe-primary" disabled={!method || readyToEat || starting || !validYield || overCapacity} onClick={() => void startCooking()}><ChefHat size={17} aria-hidden /> {starting ? t(strings.recipe.startingCook) : t(strings.recipe.startCook)}</button>}
    <details className="recipe-export">
      <summary className="recipe-control"><FileDown size={17} aria-hidden /> {t(strings.recipe.pdf)}</summary>
      <div className="recipe-export-popover">
        <label>{t(strings.recipe.paper)}<select className="recipe-control" value={paper} disabled={exporting} onChange={(event) => { setPaper(event.target.value); setDownload(undefined); }}><option value="LETTER">{t(strings.recipe.letter)}</option><option value="A4">{t(strings.recipe.a4)}</option></select></label>
        <button type="button" className="recipe-control" disabled={exporting || !validYield} onClick={() => void downloadPDF()}>{exporting ? t(strings.recipe.downloading) : t(strings.recipe.download)}</button>
        {download && <a href={download.url} download={download.filename}>{t(strings.recipe.downloadAgain)}</a>}
      </div>
    </details>
  </div>;
  const settings = (hasYield || pinned.methods.length > 1) && <div className="recipe-settings">
    {hasYield && <div className="recipe-serving-control">
      <label htmlFor="recipe-display-yield">{t(strings.recipe.displayedServings)}</label>
      <div className="recipe-serving-input">
        {readingView && <button type="button" className="recipe-control" aria-label={t(strings.recipe.fewerServings)} disabled={exporting || starting || !validYield || !isValidYield(less)} onClick={() => updateYield(less)}><Minus size={15} aria-hidden /></button>}
        <input id="recipe-display-yield" className="recipe-control recipe-yield" inputMode="decimal" value={yieldAmount} disabled={exporting || starting} aria-invalid={!validYield} aria-describedby={readingView ? "recipe-base-yield" : undefined} onChange={(event) => updateYield(event.target.value)} />
        {readingView && <>
          <button type="button" className="recipe-control" aria-label={t(strings.recipe.moreServings)} disabled={exporting || starting || !validYield || !isValidYield(more)} onClick={() => updateYield(more)}><Plus size={15} aria-hidden /></button>
          <button type="button" className="recipe-control recipe-reset" disabled={exporting || starting || yieldAmount === initialDisplayYield} onClick={() => updateYield(initialDisplayYield)}>{t(strings.recipe.resetServings)}</button>
        </>}
      </div>
      {readingView && <p id="recipe-base-yield">{t(strings.recipe.baseYield, { amount: canonicalYield, unit })}</p>}
    </div>}
    {pinned.methods.length > 1 && <label>{t(strings.recipe.preparationMethod)}<select className="recipe-control" value={method?.id ?? ""} disabled={exporting || starting} onChange={(event) => { setSelectedMethodId(event.target.value); setFocusedStep(undefined); setDownload(undefined); }}>
      {pinned.methods.map((candidate) => <option key={candidate.id} value={candidate.id}>{candidate.name || candidate.id}</option>)}
    </select></label>}
    {!validYield && <p className="recipe-warning" role="status">{t(strings.recipe.positiveYield)}</p>}
    {overCapacity && <p className="recipe-warning" role="status">{t(strings.recipe.methodCapacityExceeded, { amount: method?.maxBatchServings, unit })}</p>}
  </div>;

  return <section aria-labelledby="recipe-detail-heading" className="recipe-page recipe-detail" data-view={view} data-testid={selectors.pages.recipe}>
    {!mapView && back}
    <header className="recipe-hero">
      {mapView && <div className="recipe-map-context">{back}{revisionLabel}</div>}
      <div className="recipe-hero-copy">
        {!mapView && revisionLabel}
        <h1 id="recipe-detail-heading">{pinned.name}</h1>
        <p className="recipe-hero-meta">{[methodName, hasYield ? `${displayYield} ${unit}` : t(strings.recipe.yieldUnknown), graph.steps.length > 1 ? t(strings.recipe.stepTotal, { total: graph.steps.length }) : graph.steps.length === 1 ? t(strings.recipe.stepSingle) : "", activeMinutes ? t(strings.recipe.activeMinutes, { minutes: activeMinutes }) : ""].filter(Boolean).join(" · ")}</p>
      </div>
      {!mapView && media}
      {readingView && settings}
      {!mapView && actions}
    </header>
    {!mapView && !readingView && settings}
    {!mapView && error && <p role="alert" className="recipe-warning">{error}</p>}
    <div className="recipe-view-bar">
      <div role="tablist" aria-label={t(strings.recipe.views)} className="recipe-tabs">{views.map((tab, index) => <button type="button" role="tab" id={`recipe-tab-${tab.id}`} key={tab.id} aria-selected={view === tab.id} aria-controls="recipe-tab-panel" tabIndex={view === tab.id ? 0 : -1} onClick={() => setView(tab.id)} onKeyDown={(event) => tabKey(event, index)}>{t(tab.label)}</button>)}</div>
      {mapView && settings}
    </div>
    <div className="recipe-tab-panel" id="recipe-tab-panel" role="tabpanel" aria-labelledby={`recipe-tab-${view}`}>
      {mapView && <RecipeMap graph={graph} onOpenStep={openStep} focusedStep={focusedStep} />}
      {readingView && <RecipeReading graph={graph} checked={checkedIngredients} onCheck={checkIngredient} showDisplayScale={hasYield} onStepFocus={(index, node) => { if (node) headings.current.set(index, node); else headings.current.delete(index); }} />}
      {(view === "map" || view === "read") && <>
        {!graph.steps.length && <p>{readyToEat ? t(strings.recipe.readyToEat) : t(strings.recipe.noMethod)}</p>}
        {method && <MethodRequirements method={method} />}
      </>}
      {view === "nutrition" && <RecipeNutrition recipe={pinned} workspaceId={workspaceId} quantity={displayYield} />}
      {view === "notes" && <RecipeNotes recipe={pinned} />}
    </div>
    {mapView && <div className="recipe-map-resources">
      {actions}
      {media}
      {error && <p role="alert" className="recipe-warning">{error}</p>}
    </div>}
  </section>;
}
