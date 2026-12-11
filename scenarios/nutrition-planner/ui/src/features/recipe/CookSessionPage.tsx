import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Link, NavigationType, useLocation, useNavigate, useNavigationType, useParams, useSearchParams } from "react-router-dom";
import { ArrowLeft, Check, History, List, Timer as TimerIcon } from "lucide-react";
import { Code, ConnectError } from "@connectrpc/connect";
import type { Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { ensureWorkspace } from "../../api/workspace";
import { getRecipeRevision } from "../../api/recipes";
import { getCookingSession, saveCookingSession, type CookingSession, type Timer } from "../../api/cooking";
import { listInventoryBatches, prepareInventoryBatch, type BatchPreparationInput, type InventoryBatch } from "../../api/inventory";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { connectionFailed, isOnline, normalizeQuantity, useOnline } from "../offline/actualDrafts";
import { cookSessionIdentity, matchesCookSession, matchesYieldReceipt, readCookRawUseDraft, readCookYieldDraft, saveCookRawUseDraft, saveCookYieldDraft, type CookRawUseDraft, type CookYieldDraft } from "./cookYieldDraft";
import { buildMethodGraph, dependencyLabel, isValidYield, readableName, servingUnitForAmount, timingLabel, type GraphStep } from "./methodGraph";
import { RecipeInputs } from "./RecipeMap";
import { CookBatchReceipt, CookBatchReview, type RawIngredient } from "./CookBatchReview";
import { useBatchPreparation } from "./useBatchPreparation";
import { publishCookSession, timerOriginalDuration, timerSecondsElapsed, type TimerIntent } from "./cookTimerIntents";
import { useCookTimers } from "./useCookTimers";
import "./recipe.css";

function formatTimerDuration(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

function formatTimerExpiry(timer: Timer, now: number, language: string): string | undefined {
  const target = timer.expiredAt ? Date.parse(timer.expiredAt) : Date.parse(timer.startedAt) + Number(timer.durationSeconds - timer.elapsedSeconds) * 1000;
  const secondsAgo = Math.floor((now - target) / 1000);
  if (secondsAgo < 60 || !Number.isFinite(secondsAgo)) return;
  const format = new Intl.RelativeTimeFormat(language, { style: "short" });
  if (secondsAgo >= 86400) return format.format(-Math.floor(secondsAgo / 86400), "day");
  if (secondsAgo >= 3600) return format.format(-Math.floor(secondsAgo / 3600), "hour");
  return format.format(-Math.floor(secondsAgo / 60), "minute");
}

const wideCookQuery = "(min-width: 1120px)";
const isWideCookViewport = () => window.matchMedia(wideCookQuery).matches;
function subscribeWideCookViewport(notify: () => void) {
  const query = window.matchMedia(wideCookQuery);
  query.addEventListener("change", notify);
  return () => query.removeEventListener("change", notify);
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
  const navigate = useNavigate();
  const location = useLocation();
  const navigationType = useNavigationType();
  // A launch marker applies to the forward navigation from Start cooking.
  // A reload or history return opens the already persisted session.
  const entryState: unknown = location.state;
  const startingOnEntry = navigationType === NavigationType.Push && entryState !== null && typeof entryState === "object" &&
    "newCookingSessionId" in entryState && entryState.newCookingSessionId === sessionId;
  const wideCook = useSyncExternalStore(subscribeWideCookViewport, isWideCookViewport, () => false);
  const [query] = useSearchParams();
  const { t, i18n } = useTranslation();
  const [workspaceId, setWorkspaceId] = useState("");
  const [session, setSession] = useState<CookingSession>();
  const [kitchenBatch, setKitchenBatch] = useState<InventoryBatch>();
  const [recipe, setRecipe] = useState<Recipe>();
  const [yieldDraft, setYieldDraft] = useState<CookYieldDraft>();
  const [rawUseDraft, setRawUseDraft] = useState<CookRawUseDraft>();
  const [rawStorageError, setRawStorageError] = useState(false);
  const [yieldStorageError, setYieldStorageError] = useState<"save" | "remove">();
  const [sessionReload, setSessionReload] = useState(0);
  const yieldAmount = yieldDraft?.amount ?? "";
  const online = useOnline();
  const submittingFinish = useRef(false);
  const [reviewIndex, setReviewIndex] = useState<number>();
  const [timerMinutes, setTimerMinutes] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [finishError, setFinishError] = useState("");
  const [saving, setSaving] = useState(false);
  const timersHeading = useRef<HTMLHeadingElement>(null);
  const finishHeading = useRef<HTMLHeadingElement>(null);
  const cookHeading = useRef<HTMLHeadingElement>(null);
  const focusPane = useRef(false);
  const [pane, setPane] = useState<"steps" | "finish">();
  const [abandonConfirm, setAbandonConfirm] = useState(false);
  const [abandonError, setAbandonError] = useState("");
  const focusFinishStatus = useRef(false);
  const focusBatchReceipt = useRef(false);
  const focusedTimerControl = useRef<{ card: HTMLLIElement; control: HTMLElement }>();
  const [stepListOpen, setStepListOpen] = useState(false);
  const [stepOverride, setStepOverride] = useState<string>();
  const [resetSelection, setResetSelection] = useState<Timer>();
  const resettingTimer = useRef(false);
  const closeStepList = useCallback(() => setStepListOpen(false), []);
  const closeStepOverride = useCallback(() => setStepOverride(undefined), []);
  useDialogFocusTrap(stepListOpen && !wideCook, closeStepList, "[data-cook-step-list] [role=dialog]");
  useDialogFocusTrap(Boolean(stepOverride), closeStepOverride, "[data-cook-step-override] [role=dialog]");
  useEffect(() => {
    if (wideCook) closeStepList();
  }, [wideCook, closeStepList]);
  const closeResetTimer = useCallback(() => {
    if (!resettingTimer.current) setResetSelection(undefined);
  }, []);
  const closeAbandonConfirm = useCallback(() => {
    if (!saving) setAbandonConfirm(false);
  }, [saving]);
  useDialogFocusTrap(abandonConfirm, closeAbandonConfirm, "[data-cook-abandon] [role=dialog]");

  useEffect(() => {
    let active = true;
    setState("loading");
    setError("");
    setFinishError("");
    setPane(undefined);
    focusFinishStatus.current = false;
    focusBatchReceipt.current = false;
    setYieldDraft(undefined);
    setRawUseDraft(undefined);
    setRawStorageError(false);
    setYieldStorageError(undefined);
    setReviewIndex(undefined);
    setStepOverride(undefined);
    setTimerMinutes("");
    setResetSelection(undefined);
    void ensureWorkspace().then(async (workspace) => {
      const localDraft = readCookYieldDraft(workspace.id, sessionId);
      if (active) {
        setWorkspaceId(workspace.id);
        setYieldDraft(localDraft);
      }
      const saved = sessionReload && isOnline() ? await getCookingSession(workspace.id, sessionId, { fresh: true }) : await getCookingSession(workspace.id, sessionId);
      if (active && localDraft && matchesYieldReceipt(localDraft, saved) && saveCookYieldDraft(workspace.id, sessionId)) setYieldDraft(undefined);
      const [pinned, batches] = await Promise.all([getRecipeRevision(workspace.id, saved.recipeId, saved.recipeRevision), listInventoryBatches(workspace.id)]);
      if (active) {
        const batch = batches.find((item) => item.id === `cook-session:${saved.id}`);
        setSession(saved);
        setRecipe(pinned);
        setKitchenBatch(batch);
        setRawUseDraft(batch ? undefined : readCookRawUseDraft(workspace.id, saved));
        if (batch) saveCookRawUseDraft(workspace.id, saved.id);
        setState("ready");
      }
    }).catch((reason: unknown) => { if (active) { setError(reason instanceof Error ? reason.message : t(strings.cook.loadError)); setState("error"); } });
    return () => { active = false; };
  }, [sessionId, sessionReload, t]);

  const methodId = session?.methodId;
  const scale = session?.scale ?? "";
  const method = useMemo(() => recipe?.methods.find((candidate) => candidate.id === methodId), [recipe, methodId]);
  const graph = useMemo(() => recipe ? buildMethodGraph(recipe, method, scale) : undefined, [recipe, method, scale]);
  const currentStepIndex = reviewIndex ?? session?.currentStepIndex ?? 0;
  const action = graph?.steps[currentStepIndex];
  const stockIngredients = useMemo<RawIngredient[]>(() => (graph?.ingredients ?? []).map(({ ingredient, amount }) => ({
    label: ingredient.name || ingredient.id,
    itemId: (ingredient.id || ingredient.name).trim(),
    amount: amount && isValidYield(amount) ? amount : "",
    unit: ingredient.unit.trim(),
  })), [graph]);
  const draftedRaw = rawUseDraft?.amounts;
  const rawAmounts = useMemo(() => draftedRaw?.length === stockIngredients.length
    ? draftedRaw : stockIngredients.map(({ amount, itemId, unit }) => itemId && unit ? amount : ""), [draftedRaw, stockIngredients]);
  const step = action?.step;
  const finished = session?.status === "finished";
  const abandoned = session?.status === "abandoned";
  const closed = finished || abandoned;
  const timerSync = useCookTimers({
    session: state === "ready" && session?.id === sessionId ? session : undefined,
    online,
    onSession: (next, base) => {
      if (!matchesCookSession(cookSessionIdentity(base), next)) {
        setSessionReload((counter) => counter + 1);
        return;
      }
      setSession(next);
      if (yieldDraft && !yieldDraft.awaitingReceipt && yieldDraft.baseVersion === base.version.toString() &&
        matchesCookSession(yieldDraft, next) && base.status === next.status &&
        base.currentStepIndex === next.currentStepIndex && base.completedSteps.join("\0") === next.completedSteps.join("\0") &&
        base.version < next.version) {
        updateDraft({ ...yieldDraft, baseVersion: next.version.toString() });
      }
    },
  });
  const { now, timers } = timerSync;
  const resetTimer = timers?.find((timer) => resetSelection?.id === timer.id && resetSelection.startedAt === timer.startedAt &&
    resetSelection.pausedAt === timer.pausedAt && resetSelection.durationSeconds === timer.durationSeconds);
  useDialogFocusTrap(Boolean(resetTimer), closeResetTimer, "[data-cook-timer-reset] [role=dialog]");
  const timerBlocked = saving || timerSync.busy || timerSync.conflict || online && (timerSync.clockUncertain || Boolean(timerSync.draft));
  const timerCards = (timers ?? []).map((timer) => {
    const remaining = Math.max(0, Number(timer.durationSeconds) - timerSecondsElapsed(timer, now));
    const paused = Boolean(timer.pausedAt);
    const expired = Boolean(timer.expiredAt) || (paused || closed) && remaining === 0;
    return { timer, remaining, expired, paused, unverified: !expired && remaining === 0 };
  }).sort((a, b) => Number(a.expired) - Number(b.expired));
  const finishOnly = pane === "finish" || (closed && pane !== "steps");
  const yieldIncompatible = Boolean(yieldDraft && session && !matchesCookSession(yieldDraft, session));
  const yieldVersionChanged = Boolean(yieldDraft && yieldDraft.baseVersion !== session?.version.toString());
  const yieldNeedsReview = yieldVersionChanged || Boolean(yieldDraft?.awaitingReceipt);
  const proposedYield = normalizeQuantity(finished ? session.actualYield : yieldDraft?.amount.trim() ?? "");
  const proposedUnit = finished ? session.yieldUnit : yieldDraft?.unit ?? "";
  const sessionKey = session?.id;
  const recipeId = session?.recipeId;
  const recipeRevision = session?.recipeRevision;
  const batchInput = useMemo<BatchPreparationInput | undefined>(() => {
    if (!workspaceId || !sessionKey || !recipeId || !recipeRevision || !isValidYield(proposedYield) || !proposedUnit ||
      rawAmounts.some((amount) => amount.trim() && !isValidYield(amount))) return;
    const requirements = stockIngredients.flatMap(({ itemId, unit }, index) => {
      const amount = rawAmounts[index]?.trim() ?? "";
      return itemId && unit && amount ? [{ itemId, amount, unit }] : [];
    });
    return { workspaceId, batchId: `cook-session:${sessionKey}`, eventId: `cook-yield:${sessionKey}`, recipeId,
      recipeRevision, yieldAmount: proposedYield, unit: proposedUnit, requirements, unmeasuredRawCount: stockIngredients.length - requirements.length };
  }, [workspaceId, sessionKey, recipeId, recipeRevision, proposedYield, proposedUnit, stockIngredients, rawAmounts]);
  const { review, refresh, markStale } = useBatchPreparation(
    online && !abandoned && !kitchenBatch && (finished || !yieldIncompatible && !yieldNeedsReview) ? batchInput : undefined,
  );
  useLayoutEffect(() => {
    if (!focusPane.current) return;
    focusPane.current = false;
    (finishOnly ? finishHeading : cookHeading).current?.focus();
  }, [finishOnly]);
  useLayoutEffect(() => {
    if (!finished || saving || !focusFinishStatus.current) return;
    focusFinishStatus.current = false;
    if (!kitchenBatch) finishHeading.current?.focus();
  }, [finished, kitchenBatch, saving]);
  useLayoutEffect(() => {
    const last = focusedTimerControl.current;
    if (!last || last.control === document.activeElement || document.activeElement !== document.body) return;
    focusedTimerControl.current = undefined;
    const dismiss = last.card.isConnected && last.card.querySelector<HTMLButtonElement>("[data-cook-dismiss]");
    (last.control.isConnected ? last.control : dismiss || timersHeading.current)?.focus({ preventScroll: true });
  }, [timers, now, finished]);
  const titles = useMemo(() => new Map(graph?.steps.map((item) => [item.step.id, item.title])), [graph]);
  function timerTitle(timer: Timer) {
    const step = titles.get(timer.stepId) ?? timer.stepId;
    const siblings = timers?.filter((item) => item.stepId === timer.stepId) ?? [];
    return siblings.length > 1 ? t(strings.cook.numberedTimer, { step, number: siblings.findIndex((item) => item.id === timer.id) + 1 }) : step;
  }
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
      ...cookSessionIdentity(session), amount, unit: recipe.servingUnit || "serving",
      baseVersion: session.version.toString(), eventId: crypto.randomUUID(), awaitingReceipt: false,
    } : undefined);
  }

  async function persist(change: (current: CookingSession) => Partial<CookingSession>) {
    if (!session || !workspaceId || saving || timerSync.busy) return false;
    setSaving(true);
    try {
      const patch = change(session);
      const next = await saveCookingSession({
        workspaceId, sessionId: session.id, eventId: crypto.randomUUID(), expectedVersion: session.version,
        currentStepIndex: patch.currentStepIndex ?? session.currentStepIndex, completedSteps: patch.completedSteps ?? session.completedSteps,
        timers: patch.timers ?? session.timers, finish: false, actualYield: "", yieldUnit: "", status: patch.status,
      });
      setSession(next); setError("");
      publishCookSession(next);
      if (yieldDraft && !yieldDraft.awaitingReceipt && yieldDraft.baseVersion === session.version.toString() && matchesCookSession(yieldDraft, next)) {
        updateDraft({ ...yieldDraft, baseVersion: next.version.toString() });
      }
      return true;
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(strings.cook.saveError));
      return false;
    } finally { setSaving(false); }
  }

  async function pauseCooking() {
    if (!online || !session || session.status !== "active") return;
    if (await persist(() => ({ status: "paused" }))) void navigate(exitPath);
  }

  async function confirmAbandonCooking() {
    if (!online || !session || saving || (session.status !== "active" && session.status !== "paused")) return;
    setAbandonError("");
    if (await persist(() => ({ status: "abandoned" }))) {
      updateDraft();
      updateRawUseDraft();
      setAbandonConfirm(false);
      void navigate(exitPath);
    } else {
      setAbandonError(t(strings.cook.saveError));
    }
  }

  async function getCurrentSession() {
    const workspace = await ensureWorkspace({ fresh: true });
    if (workspace.id !== workspaceId) throw new Error(t(strings.actualDrafts.differentWorkspace));
    return getCookingSession(workspaceId, sessionId, { fresh: true });
  }

  async function verifyOrFinish(reviewOnly: boolean, recordBatch?: (current: CookingSession) => Promise<void>, skipYield = false) {
    if (!workspaceId || !session || !isOnline() || saving || timerSync.busy || submittingFinish.current) return;
    submittingFinish.current = true;
    setSaving(true);
    setFinishError("");
    try {
      const current = await getCurrentSession();
      const draft = skipYield ? undefined : yieldDraft;
      if (!matchesCookSession(cookSessionIdentity(session), current)) {
        setFinishError(t(strings.cook.yieldSessionChanged));
        return;
      }
      setSession(current);
      if (current.status === "finished") {
        const verifiedYield = draft && matchesYieldReceipt(draft, current);
        if (verifiedYield) updateDraft();
        if (recordBatch && (verifiedYield || session.status === "finished" && current.actualYield === session.actualYield && current.yieldUnit === session.yieldUnit)) {
          await recordBatch(current);
        }
        return;
      }
      if (draft && !matchesCookSession(draft, current)) return;
      if (reviewOnly && draft) {
        if (!isOnline()) return;
        updateDraft({ ...draft, baseVersion: current.version.toString(),
          eventId: draft.baseVersion === current.version.toString() ? draft.eventId : crypto.randomUUID(), awaitingReceipt: false });
        return;
      }
      if (current.version !== session.version || draft && current.version.toString() !== draft.baseVersion) {
        if (!draft) setFinishError(t(strings.cook.yieldSessionChanged));
        return;
      }
      if (!isOnline()) return;
      if (draft) updateDraft({ ...draft, awaitingReceipt: true });
      const saved = await saveCookingSession({
        workspaceId, sessionId, eventId: draft?.eventId ?? crypto.randomUUID(), expectedVersion: current.version,
        currentStepIndex: current.currentStepIndex, completedSteps: current.completedSteps, timers: current.timers,
        finish: true, actualYield: draft?.amount.trim() ?? "", yieldUnit: draft?.unit ?? "",
      });
      focusFinishStatus.current = true;
      setSession(saved);
      publishCookSession(saved);
      if (skipYield && saved.status === "finished" && !saved.actualYield) {
        if (yieldDraft) updateDraft();
        if (rawUseDraft) updateRawUseDraft();
      }
      if (draft && matchesYieldReceipt(draft, saved)) {
        updateDraft();
        if (recordBatch) await recordBatch(saved);
      }
    } catch (reason: unknown) {
      setFinishError(reason instanceof Error ? reason.message : t(recordBatch ? strings.cook.stockError : strings.cook.saveError));
    } finally {
      submittingFinish.current = false;
      setSaving(false);
    }
  }

  function updateRawUseDraft(draft?: CookRawUseDraft) {
    const saved = saveCookRawUseDraft(workspaceId, sessionId, draft);
    setRawStorageError(!saved);
    setRawUseDraft(draft);
  }

  function editRawUse(index: number, amount: string) {
    if (!session || rawUseDraft?.awaitingReceipt) return;
    updateRawUseDraft({ ...cookSessionIdentity(session), amounts: rawAmounts.map((previous, i) => i === index ? amount : previous), awaitingReceipt: false });
  }

  async function addMeasuredYieldToKitchen(current: CookingSession, input: BatchPreparationInput, reviewToken?: string) {
    if (!current.actualYield || !current.yieldUnit || !isOnline()) return;
    if (normalizeQuantity(current.actualYield) !== normalizeQuantity(input.yieldAmount) || current.yieldUnit !== input.unit) {
      throw new Error(t(strings.cook.yieldSessionChanged));
    }
    const alreadyRecorded = (await listInventoryBatches(workspaceId, { fresh: true })).find((batch) => batch.id === input.batchId);
    if (alreadyRecorded) {
      focusBatchReceipt.current = true;
      setKitchenBatch(alreadyRecorded);
      updateRawUseDraft();
      return;
    }
    const draft = { ...cookSessionIdentity(current), amounts: rawAmounts, awaitingReceipt: true, reviewToken };
    updateRawUseDraft(draft);
    try {
      const prepared = await prepareInventoryBatch({ ...input, reviewToken });
      focusBatchReceipt.current = true;
      setKitchenBatch(prepared);
      updateRawUseDraft();
      // Retain the confirmed stock in the normal offline read snapshot.
      void listInventoryBatches(workspaceId, { fresh: true }).catch(() => undefined);
    } catch (reason: unknown) {
      if (reason instanceof ConnectError && reason.code === Code.FailedPrecondition) {
        updateRawUseDraft({ ...draft, awaitingReceipt: false, reviewToken: undefined });
        markStale();
        return;
      }
      if (!connectionFailed(reason) && !(reason instanceof ConnectError && [Code.Unknown, Code.DeadlineExceeded, Code.Internal].includes(reason.code))) {
        updateRawUseDraft({ ...draft, awaitingReceipt: false, reviewToken: undefined });
      }
      throw reason;
    }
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
  const overrideAction = graph.steps.find((item) => item.step.id === stepOverride);
  const overridePrerequisiteNames = overrideAction ? [
    ...overrideAction.dependencies.flatMap((number) => {
      const prerequisite = graph.steps[number - 1];
      return prerequisite && !session.completedSteps.includes(prerequisite.step.id) ? [prerequisite.title] : [];
    }),
    ...overrideAction.missingDependencies.map(readableName),
  ] : [];
  const stepCount = graph.steps.length;
  const recipeQuery = new URLSearchParams(query);
  recipeQuery.set("method", method.id);
  recipeQuery.set("yield", session.scale);
  const recipePath = `/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision}?${recipeQuery}`;
  const requestedExit = query.get("return") ?? "";
  const exitPath = /^\/(meals|week|today|kitchen)(?:[/?#]|$)/.test(requestedExit) ? requestedExit : "/meals";
  const timerDuration = Math.floor(Number(timerMinutes) * 60);
  const validTimer = Number.isSafeInteger(timerDuration) && timerDuration > 0;
  const validMeasuredYield = yieldAmount.trim() === "" || isValidYield(yieldAmount);
  const plannedYieldUnit = servingUnitForAmount(recipe.servingUnit || "servings", session.scale);
  const recordedYieldUnit = servingUnitForAmount(session.yieldUnit, session.actualYield);
  const sourceDate = /^planned\.(\d{4}-\d{2}-\d{2})\.[a-f0-9]+\./.exec(session.id)?.[1];

  function moveToStep(index: number) {
    if (saving || index < 0 || index >= stepCount) return;
    if (finished) {
      setReviewIndex(index);
    } else {
      void persist(() => ({ currentStepIndex: index }));
    }
  }

  async function completeCurrentStep(allowUnfinishedPrerequisites = false) {
    const currentSession = session;
    const currentStep = step;
    const currentGraph = graph;
    const currentAction = action;
    if (!currentSession || !currentStep || !currentGraph || !currentAction || stepComplete || saving || timerSync.busy) return;
    const prerequisites = currentAction.dependencies
      .map((number) => currentGraph.steps[number - 1])
      .filter((item): item is GraphStep => item !== undefined && !currentSession.completedSteps.includes(item.step.id));
    if ((prerequisites.length || currentAction.missingDependencies.length) && !allowUnfinishedPrerequisites) {
      setStepOverride(currentStep.id);
      return;
    }
    if (await persist(() => ({ completedSteps: [...currentSession.completedSteps, currentStep.id] }))) setStepOverride(undefined);
  }

  function startTimer() {
    if (!validTimer || !step || timerBlocked) return;
    void timerSync.run({ kind: "start", timerId: crypto.randomUUID(), stepId: step.id, seconds: timerDuration, at: timerSync.at() });
  }

  function editTimer(timer: Timer, kind: Exclude<TimerIntent["kind"], "start">) {
    if (timerBlocked) return;
    void timerSync.run({ kind, timerId: timer.id, stepId: timer.stepId, at: timerSync.at() });
  }

  async function confirmTimerReset() {
    if (!resetTimer || timerBlocked || resettingTimer.current) return;
    resettingTimer.current = true;
    try {
      if (await timerSync.run({ kind: "reset", timerId: resetTimer.id, stepId: resetTimer.stepId, at: timerSync.at() })) {
        setResetSelection(undefined);
      }
    } finally {
      resettingTimer.current = false;
    }
  }

  const timerIssue = timerSync.issue && t({
    changed: strings.cook.timerChanged,
    unavailable: strings.cook.saveError,
    refreshFailed: strings.cook.timerUnavailable,
    cannotApply: strings.cook.timerCannotApply,
    storage: strings.cook.timerStorageError,
  }[timerSync.issue]);
  const timerActionLabels = {
    start: strings.cook.startTimer, pause: strings.cook.pause, resume: strings.cook.resume,
    extend: strings.cook.addMinute, reset: strings.cook.resetTimer, dismiss: strings.cook.dismissTimer,
  };
  const stepChoices = {
    steps: graph.steps, completed: session.completedSteps, currentIndex: currentStepIndex, disabled: saving,
  };
  const completedCount = graph.steps.filter(({ step }) => session.completedSteps.includes(step.id)).length;
  const replayToken = rawUseDraft?.awaitingReceipt ? rawUseDraft.reviewToken : undefined;
  const reviewToken = replayToken || (review.status === "ready" ? review.preview.reviewToken : undefined);
  const previewAllowsConfirmation = Boolean(replayToken || review.status === "ready");
  const FinishHeading = finishOnly ? "h1" : "h2";

  return <section data-testid={selectors.pages.cook} aria-labelledby={finishOnly ? "cook-finish-heading" : "cook-heading"}
    className={`recipe-page cook-page${finishOnly ? " cook-page-finish" : ""}`}>
    <div className={finishOnly ? "cook-top-links" : "cook-top-links cook-focus-links"}>
      {finishOnly ? <Link to={recipePath} className="recipe-back"><ArrowLeft size={16} aria-hidden /> {t(strings.recipe.map)}</Link>
        : <div className="cook-navigation-links">
          <Link data-testid={selectors.cookActions.exit} to={exitPath} className="recipe-back"><ArrowLeft size={16} aria-hidden /> {t(strings.cook.exitCooking)}</Link>
          <Link to={recipePath} className="recipe-back">{t(strings.cook.fullRecipe)}</Link>
        </div>}
      <div className="recipe-actions">
        {finishOnly ? <button type="button" className="recipe-control" onClick={() => {
          focusPane.current = true;
          setPane("steps");
        }}>{t(strings.cook.backToSteps)}</button> : <button type="button" className="recipe-control" onClick={() => {
          // The heading owns this focus transition; default focus scrolling stays
          // inside the app frame instead of scrolling the host document.
          timersHeading.current?.focus();
        }}><TimerIcon size={16} aria-hidden /> {t(strings.cook.timers)}</button>}
        {!finishOnly && <button type="button" className="recipe-control" disabled={!online || saving || timerSync.busy || session.status !== "active"} onClick={() => void pauseCooking()}>{t(strings.cook.pauseSession)}</button>}
        {!finishOnly && <button type="button" className="recipe-control" disabled={!online || saving || timerSync.busy || closed} onClick={() => { setAbandonError(""); setAbandonConfirm(true); }}>{t(strings.cook.abandonSession)}</button>}
        {!finishOnly && <button type="button" data-testid={selectors.cookActions.finish} className="recipe-control" onClick={() => {
          focusPane.current = true;
          setPane("finish");
        }}>{t(strings.cook.finish)}</button>}
      </div>
    </div>
    {!finishOnly && <p className="recipe-step-dependency" role="note">{t(strings.cook.pauseTimersNote)}</p>}
    {!finishOnly && <>
    <header className="recipe-hero-copy">
      <p className="recipe-revision">{t(strings.cook.cooking)} · {t(strings.recipe.revision, { revision: session.recipeRevision.toString() })} · {method.name || method.id}</p>
      <h1 id="cook-heading" ref={cookHeading} tabIndex={-1}>{recipe.name}</h1>
      <p className="recipe-hero-meta">{isValidYield(recipe.canonicalYield) ? `${session.scale} ${plannedYieldUnit}` : t(strings.recipe.yieldUnknown)}</p>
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
      {action && step ? <article className="cook-active-step">
        {!wideCook && <button type="button" className="recipe-control cook-steps-trigger" aria-haspopup="dialog" onClick={() => setStepListOpen(true)}>
          <List size={16} aria-hidden="true" /> {t(strings.cook.allSteps)}
        </button>}
        <p className="recipe-revision">{t(strings.cook.stepPosition, { number: action.number, total: stepCount })}</p>
        <h2>{action.title}</h2>
        <section className="cook-step-ingredients" aria-label={t(strings.cook.stepIngredients)}><h3>{t(strings.cook.ingredientsComponents)}</h3><RecipeInputs inputs={action.inputs} /></section>
        {action.title !== step.instruction && <p>{step.instruction || t(strings.recipe.noInstruction)}</p>}
        <p className="recipe-step-dependency">{dependencyLabel(action)}{timingLabel(step) && ` · ${timingLabel(step)}`}</p>
        {action.outputs.length > 0 && <p className="recipe-step-output">{t(strings.cook.makes, { outputs: action.outputs.map(({ name }) => name).join(", ") })}</p>}
        {(step.equipment.length > 0 || step.settings.length > 0) && <dl className="recipe-step-settings">
          {step.equipment.length > 0 && <div><dt>{t(strings.recipe.equipment)}</dt><dd>{step.equipment.join(", ")}</dd></div>}
          {step.settings.length > 0 && <div><dt>{t(strings.recipe.settings)}</dt><dd>{step.settings.join(", ")}</dd></div>}
        </dl>}
        <div className="cook-step-actions">
          {!closed && <button type="button" className={stepComplete ? "recipe-control cook-mark-done cook-step-complete" : "recipe-control recipe-primary cook-mark-done"}
            aria-disabled={stepComplete || saving} onClick={() => void completeCurrentStep()}><Check size={16} aria-hidden="true" /> {t(stepComplete ? strings.cook.stepDone : strings.cook.markDone)}</button>}
          {stepComplete && <p className={finished ? "cook-step-complete" : "sr-only"} role="status">{t(strings.cook.stepDone)}</p>}
          <button type="button" className="recipe-control" aria-disabled={currentStepIndex <= 0 || saving} onClick={() => moveToStep(currentStepIndex - 1)}>{t(strings.cook.previous)}</button>
          <button type="button" className="recipe-control" aria-disabled={currentStepIndex >= stepCount - 1 || saving} onClick={() => moveToStep(currentStepIndex + 1)}>{t(strings.cook.next)}</button>
        </div>
      </article> : <article className="recipe-panel cook-active-step"><h2>{t(strings.cook.noSteps)}</h2><p>{t(strings.cook.finishStill)}</p></article>}
      <article className="cook-timers-panel">
        <h2 id="cook-timers" ref={timersHeading} tabIndex={-1}>{t(strings.cook.timers)}</h2>
          {!closed && <p className="recipe-step-dependency">{t(strings.cook.timerAvailability)}</p>}
        {timerSync.clockUncertain && <p className="recipe-step-dependency">{t(online ? strings.cook.timerClockChecking : strings.cook.timerClockUncertain)}</p>}
        <p role="status" aria-live="polite" aria-atomic="false" aria-relevant="additions" className="sr-only">
          {timerSync.announcements.map(({ key, stepId }) => <span key={key}>{t(strings.cook.timerEnded, { step: titles.get(stepId) ?? stepId })} </span>)}
        </p>
        {timerIssue && !resetTimer && <p role="alert" className="recipe-warning">{timerIssue}</p>}
        {timerSync.issue === "refreshFailed" && online && <button type="button" className="recipe-control" onClick={() => void timerSync.refresh()}>{t(strings.cook.checkTimerStatus)}</button>}
        {timerSync.draft && <section className="recipe-panel cook-timer-draft" aria-label={t(strings.cook.pendingTimerChanges)}>
          <h3>{t(strings.cook.pendingTimerChanges)}</h3>
          <p className="recipe-step-dependency">{t(timerSync.conflict ? strings.cook.timerDraftConflict : strings.cook.timerDraftSaved)}</p>
          <ul>{timerSync.draft.intents.map((intent, index) =>
            <li key={index}>{t(timerActionLabels[intent.kind])} · {titles.get(intent.stepId) ?? intent.stepId}{intent.kind === "start" && ` · ${formatTimerDuration(intent.seconds)}`}</li>)}</ul>
          <div className="recipe-actions">
            {online && timerSync.conflict && !closed && <button type="button" className="recipe-control" disabled={timerSync.busy || saving || timerSync.clockUncertain}
              onClick={() => void timerSync.retryDraft()}>{t(strings.cook.applyTimerChanges)}</button>}
            <button type="button" className="recipe-control" disabled={timerSync.busy || saving}
              onClick={() => void timerSync.discardDraft()}>{t(strings.cook.discardTimerChanges)}</button>
          </div>
        </section>}
        {timerCards.length === 0 && <p className="recipe-step-dependency">{t(strings.cook.noTimers)}</p>}
        {timerCards.length > 0 && <ul className="recipe-step-cards">{timerCards.map(({ timer, remaining, expired, paused, unverified }) => {
          const title = timerTitle(timer);
          const toggle = t(paused ? strings.cook.resume : strings.cook.pause);
          const addMinute = t(strings.cook.addMinute);
          const dismiss = t(expired ? strings.cook.dismissExpiry : strings.cook.dismissTimer);
          const name = (action: string) => t(strings.cook.timerActionFor, { action, step: title });
          const when = expired ? formatTimerExpiry(timer, now, i18n.resolvedLanguage || i18n.language) : undefined;
          return <li key={timer.id} className="cook-timer"
            onFocusCapture={(event) => { focusedTimerControl.current = { card: event.currentTarget, control: event.target }; }}
            onBlurCapture={(event) => {
              if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) focusedTimerControl.current = undefined;
            }}>
            <div className="cook-timer-label">
              <h3>{title}</h3>
              <span>{t(expired ? strings.cook.elapsed : unverified ? strings.cook.timerUnverified : paused ? strings.cook.paused : strings.cook.running)}</span>
            </div>
            {expired
              ? <div className="cook-timer-expiry">
                <p className="cook-timer-expired-at">{when ? t(strings.cook.timerFinishedAt, { when }) : t(strings.cook.timerJustFinished)}</p>
                <p className="recipe-step-dependency">{t(strings.cook.timerStepSeparate)}</p>
              </div>
              : <p className="cook-timer-clock">{formatTimerDuration(remaining)}</p>}
            {unverified && <p className="recipe-step-dependency">{t(online ? strings.cook.timerOnlinePending : strings.cook.timerOfflinePending)}</p>}
            {!expired && !unverified && !closed && <div className="cook-timer-actions">
              <button type="button" className={paused ? "recipe-control recipe-primary" : "recipe-control"} aria-label={name(toggle)} aria-disabled={timerBlocked} onClick={() => editTimer(timer, paused ? "resume" : "pause")}>{toggle}</button>
              <button type="button" className="recipe-control" aria-label={name(addMinute)} aria-disabled={timerBlocked} onClick={() => editTimer(timer, "extend")}>{addMinute}</button>
            </div>}
            {!closed && <div className={expired ? "cook-timer-actions" : "cook-timer-actions cook-timer-secondary"}>
              <button type="button" data-cook-dismiss className={expired ? "recipe-control recipe-primary" : "recipe-control"} aria-label={name(dismiss)} aria-disabled={timerBlocked} onClick={() => editTimer(timer, "dismiss")}>{dismiss}</button>
              <button type="button" className="recipe-control" aria-disabled={timerBlocked} aria-label={t(strings.cook.resetTimerFor, { step: title })} onClick={() => {
                if (timerBlocked) return;
                setError("");
                setResetSelection(timer);
              }}>{t(strings.cook.resetTimer)}</button>
            </div>}
          </li>;
        })}</ul>}
        {!closed && timerCards.some(({ paused, expired }) => paused && !expired) && <p className="recipe-step-dependency">{t(strings.cook.reviewPaused)}</p>}
        {!closed && <form className="recipe-panel cook-timer-start" onSubmit={(event) => { event.preventDefault(); startTimer(); }}>
          <label>{t(strings.cook.timerMinutes)}<input className="recipe-control recipe-yield" inputMode="decimal" value={timerMinutes} onChange={(event) => setTimerMinutes(event.target.value)} /></label>
          <button className="recipe-control" disabled={!step || !validTimer || timerBlocked}>{t(strings.cook.startTimer)}</button>
        </form>}
      </article>
    </div>
    </>}
    <section className="cook-finish-panel" aria-labelledby="cook-finish-heading">
      <header className="cook-finish-heading">
        <FinishHeading id="cook-finish-heading" ref={finishHeading} tabIndex={-1}>{t(finished ? strings.cook.cookingFinished : abandoned ? strings.cook.sessionAbandoned : strings.cook.finishReview)}</FinishHeading>
        {finishOnly && <p>{recipe.name} · {t(strings.cook.plannedOutput, { amount: session.scale, unit: plannedYieldUnit })}</p>}
        {abandoned && <p role="status">{t(strings.cook.sessionAbandonedDescription)}</p>}
        {finished && !kitchenBatch && <p role="status">{session.actualYield ? t(strings.cook.finishedWithYield, { amount: session.actualYield, unit: recordedYieldUnit }) : t(strings.cook.finishedWithoutYield)}</p>}
        {!closed && <div className="recipe-actions">
          <button type="button" className="recipe-control" disabled={saving || !online || Boolean(yieldDraft?.awaitingReceipt)}
            onClick={() => void verifyOrFinish(false, undefined, true)}>{t(strings.cook.finishWithoutInventory)}</button>
          {yieldDraft && <button type="button" data-testid={selectors.cookActions.saveYield} className="recipe-control" disabled={saving || !validMeasuredYield || !online || yieldNeedsReview || yieldIncompatible}
            onClick={() => void verifyOrFinish(false)}>{t(strings.cook.saveYieldOnly)}</button>}
        </div>}
        {!closed && <p>{t(strings.cook.finishWithoutInventoryDescription)}</p>}
        {yieldStatus}
        {rawStorageError && <p role="alert" className="recipe-warning">{t(strings.actualDrafts.saveFailed)}</p>}
        {rawUseDraft && !rawUseDraft.awaitingReceipt && !rawStorageError && !yieldDraft && <p role="status">{t(strings.actualDrafts.savedOnDevice)}</p>}
        {rawUseDraft && !yieldDraft && !online && <p>{t(strings.cook.yieldReconnect)}</p>}
        {yieldDraft && (finished || yieldIncompatible
          ? <p className="recipe-warning">{t(strings.cook.yieldDraftConflict, { amount: yieldDraft.amount, unit: yieldDraft.unit })}</p>
          : yieldVersionChanged && <p className="recipe-warning">{t(strings.cook.yieldSessionChanged)}</p>)}
        {!abandoned && (yieldDraft || rawUseDraft && !rawUseDraft.awaitingReceipt) && <div className="recipe-actions">
          {yieldDraft && !finished && yieldNeedsReview && !yieldIncompatible && <button type="button" className="recipe-control" onClick={() => void verifyOrFinish(true)} disabled={saving || !online}>{t(strings.cook.reviewCurrentSession)}</button>}
          <button type="button" className="recipe-control" onClick={() => {
            updateDraft();
            if (rawUseDraft && !rawUseDraft.awaitingReceipt) updateRawUseDraft();
          }} disabled={saving}>{t(strings.actualDrafts.discard)}</button>
        </div>}
        {finishError && <p role="alert" className="recipe-warning">{finishError}</p>}
      </header>
      {kitchenBatch ? <CookBatchReceipt batch={kitchenBatch} focus={focusBatchReceipt.current} workspaceId={workspaceId} sourceDate={sourceDate} online={online} recordedYield={session.actualYield} />
        : (!abandoned && (!finished || session.actualYield)) && <CookBatchReview ingredients={stockIngredients} amounts={rawAmounts} saving={saving}
          canRecord={online && Boolean(batchInput) && previewAllowsConfirmation}
          isPlanned={Boolean(sourceDate)} online={online} review={review} onRefresh={refresh}
          pendingReceipt={Boolean(rawUseDraft?.awaitingReceipt)} onAmount={editRawUse}
          onConfirm={() => { if (batchInput && previewAllowsConfirmation) {
            void verifyOrFinish(false, (current) => addMeasuredYieldToKitchen(current, batchInput, reviewToken));
          } }}
          yieldField={finished
            ? <p className="cook-measured-output">{t(strings.cook.preparedOutput, { amount: session.actualYield, unit: recordedYieldUnit })}</p>
            : <div className="cook-actual-yield">
              <label htmlFor="cook-actual-yield">{t(strings.cook.actualYield)} · {plannedYieldUnit}</label>
              <input id="cook-actual-yield" data-testid={selectors.cookActions.actualYield} aria-label={t(strings.cook.actualYield)} aria-describedby="cook-actual-yield-hint"
                aria-invalid={!validMeasuredYield} className="recipe-control recipe-yield" inputMode="decimal" maxLength={64} value={yieldAmount}
                disabled={saving || yieldNeedsReview || yieldIncompatible} onChange={(event) => editYield(event.target.value)} />
              <p id="cook-actual-yield-hint" className={validMeasuredYield ? undefined : "recipe-warning"}>{t(validMeasuredYield ? strings.cook.preparedOutputHint : strings.recipe.positiveYield)}</p>
            </div>} />}
    </section>
    {!wideCook && stepListOpen && <div className="cook-dialog-backdrop" data-cook-step-list>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-step-list-title" className="recipe-panel cook-dialog">
        <header><div><h2 id="cook-step-list-title">{t(strings.cook.steps)}</h2><p className="recipe-step-dependency">{method.name || method.id}</p></div>
          <button type="button" className="recipe-control" aria-label={t(strings.cook.closeSteps)} onClick={closeStepList}>{t(strings.cook.close)}</button>
        </header>
        <CookStepChoices {...stepChoices} onSelect={(index) => { closeStepList(); moveToStep(index); }} />
      </section>
    </div>}
    {stepOverride && overrideAction && overridePrerequisiteNames.length > 0 && <div className="cook-dialog-backdrop" data-cook-step-override>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-step-override-title" aria-describedby="cook-step-override-description" className="recipe-panel cook-dialog">
        <h2 id="cook-step-override-title">{t(strings.cook.stepPrerequisiteTitle)}</h2>
        <p id="cook-step-override-description">{t(strings.cook.stepPrerequisiteDescription, { steps: overridePrerequisiteNames.join(", ") })}</p>
        <div className="recipe-actions">
          <button type="button" className="recipe-control" data-dialog-initial-focus onClick={closeStepOverride}>{t(strings.cook.stepPrerequisiteCancel)}</button>
          <button type="button" className="recipe-control recipe-primary" disabled={saving || timerSync.busy}
            onClick={() => void completeCurrentStep(true)}>{t(strings.cook.stepPrerequisiteOverride)}</button>
        </div>
      </section>
    </div>}
    {resetTimer && <div className="cook-dialog-backdrop" data-cook-timer-reset>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-timer-reset-title" aria-describedby="cook-timer-reset-description" aria-busy={saving || timerSync.busy} className="recipe-panel cook-dialog">
        <h2 id="cook-timer-reset-title">{t(strings.cook.resetTimerTitle, { duration: formatTimerDuration(Number(timerOriginalDuration(resetTimer))) })}</h2>
        <p id="cook-timer-reset-description">{t(resetTimer.originalDurationSeconds > 0n ? strings.cook.resetTimerDescription : strings.cook.resetLegacyTimerDescription, {
          step: timerTitle(resetTimer),
        })}</p>
        {(timerIssue || error) && <p role="alert" className="recipe-warning">{timerIssue || error}</p>}
        <div className="recipe-actions">
          <button type="button" className="recipe-control" data-dialog-initial-focus disabled={saving || timerSync.busy} onClick={closeResetTimer}>{t(strings.cook.keepTimer)}</button>
          <button type="button" className="recipe-control recipe-primary" disabled={timerBlocked} onClick={() => void confirmTimerReset()}>{t(saving || timerSync.busy ? strings.cook.saving : strings.cook.confirmTimerReset)}</button>
        </div>
      </section>
    </div>}
    {abandonConfirm && <div className="cook-dialog-backdrop" data-cook-abandon>
      <section role="dialog" aria-modal="true" aria-labelledby="cook-abandon-title" aria-describedby="cook-abandon-description" aria-busy={saving} className="recipe-panel cook-dialog">
        <h2 id="cook-abandon-title">{t(strings.cook.abandonTitle)}</h2>
        <p id="cook-abandon-description">{t(strings.cook.abandonDescription)}</p>
        {abandonError && <p role="alert" className="recipe-warning">{abandonError}</p>}
        <div className="recipe-actions">
          <button type="button" className="recipe-control" data-dialog-initial-focus disabled={saving} onClick={closeAbandonConfirm}>{t(strings.actions.cancel)}</button>
          <button type="button" className="recipe-control recipe-primary" disabled={saving || timerSync.busy || !online} onClick={() => void confirmAbandonCooking()}>{t(strings.cook.confirmAbandon)}</button>
        </div>
      </section>
    </div>}
  </section>;
}
