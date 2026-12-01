import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Link, useLocation, useNavigationType, useParams, useSearchParams } from "react-router-dom";
import { ArrowLeft, History, Timer as TimerIcon } from "lucide-react";
import { create } from "@bufbuild/protobuf";
import { TimerSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { ensureWorkspace } from "../../api/workspace";
import { getRecipeRevision } from "../../api/recipes";
import { getCookingSession, saveCookingSession, type CookingSession, type Timer } from "../../api/cooking";
import { listInventoryBatches, prepareInventoryBatch, type InventoryBatch } from "../../api/inventory";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { isOnline, useOnline } from "../offline/actualDrafts";
import { matchesCookSession, matchesYieldReceipt, readCookYieldDraft, saveCookYieldDraft, type CookYieldDraft } from "./cookYieldDraft";
import { buildMethodGraph, dependencyLabel, isValidYield, timingLabel, type GraphStep } from "./methodGraph";
import { RecipeInputs } from "./RecipeMap";
import "./recipe.css";

function elapsed(timer: Timer, now: number): number {
  const started = Date.parse(timer.startedAt);
  const end = timer.pausedAt ? Date.parse(timer.pausedAt) : now;
  return Number(timer.elapsedSeconds) + Math.max(0, Math.floor((end - started) / 1000));
}

function resetDuration(timer: Timer): bigint {
  return timer.originalDurationSeconds > 0n ? timer.originalDurationSeconds : timer.durationSeconds;
}

function formatTimerDuration(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

const wideCookQuery = "(min-width: 1120px)";
const isWideCookViewport = () => window.matchMedia?.(wideCookQuery).matches ?? false;
function subscribeWideCookViewport(notify: () => void) {
  const query = window.matchMedia?.(wideCookQuery);
  query?.addEventListener("change", notify);
  return () => query?.removeEventListener("change", notify);
}

type CookStepChoicesProps = {
  steps: GraphStep[];
  completed: readonly string[];
  currentIndex: number;
  disabled: boolean;
  onSelect: (index: number) => void;
};

function CookStepChoices({ steps, completed, currentIndex, disabled, onSelect }: CookStepChoicesProps) {
  const { t } = useTranslation();
  return <ol className="recipe-step-cards">{steps.map((item, index) => {
    const current = currentIndex === index;
    return <li key={item.step.id}>
      <button type="button" className="recipe-control cook-step-choice" aria-current={current ? "step" : undefined} disabled={disabled} onClick={() => onSelect(index)}>
        <small>{t(strings.recipe.untitledStep, { number: item.number })}{current && ` · ${t(strings.cook.current)}`}</small>
        <span>{item.title}</span><small>{t(completed.includes(item.step.id) ? strings.cook.completed : strings.cook.incomplete)}</small>
      </button>
    </li>;
  })}</ol>;
}

export function CookSessionPage() {
  const { sessionId = "" } = useParams();
  const location = useLocation();
  const navigationType = useNavigationType();
  // A launch marker applies to the forward navigation from Start cooking.
  // A reload or history return opens the already persisted session.
  const startingOnEntry = navigationType === "PUSH" && location.state?.newCookingSessionId === sessionId;
  const wideCook = useSyncExternalStore(subscribeWideCookViewport, isWideCookViewport, () => false);
  const [query] = useSearchParams();
  const { t } = useTranslation();
  const [workspaceId, setWorkspaceId] = useState("");
  const [session, setSession] = useState<CookingSession>();
  const [kitchenBatch, setKitchenBatch] = useState<InventoryBatch>();
  const [recipe, setRecipe] = useState<Recipe>();
  const [yieldDraft, setYieldDraft] = useState<CookYieldDraft>();
  const [yieldStorageError, setYieldStorageError] = useState<"save" | "remove">();
  const [sessionReload, setSessionReload] = useState(0);
  const yieldAmount = yieldDraft?.amount ?? "";
  const online = useOnline();
  const submittingFinish = useRef(false);
  const [reviewIndex, setReviewIndex] = useState<number>();
  const [timerMinutes, setTimerMinutes] = useState("");
  const [now, setNow] = useState(Date.now());
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const announcedExpiry = useRef(new Set<string>());
  const timersHeading = useRef<HTMLHeadingElement>(null);
  const [expiryAnnouncements, setExpiryAnnouncements] = useState<{ timerId: string; message: string }[]>([]);
  const [stepListOpen, setStepListOpen] = useState(false);
  const [resetTimerId, setResetTimerId] = useState<string>();
  const resettingTimer = useRef(false);
  const closeStepList = useCallback(() => setStepListOpen(false), []);
  useDialogFocusTrap(stepListOpen && !wideCook, closeStepList, "[data-cook-step-list]");
  useEffect(() => {
    if (wideCook) closeStepList();
  }, [wideCook, closeStepList]);
  const resetTimer = session?.timers.find((timer) => timer.id === resetTimerId);
  const closeResetTimer = useCallback(() => {
    if (!resettingTimer.current) setResetTimerId(undefined);
  }, []);
  useDialogFocusTrap(Boolean(resetTimer), closeResetTimer, "[data-cook-timer-reset]");

  useEffect(() => {
    let active = true;
    setState("loading");
    setError("");
    setYieldDraft(undefined);
    setYieldStorageError(undefined);
    setReviewIndex(undefined);
    setTimerMinutes("");
    setResetTimerId(undefined);
    announcedExpiry.current.clear();
    setExpiryAnnouncements([]);
    const tick = window.setInterval(() => setNow(Date.now()), 1000);
    void ensureWorkspace().then(async (workspace) => {
      const localDraft = readCookYieldDraft(workspace.id, sessionId);
      if (active) {
        setWorkspaceId(workspace.id);
        setYieldDraft(localDraft);
      }
      const saved = sessionReload && isOnline() ? await getCookingSession(workspace.id, sessionId, { fresh: true }) : await getCookingSession(workspace.id, sessionId);
      if (active && localDraft && matchesYieldReceipt(localDraft, saved) && saveCookYieldDraft(workspace.id, sessionId)) setYieldDraft(undefined);
      const [pinned, batches] = await Promise.all([getRecipeRevision(workspace.id, saved.recipeId, saved.recipeRevision), listInventoryBatches(workspace.id)]);
      if (active) { setWorkspaceId(workspace.id); setSession(saved); setRecipe(pinned); setKitchenBatch(batches.find((batch) => batch.id === `cook-session:${saved.id}`)); setState("ready"); }
    }).catch((reason: unknown) => { if (active) { setError(reason instanceof Error ? reason.message : t(strings.cook.loadError)); setState("error"); } });
    return () => { active = false; window.clearInterval(tick); };
  }, [sessionId, sessionReload, t]);

  const methodId = session?.methodId;
  const scale = session?.scale ?? "";
  const method = useMemo(() => recipe?.methods.find((candidate) => candidate.id === methodId), [recipe, methodId]);
  const graph = useMemo(() => recipe ? buildMethodGraph(recipe, method, scale) : undefined, [recipe, method, scale]);
  const currentStepIndex = reviewIndex ?? session?.currentStepIndex ?? 0;
  const action = graph?.steps[currentStepIndex];
  const stockIngredients = (graph?.ingredients ?? []).map(({ ingredient, amount }) => ({
    label: ingredient.name || ingredient.id,
    itemId: ingredient.id || ingredient.name,
    amount: amount ?? "",
    unit: ingredient.unit,
  }));
  const canDeduct = (ingredient: typeof stockIngredients[number]) => Boolean(ingredient.itemId && ingredient.unit && /^\d+(\.\d+)?$/.test(ingredient.amount) && Number(ingredient.amount) > 0);
  const stockRequirements = stockIngredients.filter(canDeduct).map(({ itemId, amount, unit }) => ({ itemId, amount, unit }));
  const stockGaps = stockIngredients.filter((ingredient) => !canDeduct(ingredient)).map(({ label }) => label);
  const step = action?.step;
  const timers = session?.timers;
  const finished = session?.status === "finished";
  const titles = useMemo(() => new Map(graph?.steps.map((item) => [item.step.id, item.title])), [graph]);
  useEffect(() => {
    if (finished) return;
    const newlyExpired = timers?.filter((timer) =>
      !timer.pausedAt && elapsed(timer, now) >= Number(timer.durationSeconds) && !announcedExpiry.current.has(timer.id)) ?? [];
    if (!newlyExpired.length) return;
    newlyExpired.forEach(({ id }) => announcedExpiry.current.add(id));
    setExpiryAnnouncements((current) => [...current, ...newlyExpired.map(({ id, stepId }) => ({
      timerId: id, message: t(strings.cook.timerEnded, { step: titles.get(stepId) ?? stepId }),
    }))]);
  }, [finished, now, timers, t, titles]);

  useEffect(() => setTimerMinutes(step?.passiveMinutes ? String(step.passiveMinutes) : ""), [step]);

  function updateDraft(draft?: CookYieldDraft) {
    if (saveCookYieldDraft(workspaceId, sessionId, draft)) {
      setYieldStorageError(undefined);
      setYieldDraft(draft);
    } else {
      setYieldStorageError(draft ? "save" : "remove");
      if (draft) setYieldDraft(draft);
    }
  }

  function editYield(amount: string) {
    if (!session || !recipe) return;
    updateDraft(amount.trim() ? {
      amount, unit: recipe.servingUnit || "serving", recipeId: session.recipeId,
      recipeRevision: session.recipeRevision.toString(), methodId: session.methodId, startedAt: session.startedAt,
      baseVersion: session.version.toString(), eventId: crypto.randomUUID(), awaitingReceipt: false,
    } : undefined);
  }

  async function persist(change: (current: CookingSession) => Partial<CookingSession>) {
    if (!session || !workspaceId) return false;
    setSaving(true);
    try {
      const patch = change(session);
      const next = await saveCookingSession({
        workspaceId, sessionId: session.id, eventId: crypto.randomUUID(), expectedVersion: session.version,
        currentStepIndex: patch.currentStepIndex ?? session.currentStepIndex, completedSteps: patch.completedSteps ?? session.completedSteps,
        timers: patch.timers ?? session.timers, finish: false, actualYield: "", yieldUnit: "",
      });
      setSession(next); setError("");
      if (yieldDraft && !yieldDraft.awaitingReceipt && yieldDraft.baseVersion === session.version.toString() && matchesCookSession(yieldDraft, next)) {
        updateDraft({ ...yieldDraft, baseVersion: next.version.toString() });
      }
      return true;
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.cook.saveError));
      return false;
    } finally { setSaving(false); }
  }

  async function getCurrentSession() {
    const workspace = await ensureWorkspace({ fresh: true });
    if (workspace.id !== workspaceId) throw new Error(t(strings.actualDrafts.differentWorkspace));
    return getCookingSession(workspaceId, sessionId, { fresh: true });
  }

  async function verifyOrFinish(reviewOnly: boolean) {
    if (!workspaceId || !session || !isOnline() || saving || submittingFinish.current) return;
    submittingFinish.current = true;
    setSaving(true);
    setError("");
    try {
      const current = await getCurrentSession();
      setSession(current);
      if (current.status === "finished") {
        if (yieldDraft && matchesYieldReceipt(yieldDraft, current)) updateDraft();
        return;
      }
      if (yieldDraft && !matchesCookSession(yieldDraft, current)) return;
      if (reviewOnly && yieldDraft) {
        if (!isOnline()) return;
        updateDraft({ ...yieldDraft, baseVersion: current.version.toString(),
          eventId: yieldDraft.baseVersion === current.version.toString() ? yieldDraft.eventId : crypto.randomUUID(), awaitingReceipt: false });
        return;
      }
      if (current.version !== session.version || yieldDraft && current.version.toString() !== yieldDraft.baseVersion) {
        if (!yieldDraft) setError(t(strings.cook.yieldSessionChanged));
        return;
      }
      if (!isOnline()) return;
      if (yieldDraft) updateDraft({ ...yieldDraft, awaitingReceipt: true });
      const saved = await saveCookingSession({
        workspaceId, sessionId, eventId: yieldDraft?.eventId ?? crypto.randomUUID(), expectedVersion: current.version,
        currentStepIndex: current.currentStepIndex, completedSteps: current.completedSteps, timers: current.timers,
        finish: true, actualYield: yieldAmount.trim(), yieldUnit: yieldDraft?.unit ?? "",
      });
      setSession(saved);
      if (yieldDraft && matchesYieldReceipt(yieldDraft, saved)) updateDraft();
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.cook.saveError));
    } finally {
      submittingFinish.current = false;
      setSaving(false);
    }
  }

  async function addMeasuredYieldToKitchen() {
    if (!session || !recipe || !workspaceId || !session.actualYield || !session.yieldUnit || !isOnline()) return;
    setSaving(true);
    try {
      const prepared = await prepareInventoryBatch({
        workspaceId, eventId: `cook-yield:${session.id}`, batchId: `cook-session:${session.id}`,
        recipeId: recipe.id, recipeRevision: session.recipeRevision, yieldAmount: session.actualYield, unit: session.yieldUnit,
        requirements: stockRequirements,
      });
      setKitchenBatch(prepared); setError("");
    } catch (reason: unknown) { setError(reason instanceof Error ? reason.message : t(strings.cook.stockError)); }
    finally { setSaving(false); }
  }

  const yieldStatus = <>
    {yieldStorageError && <p role="alert" className="recipe-warning">{t(yieldStorageError === "save" ? strings.actualDrafts.saveFailed : strings.actualDrafts.removeFailed)}</p>}
    {yieldDraft && !yieldStorageError && <p role="status">{t(yieldDraft.awaitingReceipt ? strings.cook.yieldReceiptPending : strings.actualDrafts.savedOnDevice)}</p>}
    {yieldDraft && !online && <p>{t(strings.cook.yieldReconnect)}</p>}
  </>;
  if (state === "loading") return <section className="recipe-page"><p role="status">{t(strings.cook.resuming)}</p></section>;
  if (state === "error" || !session || !recipe || !method || !graph) {
    return <section className="recipe-page">
      <Link to="/meals" className="recipe-back"><ArrowLeft size={16} aria-hidden /> {t(strings.layout.nav.meals)}</Link>
      <h1>{t(strings.cook.unavailable)}</h1>
      <p role="alert" className="recipe-warning">{error || t(strings.cook.methodMissing)}</p>
      {yieldDraft && <>
        <p>{t(strings.cook.yieldDraftAmount, { amount: yieldDraft.amount, unit: yieldDraft.unit })}</p>
        {yieldStatus}
        <button type="button" className="recipe-control" onClick={() => setSessionReload((value) => value + 1)} disabled={!online}>{t(strings.cook.reviewCurrentSession)}</button>
        <button type="button" className="recipe-control" onClick={() => updateDraft()}>{t(strings.actualDrafts.discard)}</button>
      </>}
    </section>;
  }
  const stepComplete = step ? session.completedSteps.includes(step.id) : false;
  const recipeQuery = new URLSearchParams(query);
  recipeQuery.set("method", method.id);
  recipeQuery.set("yield", session.scale);
  const timerDuration = Math.floor(Number(timerMinutes) * 60);
  const validTimer = Number.isSafeInteger(timerDuration) && timerDuration > 0;
  const validMeasuredYield = yieldAmount.trim() === "" || isValidYield(yieldAmount);
  const yieldIncompatible = Boolean(yieldDraft && !matchesCookSession(yieldDraft, session));
  const yieldVersionChanged = Boolean(yieldDraft && yieldDraft.baseVersion !== session.version.toString());
  const yieldNeedsReview = yieldVersionChanged || Boolean(yieldDraft?.awaitingReceipt);

  function moveToStep(index: number) {
    if (finished) {
      setReviewIndex(index);
    } else {
      void persist(() => ({ currentStepIndex: index }));
    }
  }

  function startTimer() {
    if (!validTimer || !step) return;
    const durationSeconds = BigInt(timerDuration);
    const timer = create(TimerSchema, {
      id: crypto.randomUUID(), stepId: step.id, durationSeconds, originalDurationSeconds: durationSeconds, startedAt: new Date().toISOString(),
    });
    void persist((current) => ({ timers: [...current.timers, timer] }));
  }

  function updateTimer(id: string, edit: (timer: Timer) => Timer | undefined) {
    void persist((current) => ({ timers: current.timers.flatMap((timer) => timer.id === id ? edit(timer) ?? [] : timer) }));
  }

  function toggleTimer(timer: Timer) {
    const changedAt = Date.now();
    const stamp = new Date(changedAt).toISOString();
    updateTimer(timer.id, (current) => ({
      ...current,
      elapsedSeconds: BigInt(elapsed(current, changedAt)),
      startedAt: stamp,
      pausedAt: current.pausedAt ? "" : stamp,
    }));
  }

  async function confirmTimerReset() {
    if (!resetTimer || saving || resettingTimer.current) return;
    resettingTimer.current = true;
    try {
      const startedAt = new Date().toISOString();
      const saved = await persist((current) => ({
        timers: current.timers.map((timer) => timer.id === resetTimer.id
          ? { ...timer, durationSeconds: resetDuration(timer), startedAt, pausedAt: "", elapsedSeconds: 0n }
          : timer),
      }));
      if (!saved) return;
      announcedExpiry.current.delete(resetTimer.id);
      setExpiryAnnouncements((entries) => entries.filter((entry) => entry.timerId !== resetTimer.id));
      setResetTimerId(undefined);
    } finally {
      resettingTimer.current = false;
    }
  }

  const stepChoices = {
    steps: graph.steps, completed: session.completedSteps, currentIndex: currentStepIndex, disabled: saving,
  };
  const completedCount = graph.steps.filter(({ step }) => session.completedSteps.includes(step.id)).length;

  return <section aria-labelledby="cook-heading" className="recipe-page cook-page">
    <div className="cook-top-links">
      <Link to={`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision}?${recipeQuery}`} className="recipe-back"><ArrowLeft size={16} aria-hidden /> {t(strings.recipe.map)}</Link>
      <button type="button" className="recipe-control" onClick={() => {
        const target = timersHeading.current;
        target?.focus({ preventScroll: true });
        if (target && typeof target.scrollIntoView === "function") target.scrollIntoView({ block: "start" });
      }}><TimerIcon size={16} aria-hidden /> {t(strings.cook.timers)}</button>
    </div>
    <header className="recipe-hero-copy">
      <p className="recipe-revision">{t(strings.cook.cooking)} · {t(strings.recipe.revision, { revision: session.recipeRevision.toString() })} · {method.name || method.id}</p>
      <h1 id="cook-heading">{recipe.name}</h1>
      <p className="recipe-hero-meta">{isValidYield(recipe.canonicalYield) ? `${session.scale} ${recipe.servingUnit || t(strings.recipe.servings)}` : t(strings.recipe.yieldUnknown)}</p>
    </header>
    {!startingOnEntry && session.status === "active" && <aside className="cook-resume-banner" aria-label={t(strings.cook.sessionResumed)}>
      <History size={18} aria-hidden="true" />
      <div>
        <strong>{t(strings.cook.sessionResumed)}</strong>
        {graph.steps.length > 0 && <p>{t(strings.cook.resumedProgress, {
          step: Math.min(graph.steps.length, session.currentStepIndex + 1), total: graph.steps.length, completed: completedCount,
        })}</p>}
      </div>
    </aside>}
    {error && !resetTimer && <p role="alert" className="recipe-warning">{error}</p>}
    <div className={wideCook ? "cook-workspace cook-workspace-wide" : "cook-workspace"}>
      {wideCook && graph.steps.length > 0 && <nav className="recipe-panel cook-step-rail" aria-labelledby="cook-step-rail-title">
        <h2 id="cook-step-rail-title">{t(strings.cook.steps)}</h2>
        <CookStepChoices {...stepChoices} onSelect={moveToStep} />
      </nav>}
      {action && step ? <article className="recipe-panel cook-active-step">
        <p className="recipe-revision">{t(strings.cook.stepPosition, { number: action.number, total: method.steps.length })}</p>
        <h2>{action.title}</h2>
        {action.title !== step.instruction && <p>{step.instruction || t(strings.recipe.noInstruction)}</p>}
        <p className="recipe-step-dependency">{dependencyLabel(action)}{timingLabel(step) && ` · ${timingLabel(step)}`}</p>
        <section aria-label={t(strings.cook.stepIngredients)}><h3>{t(strings.cook.ingredientsComponents)}</h3><RecipeInputs inputs={action.inputs} /></section>
        {action.outputs.length > 0 && <p className="recipe-step-output">{t(strings.cook.makes, { outputs: action.outputs.map(({ name }) => name).join(", ") })}</p>}
        {(step.equipment.length > 0 || step.settings.length > 0) && <dl className="recipe-step-settings">
          {step.equipment.length > 0 && <div><dt>{t(strings.recipe.equipment)}</dt><dd>{step.equipment.join(", ")}</dd></div>}
          {step.settings.length > 0 && <div><dt>{t(strings.recipe.settings)}</dt><dd>{step.settings.join(", ")}</dd></div>}
        </dl>}
        <div className="recipe-actions">
          <button type="button" className="recipe-control" disabled={currentStepIndex <= 0 || saving} onClick={() => moveToStep(currentStepIndex - 1)}>{t(strings.cook.previous)}</button>
          <button type="button" className="recipe-control" disabled={stepComplete || saving || finished} onClick={() => void persist(() => ({ completedSteps: [...session.completedSteps, step.id] }))}>{t(strings.cook.markDone)}</button>
          <button type="button" className="recipe-control recipe-primary" disabled={currentStepIndex >= method.steps.length - 1 || saving} onClick={() => moveToStep(currentStepIndex + 1)}>{t(strings.cook.next)}</button>
          {!wideCook && <button type="button" className="recipe-control" onClick={() => setStepListOpen(true)}>{t(strings.cook.allSteps)}</button>}
          {stepComplete && <span role="status">{t(strings.cook.stepDone)}</span>}
        </div>
      </article> : <article className="recipe-panel cook-active-step"><h2>{t(strings.cook.noSteps)}</h2><p>{t(strings.cook.finishStill)}</p></article>}
      <article className="recipe-panel cook-timers-panel">
        <h2 id="cook-timers" ref={timersHeading} tabIndex={-1}>{t(strings.cook.timers)}</h2>
        <p role="status" aria-live="polite" aria-atomic="false" className="sr-only">{expiryAnnouncements.map(({ message }) => message).join(" ")}</p>
        <form className="recipe-settings" onSubmit={(event) => { event.preventDefault(); startTimer(); }}>
          <label>{t(strings.cook.timerMinutes)}<input className="recipe-control recipe-yield" inputMode="decimal" value={timerMinutes} onChange={(event) => setTimerMinutes(event.target.value)} /></label>
          <button className="recipe-control" disabled={!step || !validTimer || saving || finished}>{t(strings.cook.startTimer)}</button>
        </form>
        {session.timers.length === 0 && <p className="recipe-step-dependency">{t(strings.cook.noTimers)}</p>}
        {!finished && session.timers.some((timer) => timer.pausedAt) && <p className="recipe-step-dependency">{t(strings.cook.reviewPaused)}</p>}
        {session.timers.length > 0 && <ul className="recipe-step-cards">{session.timers.map((timer) => {
          const remaining = Math.max(0, Number(timer.durationSeconds) - elapsed(timer, now));
          const duration = formatTimerDuration(remaining);
          const title = titles.get(timer.stepId) ?? timer.stepId;
          return <li key={timer.id} className="cook-timer">
            <p><strong>{duration}</strong> · {title}{remaining === 0 ? ` · ${t(strings.cook.elapsed)}` : timer.pausedAt && ` · ${t(strings.cook.paused)}`}</p>
            <div className="recipe-actions">
              <button type="button" className="recipe-control" disabled={saving || finished || (Boolean(timer.pausedAt) && remaining === 0)} onClick={() => toggleTimer(timer)}>{t(timer.pausedAt ? strings.cook.resume : strings.cook.pause)}</button>
              <button type="button" className="recipe-control" disabled={saving || finished} onClick={() => updateTimer(timer.id, (item) => ({ ...item, durationSeconds: item.durationSeconds + 60n }))}>{t(strings.cook.addMinute)}</button>
              <button type="button" className="recipe-control" disabled={saving || finished} aria-label={t(strings.cook.resetTimerFor, { step: title })} onClick={() => {
                setError("");
                setResetTimerId(timer.id);
              }}>{t(strings.cook.resetTimer)}</button>
              <button type="button" className="recipe-control" disabled={saving || finished} onClick={() => updateTimer(timer.id, () => undefined)}>{t(strings.cook.dismissTimer)}</button>
            </div>
          </li>;
        })}</ul>}
      </article>
      <article className="recipe-panel cook-finish-panel">
        <h2>{t(strings.cook.finish)}</h2>
        {yieldStatus}
        {finished ? <>
          <p role="status">{session.actualYield ? t(strings.cook.finishedWithYield, { amount: session.actualYield, unit: session.yieldUnit }) : t(strings.cook.finishedWithoutYield)}</p>
          {yieldDraft && <p className="recipe-warning">{t(strings.cook.yieldDraftConflict, { amount: yieldDraft.amount, unit: yieldDraft.unit })}</p>}
          {session.actualYield && (kitchenBatch
            ? <p>{t(strings.cook.stockUpdated, { available: kitchenBatch.availableAmount, amount: kitchenBatch.yieldAmount, unit: kitchenBatch.unit })}</p>
            : <><p>{t(strings.cook.stockConfirm)}</p>{stockGaps.length > 0 && <p className="recipe-warning">{t(strings.cook.stockPartial, { ingredients: stockGaps.join(", ") })}</p>}<button type="button" className="recipe-control recipe-primary" disabled={saving || !online} onClick={() => void addMeasuredYieldToKitchen()}>{t(saving ? strings.cook.updatingStock : strings.cook.addMeasuredYield)}</button></>)}
        </> : <>
          <p>{t(strings.cook.measureYield)}</p>
          <div className="recipe-settings"><label>{t(strings.cook.actualYieldOptional)}<input aria-label={t(strings.cook.actualYield)} aria-invalid={!validMeasuredYield} className="recipe-control recipe-yield" inputMode="decimal" maxLength={64} value={yieldAmount} disabled={saving || yieldNeedsReview || yieldIncompatible} onChange={(event) => editYield(event.target.value)} /></label></div>
          {!validMeasuredYield && <p className="recipe-warning">{t(strings.recipe.positiveYield)}</p>}
          {yieldIncompatible ? <p className="recipe-warning">{t(strings.cook.yieldDraftConflict, { amount: yieldDraft?.amount, unit: yieldDraft?.unit })}</p>
            : yieldVersionChanged && <p className="recipe-warning">{t(strings.cook.yieldSessionChanged)}</p>}
          <div className="recipe-actions">
            <button type="button" className="recipe-control recipe-primary" disabled={saving || !validMeasuredYield || !online || yieldNeedsReview || yieldIncompatible} onClick={() => void verifyOrFinish(false)}>{t(saving ? strings.cook.saving : strings.cook.finish)}</button>
            {yieldNeedsReview && !yieldIncompatible && <button type="button" className="recipe-control" onClick={() => void verifyOrFinish(true)} disabled={saving || !online}>{t(strings.cook.reviewCurrentSession)}</button>}
          </div>
        </>}
        {yieldDraft && <button type="button" className="recipe-control" onClick={() => updateDraft()} disabled={saving}>{t(strings.actualDrafts.discard)}</button>}
      </article>
    </div>
    {!wideCook && stepListOpen && <div className="cook-dialog-backdrop" data-cook-step-list>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-step-list-title" className="recipe-panel cook-dialog">
        <header><div><h2 id="cook-step-list-title">{t(strings.cook.steps)}</h2><p className="recipe-step-dependency">{method.name || method.id}</p></div>
          <button type="button" className="recipe-control" aria-label={t(strings.cook.closeSteps)} onClick={closeStepList}>{t(strings.cook.close)}</button>
        </header>
        <CookStepChoices {...stepChoices} onSelect={(index) => { closeStepList(); moveToStep(index); }} />
      </section>
    </div>}
    {resetTimer && <div className="cook-dialog-backdrop" data-cook-timer-reset>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-timer-reset-title" aria-describedby="cook-timer-reset-description" aria-busy={saving} className="recipe-panel cook-dialog">
        <h2 id="cook-timer-reset-title">{t(strings.cook.resetTimerTitle, { duration: formatTimerDuration(Number(resetDuration(resetTimer))) })}</h2>
        <p id="cook-timer-reset-description">{t(resetTimer.originalDurationSeconds > 0n ? strings.cook.resetTimerDescription : strings.cook.resetLegacyTimerDescription, {
          step: titles.get(resetTimer.stepId) ?? resetTimer.stepId,
        })}</p>
        {error && <p role="alert" className="recipe-warning">{error}</p>}
        <div className="recipe-actions">
          <button type="button" className="recipe-control" data-dialog-initial-focus disabled={saving} onClick={closeResetTimer}>{t(strings.cook.keepTimer)}</button>
          <button type="button" className="recipe-control recipe-primary" disabled={saving} onClick={() => void confirmTimerReset()}>{t(saving ? strings.cook.saving : strings.cook.confirmTimerReset)}</button>
        </div>
      </section>
    </div>}
  </section>;
}
