import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { Trans } from "react-i18next";
import { ArrowRight, CalendarDays, Clock3, ListChecks, ShoppingBasket } from "lucide-react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { OverlayActionBar, OVERLAY_ACTION_BAR_CONTRACT } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { formatDate, formatList, formatNumber } from "../../i18n/format";

import { applyPlan, exploreRecipes, generatePlan, getPlan, getPreparedCoverage, previewSwap, type ExploreFitReason, type ExploreRecipe, type PlanDraft, type PlanOccurrence, type PreparedCoverageGroup, type SavedMealEligibility } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { MealDeviationFeedback, SwapFeedback } from "../preferences/MealFeedback";
import { SwapUndo } from "../week/SwapUndo";
import { setMealIntake } from "../../api/nutrition";
import { CoverageTable, NutritionScopeTabs, SwapNutrition } from "../nutrition/CoverageTable";
import { scopeDescriptions, type NutritionScope } from "../nutrition/nutrients";
import { PlanNutritionReview } from "../nutrition/PlanNutritionReview";
import { useCoverage } from "../nutrition/useCoverage";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { getRecipe } from "../../api/recipes";
import { getProfile } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { listSupplementSchedules, scheduleAppliesOnLocalDate, type SupplementSchedule } from "../../api/supplement";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { leftoverReviewPath, prepRecipePath } from "../../lib/prepLinks";
import { localDateString } from "../../lib/dates";
import { isFlexibleMeal, mealPrioritiesPath } from "../../lib/priorityScope";
import { selectors } from "../../consts/selectors";
import { scheduledSupplementNutrients } from "../../lib/supplementNutrition";
import { MealMediaFrame } from "../media/mealMedia";
import { PrepImpact } from "../week/WeekPrep";
import { ActualDraftReview } from "../offline/ActualDraftReview";
import { CookingRecovery } from "./CookingRecovery";
import { connectionFailed, isOnline, normalizeQuantity, useActualDrafts, type PortionDraft } from "../offline/actualDrafts";
import { recordedPortion, summarizePortionDraft, validatePortionDraft } from "../offline/revalidateActualDrafts";
import { savedPlanFindingStatusKey, savedPlanReasonText } from "../onboarding/savedPlanLabels";

type TodayErrorKey = (typeof strings.today.errors)[keyof typeof strings.today.errors] | typeof strings.actualDrafts.invalidPortion;
type TodayError = { message: string } | { key: TodayErrorKey };

function todayError(error: unknown, fallback: TodayErrorKey): TodayError {
  return error instanceof Error ? { message: error.message } : { key: fallback };
}

const swapReasonOptions = [
  { id: "variety", label: strings.today.swap.reasonVariety },
  { id: "effort", label: strings.today.swap.reasonEffort },
  { id: "cost", label: strings.today.swap.reasonCost },
  { id: "ingredients", label: strings.today.swap.reasonIngredients },
] as const;

type SwapReason = (typeof swapReasonOptions)[number]["id"];
const varietyTerms = ["different", "variety", "new", "change"];

function localizedMealSlot(slot?: string) {
  const key = slot?.toLowerCase() ?? "meal";
  switch (key) {
    case "breakfast":
    case "lunch":
    case "dinner":
    case "snack":
    case "meal":
      return i18n.t(strings.today.slots[key]);
    default:
      return slot;
  }
}

function focusMeal(occurrences: readonly PlanOccurrence[] = [], at = new Date()) {
  const mealSlots = ["breakfast", "lunch", "dinner"];
  const next = at.getHours() < 11 ? 0 : at.getHours() < 15 ? 1 : 2;
  const order = [...mealSlots.slice(next), ...mealSlots.slice(0, next).reverse()];
  for (const slot of order) {
    const planned = occurrences.find((item) => item.recipeId && item.slotName?.toLowerCase() === slot);
    if (planned) return planned;
  }
  return occurrences.find((item) => item.recipeId) ?? occurrences[0];
}

function occurrenceKey(item?: Pick<PlanOccurrence, "date" | "slotName">) {
  return item ? `${item.date}:${item.slotName ?? "meal"}` : "";
}

export function TodayPage() {
  const { t } = useTranslation();
  const [draft, setDraft] = useState<PlanDraft>();
  const [savedDraft, setSavedDraft] = useState<PlanDraft>();
  const [latestSwapUndoId, setLatestSwapUndoId] = useState<string>();
  const todayHeading = useRef<HTMLHeadingElement>(null);
  const mealHeading = useRef<HTMLHeadingElement>(null);
  const weekHeading = useRef<HTMLHeadingElement>(null);
  const [savedMealEligibility, setSavedMealEligibility] = useState<SavedMealEligibility>();
  const [hasSavedPlan, setHasSavedPlan] = useState(false);
  const [staleToday, setStaleToday] = useState(false);
  const [latestToday, setLatestToday] = useState<Awaited<ReturnType<typeof getPlan>>>();
  const [staleSwapReplacement, setStaleSwapReplacement] = useState("");
  const [refreshingSwap, setRefreshingSwap] = useState(false);
  const [weekDraft, setWeekDraft] = useState<PlanDraft>();
  const [weekReadState, setWeekReadState] = useState<"loading" | "ready" | "error">("loading");
  const [weekRefresh, setWeekRefresh] = useState(0);
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [dayRetry, setDayRetry] = useState(0);
  const [failure, setError] = useState<TodayError>();
  const error = failure && ("key" in failure ? t(failure.key) : failure.message);
  const [workspaceId, setWorkspaceId] = useState("");
  const [action, setAction] = useState<"idle" | "saving" | "saved">("idle");
  const [hasDraft, setHasDraft] = useState(false);
  const [selectedOccurrenceKey, setSelectedOccurrenceKey] = useState("");
  const [intakeBusy, setIntakeBusy] = useState(false);
  const [intakeRefresh, setIntakeRefresh] = useState(0);
  const [query] = useSearchParams();
  const openRecordedNutrition = query.get("scope") === "recorded";
  const [nutritionScope, setNutritionScope] = useState<NutritionScope>(openRecordedNutrition ? "recorded" : "planned");
  const todayNutritionRef = useRef<HTMLDivElement>(null);
  const [swapCandidates, setSwapCandidates] = useState<ExploreRecipe[]>([]);
  const [swapBlockingReasons, setSwapBlockingReasons] = useState<ExploreFitReason[]>([]);
  const [supplements, setSupplements] = useState<SupplementSchedule[]>([]);
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [supplementState, setSupplementState] = useState<"loading" | "ready" | "error">("loading");
  const [swapOpen, setSwapOpen] = useState(false);
  const [replacementId, setReplacementId] = useState("");
  const [swapReason, setSwapReason] = useState<SwapReason>();
  const [swapReasonInsights, setSwapReasonInsights] = useState<Partial<Record<string, Awaited<ReturnType<typeof previewSwap>> | "loading" | "unavailable">>>({});
  const swapReviewEpoch = useRef(0);
  const latestSwapPreview = useRef(0);
  const [swapFeedback, setSwapFeedback] = useState<PreferenceMeal>();
  const [swapPreview, setSwapPreview] = useState<Awaited<ReturnType<typeof previewSwap>>>();
  const swapSheet = useRef<HTMLDivElement>(null);
  const swapReviewStart = useRef<HTMLElement | null>(null);
  const swapReviewTrigger = useRef<HTMLButtonElement | null>(null);
  const returnToSwapChoices = useRef(false);
  const navigate = useNavigate();
  const occurrence = draft?.occurrences.find((item) => occurrenceKey(item) === selectedOccurrenceKey) ?? focusMeal(draft?.occurrences);
  const prepDay = draft?.prep?.days.find((day) => day.date === occurrence?.date);
  const prepMeal = prepDay?.meals.find((meal) => meal.slotName === (occurrence?.slotName ?? "meal"));
  const isBatchSource = !occurrence?.leftoverSourceDate && Boolean(prepMeal?.batchYield);
  const prepTasks = prepDay?.tasks?.filter((task) => task.slotName === (occurrence?.slotName ?? "meal")) ?? [];
  const activeMinutes = prepTasks.reduce((minutes, task) => minutes + task.activeMinutes, 0);
  const elapsedMinutes = prepTasks.length ? Math.max(...prepTasks.map((task) => task.startMinute + task.activeMinutes + task.passiveMinutes))
    - Math.min(...prepTasks.map((task) => task.startMinute)) : 0;
  const todayChanges = describeTodayChanges(savedDraft, draft);
  const reviewingDraft = hasDraft && draft !== savedDraft;
  const requiredNutritionConflict = draft?.nutritionFit?.some((day) => day.status === "required_conflict");
  const todayLocal = localDateString();
  const dueSupplements = supplements.filter((schedule) => scheduleAppliesOnLocalDate(schedule, todayLocal));
  const coverage = useCoverage(workspaceId, todayLocal, todayLocal, draft, intakeRefresh, state === "ready");
  const daily = coverage.days[0];
  const intake = daily?.mealIntakes.find((item) => item.slotName === (occurrence?.slotName ?? "meal"));
  const savedMealFinding = !intake && occurrence?.date === todayLocal && occurrence.recipeId &&
    savedMealEligibility && !savedMealEligibility.unavailable &&
    savedMealEligibility.planRevision === savedDraft?.currentRevision &&
    savedMealEligibility.planRevision === draft?.currentRevision
    ? savedMealEligibility.findings.find((finding) => (
      finding.date === occurrence.date && finding.slotName === (occurrence.slotName || "meal") &&
      finding.recipeId === occurrence.recipeId && Number(finding.recipeRevision) === (occurrence.recipeRevision ?? 0) &&
      (finding.status === "ineligible" || finding.status === "needs_information")
    ))
    : undefined;
  const intakeDrafts = useActualDrafts(workspaceId, "portion");
  const hasPendingPortion = intakeDrafts.drafts.some((item) => item.date === occurrence?.date && item.slotName === (occurrence.slotName ?? "meal"));
  const [preparedCheck, setPreparedCheck] = useState<{ key: string; group?: PreparedCoverageGroup }>();
  const mealDate = occurrence?.date;
  const mealSlot = occurrence?.slotName ?? "meal";
  const recipeId = occurrence?.recipeId;
  const recipeRevision = occurrence?.recipeRevision;
  const savedRevision = savedDraft?.currentRevision;
  const preparedKey = !reviewingDraft && mealDate && recipeId && savedRevision !== undefined
    ? JSON.stringify([workspaceId, mealDate, mealSlot, recipeId, recipeRevision, String(savedRevision)])
    : "";
  const preparedGroup = preparedKey && preparedCheck?.key === preparedKey ? preparedCheck.group : undefined;
  const hasPreparedMeal = Boolean(preparedGroup?.batchIds.length);
  const batchPlan = isBatchSource && preparedGroup?.source.date === mealDate && preparedGroup?.source.slotName === mealSlot ? preparedGroup : undefined;
  const batchAmounts = batchPlan?.reservations.flatMap(({ meal, planned }) => {
    if (!normalizeQuantity(planned) || Number(planned) <= 0) return [];
    const slot = localizedMealSlot(meal.slotName);
    const label = meal.date === mealDate && meal.slotName === mealSlot ? slot : t(strings.today.day.batchLaterMeal, {
      day: formatWeekday(meal.date, "long"), slot,
    });
    return [t(strings.today.day.batchAllocation, { amount: planned, meal: label })];
  }) ?? [];
  const preparedReceipts = hasPreparedMeal ? daily?.preparedIntakes.filter((entry) => entry.slotName === mealSlot) ?? [] : [];
  const reversedPrepared = new Set(preparedReceipts.map((entry) => entry.correctionOf));
  const eatenFromBatch = preparedReceipts.reduce((amount, entry) =>
    !entry.correctionOf && !reversedPrepared.has(entry.id) ? amount + Number(entry.quantity) : amount, 0);
  const needsPreparedIntake = hasPreparedMeal && !intake;
  const checkingPreparation = Boolean(preparedKey && preparedCheck?.key !== preparedKey && intakeDrafts.online);
  const canLog = Boolean(!needsPreparedIntake && draft && draft === savedDraft && hasSavedPlan && occurrence?.recipeId && occurrence.recipeRevision && occurrence.quantity && /^\d+(\.\d+)?$/.test(occurrence.quantity) && Number(occurrence.quantity) > 0 && (!intake || intake.recipeId === occurrence.recipeId && intake.recipeRevision === BigInt(occurrence.recipeRevision)));
  const selectedCoverage = daily?.[nutritionScope];

  useEffect(() => {
    if (openRecordedNutrition && state === "ready") {
      setNutritionScope("recorded");
      todayNutritionRef.current?.focus();
    }
  }, [openRecordedNutrition, state]);

  useEffect(() => {
    if (!preparedKey || !workspaceId || !mealDate || !intakeDrafts.online) return;
    let active = true;
    getPreparedCoverage({ workspaceId, fromDate: mealDate, toDate: mealDate }, { fresh: true })
      .then(({ revision, groups }) => {
        const group = revision === savedRevision ? groups.find((item) => item.recipeId === recipeId && item.recipeRevision === recipeRevision &&
          item.reservations.some(({ meal }) => meal.date === mealDate && meal.slotName === mealSlot)) : undefined;
        if (active) setPreparedCheck({ key: preparedKey, group });
      })
      .catch(() => { if (active) setPreparedCheck({ key: preparedKey }); });
    return () => { active = false; };
  }, [preparedKey, workspaceId, mealDate, mealSlot, recipeId, recipeRevision, savedRevision, intakeDrafts.online]);

  const rankedSwapCandidates = [...swapCandidates].sort((left, right) => {
    const insightScore = (candidate: ExploreRecipe): number | undefined => {
      const insight = swapReasonInsights[candidate.recipeId];
      if (!insight || insight === "loading" || insight === "unavailable") return undefined;
      if (swapReason === "effort") {
        const days = insight.preview.prepChanges ?? [];
        if (!days.length || days.some(({ before, after }) => before.unknownMeals > 0 || after.unknownMeals > 0)) return undefined;
        return days.reduce((delta, { before, after }) => delta + after.activeMinutes - before.activeMinutes, 0);
      }
      const lines = insight.preview.shoppingChanges;
      if (swapReason === "ingredients") {
        const knownShortages = lines.map((change) => change.after?.missing).filter((value): value is string => Boolean(value && /^\s*\d+(?:\.\d+)?\b/.test(value)));
        if (knownShortages.length === 0) return undefined;
        return knownShortages.filter((value) => Number.parseFloat(value) > 0).length;
      }
      if (swapReason === "cost") {
        const money = (value: string | undefined) => {
          const match = value?.match(/^\s*(\d+(?:\.\d+)?)\s+([A-Z]{3})\s*$/);
          return match ? { amount: Number(match[1]), currency: match[2] } : undefined;
        };
        const before = lines.map((change) => money(change.before?.portionCost));
        const after = lines.map((change) => money(change.after?.portionCost));
        const known = [...before, ...after].filter((value): value is NonNullable<typeof value> => Boolean(value));
        if (known.length === 0 || known.some((value) => value.currency !== known[0]?.currency)) return undefined;
        if ([...before, ...after].some((value) => value === undefined && lines.some((line) => line.before || line.after))) return undefined;
        const beforeTotal = before.reduce((total, value) => total + (value?.amount ?? 0), 0);
        const afterTotal = after.reduce((total, value) => total + (value?.amount ?? 0), 0);
        return afterTotal - beforeTotal;
      }
      return undefined;
    };
    const score = (candidate: ExploreRecipe) => {
      if (swapReason !== "variety") return 0;
      const evidence = `${candidate.name} ${candidate.summary} ${candidate.fitReasons.map((reason) => reason.message).join(" ")}`.toLocaleLowerCase();
      return varietyTerms.reduce((count, term) => count + Number(evidence.includes(term)), 0);
    };
    if (swapReason && swapReason !== "variety") {
      const leftScore = insightScore(left);
      const rightScore = insightScore(right);
      if (leftScore !== undefined || rightScore !== undefined) {
        if (leftScore === undefined) return 1;
        if (rightScore === undefined) return -1;
        return leftScore - rightScore;
      }
      return 0;
    }
    return score(right) - score(left);
  });
  const targetImpactNotReported = Boolean(swapPreview && !swapPreview.preview.nutritionChanges?.length);
  const swapNeedsImpactReview = Boolean(swapPreview && (
    targetImpactNotReported || swapPreview.preview.nutritionChanges?.length || occurrence?.locked ||
    swapPreview.affectedDates.length > 1 || swapPreview.preview.shoppingChanges.length ||
    swapPreview.preview.relatedOccurrences.length || swapPreview.preview.preparedBatchImpacts.length
  ));
  const closeSwap = useCallback(() => {
    swapReviewEpoch.current++;
    setSwapOpen(false);
    setSwapPreview(undefined);
    setError(undefined);
  }, []);

  useDialogFocusTrap(swapOpen, closeSwap, ".today-swap-sheet");
  useLayoutEffect(() => {
    if (swapPreview) {
      const active = document.activeElement;
      if (active === swapReviewTrigger.current || !swapSheet.current?.contains(active)) swapReviewStart.current?.focus();
    } else if (returnToSwapChoices.current) {
      returnToSwapChoices.current = false;
      swapReviewTrigger.current?.focus();
    }
  }, [swapPreview]);

  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then(async (workspace) => {
      if (!mounted) return;
      setWorkspaceId(workspace.id);
      const range = { workspaceId: workspace.id, fromDate: todayLocal, toDate: todayLocal };
      const [result, profile] = await Promise.all([
        dayRetry ? getPlan(range, { fresh: true }) : getPlan(range),
        getProfile(workspace.id).catch((reason: unknown) => {
          if (reason instanceof ConnectError && reason.code === Code.NotFound) return undefined;
          throw reason;
        }),
      ]);
      return { result, profile };
    }).then((loaded) => {
      if (!mounted || !loaded) return;
      const { result, profile } = loaded;
      if (!result.hasPlan && !profile) {
        void navigate("/setup", { replace: true });
        return;
      }
      setDraft(result.draft);
      setSavedDraft(result.draft);
      setLatestSwapUndoId(result.latestUndo?.id);
      setSavedMealEligibility(result.savedMealEligibility);
      setHasSavedPlan(result.hasPlan);
      setSelectedOccurrenceKey(occurrenceKey(focusMeal(result.draft.occurrences)));
      setHasDraft(result.hasPlan);
      setState("ready");
    }).catch((err: unknown) => {
      if (mounted) { setError(todayError(err, strings.today.errors.loadPlan)); setState("error"); }
    });
    return () => { mounted = false; };
  }, [dayRetry, navigate, todayLocal]);

  useEffect(() => {
    if (dayRetry && state === "ready" && document.activeElement === todayHeading.current) {
      mealHeading.current?.focus();
    }
  }, [dayRetry, state]);

  useEffect(() => {
    if (!workspaceId) return;
    let mounted = true;
    const range = { workspaceId, fromDate: todayLocal, toDate: addLocalDays(todayLocal, 6) };
    const read = weekRefresh ? getPlan(range, { fresh: true }) : getPlan(range);
    void read.then(({ draft: week }) => {
      if (mounted) { setWeekDraft(week); setWeekReadState("ready"); }
    }).catch(() => { if (mounted) setWeekReadState("error"); });
    return () => { mounted = false; };
  }, [workspaceId, todayLocal, weekRefresh]);

  useEffect(() => {
    if (!workspaceId) return;
    let mounted = true;
    void Promise.all([listSupplementSchedules(workspaceId), listCatalogRevisions(workspaceId).catch(() => [])]).then(([items, revisions]) => {
      if (mounted) { setSupplements(items); setCatalog(revisions); setSupplementState("ready"); }
    }).catch(() => { if (mounted) setSupplementState("error"); });
    return () => { mounted = false; };
  }, [workspaceId]);

  function reloadWeek() {
    setWeekReadState("loading");
    setWeekRefresh((current) => current + 1);
  }

  function retryDay() {
    todayHeading.current?.focus();
    setError(undefined);
    setState("loading");
    setDayRetry((current) => current + 1);
  }

  async function makeTodayDraft(baseDraft = savedDraft) {
    if (!workspaceId) return;
    const today = localDateString();
    try {
      setError(undefined);
      const existing = (baseDraft?.occurrences ?? []).filter((item) => item.date === today);
      const mealSlots = existing.length ? existing.map((item) => ({ date: item.date, slotName: item.slotName ?? "meal", mode: item.mode ?? "flexible", quantity: item.quantity ?? "1", lockedRecipeId: item.locked ? item.recipeId : "" })) : [
        { date: today, slotName: "breakfast" }, { date: today, slotName: "lunch" }, { date: today, slotName: "dinner" }, { date: today, slotName: "snack", mode: "open" },
      ];
      const result = await generatePlan({ workspaceId, dates: [today], mealSlots });
      setDraft({ ...result });
      setSelectedOccurrenceKey(occurrenceKey(focusMeal(result.occurrences)));
      setHasDraft(true);
      setAction("idle");
      setStaleToday(false);
      setLatestToday(undefined);
    } catch (err) {
      setError(todayError(err, strings.today.errors.draftPlan));
    }
  }

  async function readSavedMealEligibility(revision: bigint) {
    if (!savedMealEligibility?.findings.length) return;
    const latest = await getPlan({ workspaceId, fromDate: todayLocal, toDate: todayLocal }, { fresh: true }).catch(() => undefined);
    return latest?.draft.currentRevision === revision ? latest.savedMealEligibility : undefined;
  }

  async function savePlan() {
    if (!draft || !workspaceId) return;
    setAction("saving");
    try {
      const saved = await applyPlan({ workspaceId, expectedRevision: draft.currentRevision, draft });
      const nextEligibility = await readSavedMealEligibility(saved.revision);
      const next = { ...draft, inputReferences: saved.inputReferences ?? draft.inputReferences, currentRevision: saved.revision };
      setSavedMealEligibility(nextEligibility);
      setDraft(next); setSavedDraft(next); setHasSavedPlan(true); setHasDraft(true); setAction("saved"); setStaleToday(false); setLatestToday(undefined);
      reloadWeek();
    }
    catch (err) { setError(todayError(err, strings.today.errors.savePlan)); if (isStalePlanConflict(err)) setStaleToday(true); setAction("idle"); }
  }

  async function confirmPortion(entry: PortionDraft, reviewed = true) {
    const { workspaceId, date, slotName, recipeId, recipeRevision, planRevision, quantity, remainingQuantity, previous, undo } = entry;
    await setMealIntake({
      workspaceId, expectedPlanRevision: BigInt(planRevision), date, slotName, recipeId, recipeRevision: BigInt(recipeRevision),
      quantity, remainingQuantity, ...(undo && { undo }),
      ...(reviewed && { expectedIntake: previous ? { ...previous, recipeRevision: BigInt(previous.recipeRevision) } : {} }),
    });
    setIntakeRefresh((current) => current + 1);
    if (!undo) setNutritionScope("recorded");
  }

  async function savePortion(quantity: string, remainingQuantity: string, undo = false) {
    if (!workspaceId || !occurrence || !draft || intakeBusy || hasPendingPortion || needsPreparedIntake || checkingPreparation) return;
    if (undo ? !intake : !canLog || !occurrence.recipeId || !occurrence.recipeRevision) return;
    const eaten = normalizeQuantity(quantity);
    const remaining = normalizeQuantity(remainingQuantity);
    if (!eaten || eaten === "0" || !remaining) {
      setError({ key: strings.actualDrafts.invalidPortion });
      return;
    }
    const entry: PortionDraft = {
      kind: "portion", id: crypto.randomUUID(), workspaceId, date: occurrence.date, slotName: occurrence.slotName ?? "meal",
      recipeId: undo && intake ? intake.recipeId : occurrence.recipeId,
      recipeRevision: String(undo && intake ? intake.recipeRevision : occurrence.recipeRevision),
      recipeName: occurrence.recipeName, plannedQuantity: occurrence.quantity ?? "",
      planRevision: String(draft.currentRevision), previous: recordedPortion(intake),
      quantity: eaten, remainingQuantity: remaining, undo,
    };
    setError(undefined);
    if (!isOnline()) {
      intakeDrafts.save(entry);
      return;
    }
    setIntakeBusy(true);
    try {
      await confirmPortion(entry, false);
    } catch (err) {
      if (connectionFailed(err)) intakeDrafts.save({ ...entry, receiptUnconfirmed: true });
      else setError(todayError(err, undo ? strings.today.errors.undoPortion : strings.today.errors.savePortion));
    }
    finally { setIntakeBusy(false); }
  }

  async function openSwap() {
    if (!workspaceId) return;
    const epoch = ++swapReviewEpoch.current;
    try {
      setError(undefined);
      const available = await exploreRecipes(workspaceId, occurrence?.date, occurrence?.slotName);
      if (epoch !== swapReviewEpoch.current) return;
      setSwapCandidates(available.candidates.filter((recipe) => recipe.recipeId !== occurrence?.recipeId).slice(0, 4));
      setSwapBlockingReasons(available.blockingReasons);
      setReplacementId(""); setSwapReason(undefined); setSwapReasonInsights({}); setSwapPreview(undefined); setSwapOpen(true);
    } catch (err) { setError(todayError(err, strings.today.errors.loadSwaps)); }
  }

  async function makeSwapPreview(recipeId = replacementId) {
    if (!draft || !workspaceId || !occurrence || !recipeId) return;
    const epoch = swapReviewEpoch.current;
    const request = ++latestSwapPreview.current;
    try {
      setError(undefined);
      const preview = await previewSwap({ workspaceId, expectedRevision: draft.currentRevision, date: occurrence.date, slotName: occurrence.slotName ?? "meal", replacementRecipeId: recipeId });
      if (epoch !== swapReviewEpoch.current || request !== latestSwapPreview.current) return;
      setSwapPreview(preview);
      setSwapReasonInsights((current) => ({ ...current, [recipeId]: preview }));
    }
    catch (err) {
      if (epoch === swapReviewEpoch.current && request === latestSwapPreview.current) setError(todayError(err, strings.today.errors.previewSwap));
    }
  }

  async function chooseSwapReason(reason: SwapReason) {
    const nextReason = swapReason === reason ? undefined : reason;
    setSwapReason(nextReason);
    if (!nextReason || nextReason === "variety" || !draft || !workspaceId || !occurrence) return;
    const epoch = swapReviewEpoch.current;
    const needsInsight = swapCandidates.filter((candidate) => !swapReasonInsights[candidate.recipeId]);
    if (needsInsight.length === 0) return;
    setSwapReasonInsights((current) => ({ ...current, ...Object.fromEntries(needsInsight.map((candidate) => [candidate.recipeId, "loading"])) }));
    await Promise.all(needsInsight.map(async (candidate) => {
      try {
        const insight = await previewSwap({ workspaceId, expectedRevision: draft.currentRevision, date: occurrence.date, slotName: occurrence.slotName ?? "meal", replacementRecipeId: candidate.recipeId });
        if (epoch === swapReviewEpoch.current) setSwapReasonInsights((current) => ({ ...current, [candidate.recipeId]: insight }));
      } catch {
        if (epoch === swapReviewEpoch.current) setSwapReasonInsights((current) => ({ ...current, [candidate.recipeId]: "unavailable" }));
      }
    }));
  }

  async function applySwap() {
    if (!swapPreview || !workspaceId) return;
    try {
      const applied = await applyPlan({ workspaceId, expectedRevision: swapPreview.revision, draft: swapPreview.preview.draft });
      const nextEligibility = await readSavedMealEligibility(applied.revision);
      const next = { ...swapPreview.preview.draft, inputReferences: applied.inputReferences ?? swapPreview.preview.draft.inputReferences, currentRevision: applied.revision };
      if (occurrence) {
        const original = mealFromSwapChanges(swapPreview.preview.changes, occurrence.date, occurrence.slotName ?? "meal", occurrence);
        if (original?.recipeId && original.recipeId !== replacementId) setSwapFeedback(original);
      }
      setSavedMealEligibility(nextEligibility);
      setLatestSwapUndoId(applied.undoId);
      setDraft(next); setSavedDraft(next); setHasSavedPlan(true); setSwapOpen(false); setSwapPreview(undefined); setStaleToday(false); setLatestToday(undefined);
      reloadWeek();
    } catch (err) { setError(todayError(err, strings.today.errors.applySwap)); if (isStalePlanConflict(err)) { setDraft(swapPreview.preview.draft); setStaleSwapReplacement(replacementId); setStaleToday(true); setSwapOpen(false); setSwapPreview(undefined); } }
  }

  async function reviewLatestToday() {
    if (!workspaceId) return;
    try { const today = localDateString(); setLatestToday(await getPlan({ workspaceId, fromDate: today, toDate: today })); }
    catch (err) { setError(todayError(err, strings.today.errors.loadLatest)); }
  }

  async function refreshAfterSwapUndo() {
    const today = localDateString();
    const result = await getPlan({ workspaceId, fromDate: today, toDate: today }, { fresh: true });
    setDraft(result.draft);
    setSavedDraft(result.draft);
    setSavedMealEligibility(result.savedMealEligibility);
    setLatestSwapUndoId(result.latestUndo?.id);
    setSelectedOccurrenceKey(occurrenceKey(focusMeal(result.draft.occurrences)));
    setHasSavedPlan(result.hasPlan);
    setHasDraft(result.hasPlan);
    setSwapFeedback(undefined);
    setError(undefined);
    reloadWeek();
    requestAnimationFrame(() => todayHeading.current?.focus());
  }

  function useLatestToday() {
    if (!latestToday) return;
    setSavedMealEligibility(latestToday.savedMealEligibility);
    setDraft(latestToday.draft); setSavedDraft(latestToday.draft); setHasDraft(latestToday.hasPlan); setHasSavedPlan(latestToday.hasPlan); setStaleToday(false); setLatestToday(undefined); setError(undefined);
    reloadWeek();
  }

  async function refreshStaleSwap() {
    if (!draft || !workspaceId || !occurrence || !staleSwapReplacement) return;
    setRefreshingSwap(true);
    try {
      const preview = await previewSwap({ workspaceId, expectedRevision: draft.currentRevision, date: occurrence.date, slotName: occurrence.slotName ?? "meal", replacementRecipeId: staleSwapReplacement });
      setSwapPreview(preview); setReplacementId(staleSwapReplacement); setSwapOpen(true); setStaleSwapReplacement(""); setError(undefined);
    } catch (err) { setError(todayError(err, strings.today.errors.refreshSwap)); }
    finally { setRefreshingSwap(false); }
  }

  function pinnedRecipePath(target: PlanOccurrence, revision: number) {
    const slotName = target.slotName ?? "meal";
    const selectedPrep = draft?.prep?.days.find((day) => day.date === target.date)?.meals.find((meal) =>
      meal.slotName === slotName && meal.recipeId === target.recipeId && meal.revision === revision);
    const plannedPrep = selectedPrep ?? {
      slotName, recipeName: target.recipeName, recipeId: target.recipeId, revision,
      householdPortions: target.householdQuantity, portions: target.quantity,
    };
    return prepRecipePath(plannedPrep, { date: target.date, slotName }, "/today", workspaceId);
  }

  async function openRecipe(target = occurrence) {
    if (!workspaceId || !target?.recipeId) return;
    if (target.recipeRevision && target.recipeRevision > 0) {
      void navigate(pinnedRecipePath(target, target.recipeRevision));
      return;
    }
    try { setError(undefined); const recipe = await getRecipe(workspaceId, target.recipeId); void navigate(`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}`); }
    catch (err) { setError(todayError(err, strings.today.errors.loadRecipe)); }
  }

  function startCookingForOccurrence(target = occurrence) {
    if (!target?.recipeId) return;
    if (!target.recipeRevision || target.recipeRevision < 1) {
      setError({ key: strings.today.errors.unpinnedMeal });
      return;
    }
    setError(undefined);
    void navigate(pinnedRecipePath(target, target.recipeRevision));
  }

  return (
    <section data-testid={selectors.pages.today} aria-labelledby="today-heading" className="today-page flex flex-col gap-6">
      <header className={state === "ready" && occurrence?.recipeId ? "sr-only" : "today-page-heading"}>
        <p>{t(strings.today.day.dateLabel, { date: formatTodayDate(todayLocal) })}</p>
        <h1 id="today-heading" ref={todayHeading} tabIndex={-1}>{t(strings.today.day.heading)}</h1>
      </header>
      <CookingRecovery />
      {state === "loading" && <p role="status" className="rounded border border-app-border bg-app-surface p-5 text-app-muted-foreground">{t(strings.today.day.loading)}</p>}
      {state === "error" && <div className="space-y-3 rounded border border-app-danger bg-app-surface-muted p-5">
        <p role="alert" className="text-app-danger">{error}</p>
        <button type="button" className="today-secondary-action" onClick={retryDay}>{t(strings.errorBoundary.retry)}</button>
      </div>}
      {state === "ready" && error && !swapOpen && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-4 text-app-danger">{error}</p>}
      <ActualDraftReview title={t(strings.actualDrafts.portionTitle)} {...intakeDrafts} summarize={summarizePortionDraft}
        validate={validatePortionDraft} confirm={confirmPortion} onAlreadyRecorded={() => setIntakeRefresh((current) => current + 1)} />
      {state === "ready" && staleToday && <section className="today-stale-review" aria-label={t(strings.today.day.staleReview)}>
        <h2>{t(strings.today.day.staleHeading)}</h2>
        <p>{t(strings.today.day.staleDescription)}</p>
        {!latestToday && <button type="button" className="today-primary-action" onClick={() => void reviewLatestToday()}>{t(strings.today.day.reviewLatest)}</button>}
        {latestToday && <>
          <div className="today-stale-diffs"><div><h3>{t(strings.today.day.savedChanges)}</h3><TodayChangeList changes={describeTodayChanges(savedDraft, latestToday.draft)} empty={t(strings.today.day.savedRevisionOnly)} /></div><div><h3>{t(strings.today.day.yourDraft)}</h3><TodayChangeList changes={describeTodayChanges(savedDraft, draft)} empty={t(strings.today.day.noLocalChanges)} /></div></div>
          <div className="today-hero-actions"><button type="button" className="today-primary-action" onClick={useLatestToday}>{t(strings.today.day.useLatest)}</button><button type="button" className="today-secondary-action" onClick={() => { setSavedDraft(latestToday.draft); setSavedMealEligibility(latestToday.savedMealEligibility); setHasSavedPlan(latestToday.hasPlan); void makeTodayDraft(latestToday.draft); }}>{t(strings.today.day.replanLatest)}</button></div>
        </>}
      </section>}
      {state === "ready" && draft && hasSavedPlan && !staleToday && todayChanges.length > 0 && <section className="today-stale-review" aria-label={t(strings.today.day.reviewChanges)}><h2>{t(strings.today.day.reviewChanges)}</h2><TodayChangeList changes={todayChanges} empty={t(strings.today.day.noChanges)} /></section>}
      {state === "ready" && staleSwapReplacement && !staleToday && <section className="today-stale-review" aria-label={t(strings.today.swap.freshReview)}><h2>{t(strings.today.swap.refreshHeading)}</h2><p>{t(strings.today.swap.refreshDescription)}</p><button type="button" className="today-primary-action" disabled={refreshingSwap} onClick={() => void refreshStaleSwap()}>{refreshingSwap ? t(strings.today.swap.refreshing) : t(strings.today.swap.refresh)}</button><button type="button" className="today-secondary-action" onClick={() => { setStaleSwapReplacement(""); if (savedDraft) setDraft(savedDraft); }}>{t(strings.today.day.discardDraft)}</button></section>}
      {state === "ready" && hasDraft && draft && (
        <article className="today-hero" aria-label={t(strings.today.day.nextMeal)}>
          <div className="today-hero-copy">
            <p className="today-hero-kicker">{occurrence ? t(strings.today.day.mealTime, { day: formatWeekday(occurrence.date), slot: localizedMealSlot(occurrence.slotName) }) : t(strings.today.day.readyWhenYouAre)}</p>
            <h2 ref={mealHeading} tabIndex={-1}>{occurrence?.recipeName || (occurrence ? t(strings.today.day.openSlot) : t(strings.today.day.chooseMeal))}</h2>
            {savedMealFinding
              ? <div role="status" className="mt-3 space-y-1 rounded-lg border border-app-danger bg-app-surface-muted px-3 py-2 text-sm">
                <strong className="text-app-danger">{t(savedPlanFindingStatusKey(savedMealFinding.status))}</strong>
                {savedMealFinding.reasons.length > 0 && <ul className="list-disc ps-5">
                  {savedMealFinding.reasons.map((reason, index) => <li key={`${reason.code}:${reason.rule}:${index}`}>{savedPlanReasonText(t, reason)}</li>)}
                </ul>}
              </div>
              : !isBatchSource && !occurrence?.leftoverSourceDate && <p>{occurrence?.recipeName ? occurrence.reason : occurrence ? t(strings.today.day.openSlotDescription) : t(strings.today.day.savedMealsAppear)}</p>}
            {occurrence?.leftoverSourceDate && <p>{t(strings.today.day.leftoversFrom, { date: formatTodayDate(occurrence.leftoverSourceDate), slot: localizedMealSlot(occurrence.leftoverSourceSlot) })}</p>}
            {occurrence?.householdQuantity && !isBatchSource && !occurrence.leftoverSourceDate && <p>{t(strings.household.prepAndPersonal, { amount: occurrence.householdQuantity, personal: occurrence.quantity })}</p>}
            {!savedMealFinding && isBatchSource && prepMeal?.batchYield && <p className="today-hero-batch">
              {batchAmounts.length > 0 ? <>
                <strong>{t(strings.today.day.batchCook, { amount: prepMeal.batchYield, unit: batchUnit(prepMeal.servingUnit, prepMeal.batchYield) })}</strong>
                {batchAmounts.map((amount, index) => <span className="today-batch-allocation" key={index}>{" · "}{amount}</span>)}
              </> : t(prepMeal.laterUses?.length === 1 ? strings.today.day.batchForOne : strings.today.day.batchForMany, {
                amount: prepMeal.batchYield, unit: batchUnit(prepMeal.servingUnit, prepMeal.batchYield),
              })}
            </p>}
            {elapsedMinutes > 0 && <p className="today-hero-timing">
              <Clock3 aria-hidden="true" size={16} />
              {t(strings.today.timing, { active: activeMinutes, elapsed: elapsedMinutes })}
            </p>}
            <div className="today-hero-actions">
              {savedMealFinding
                ? <Link className="today-primary-action" to={`/week?${new URLSearchParams({ workspace: workspaceId, start: savedMealFinding.date, date: savedMealFinding.date, range: "day" })}`}>{t(strings.setupPlanImpact.reviewWeek)} <ArrowRight size={18} aria-hidden="true" /></Link>
                : occurrence?.recipeId && (occurrence.leftoverSourceDate
                ? <Link className="today-primary-action" to={leftoverReviewPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" }, `/today?${new URLSearchParams({ workspace: workspaceId })}`, workspaceId)}>{t(strings.today.day.reviewPrepared)} <ArrowRight size={18} aria-hidden="true" /></Link>
                : <button type="button" className="today-primary-action" onClick={() => startCookingForOccurrence()} disabled={!occurrence.recipeRevision || occurrence.recipeRevision < 1}>{t(strings.recipe.startCook)} <ArrowRight size={18} aria-hidden="true" /></button>)}
              {!savedMealFinding && occurrence?.recipeId && <button type="button" className="today-secondary-action" onClick={() => void openSwap()}>{t(strings.today.swap.button)}</button>}
              {occurrence?.recipeId && <button type="button" className="today-text-action" onClick={() => void openRecipe()}>{t(strings.today.day.seeRecipeMap)}</button>}
              {!savedMealFinding && hasSavedPlan && !reviewingDraft && occurrence && occurrence.date === todayLocal && isFlexibleMeal(occurrence) &&
                <Link className="today-text-action today-priority-link" to={mealPrioritiesPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" })}>{t(strings.kitchenPreferences.setMealPriorities)}</Link>}
              {reviewingDraft && <button type="button" className="today-secondary-action" onClick={() => void savePlan()} disabled={action === "saving" || staleToday || Boolean(staleSwapReplacement) || requiredNutritionConflict}>{action === "saving" ? t(strings.today.day.saving) : t(strings.today.day.save)}</button>}
            </div>
            {!savedMealFinding && occurrence?.recipeId && (!occurrence.recipeRevision || occurrence.recipeRevision < 1) && <p className="text-sm text-app-warning">{t(strings.today.errors.unpinnedMeal)}</p>}
            {action === "saved" && <p role="status" className="today-success">{t(strings.today.day.saved)}</p>}
            {latestSwapUndoId && !reviewingDraft && !staleToday && <SwapUndo key={latestSwapUndoId} workspaceId={workspaceId} undoId={latestSwapUndoId}
              onUndone={refreshAfterSwapUndo}
              onReviewLatest={() => { void refreshAfterSwapUndo().catch((err: unknown) => setError(todayError(err, strings.today.errors.loadLatest))); }} />}
            {intake && <p role="status" className="today-success">{t(intake.quantity === "1" ? strings.today.intake.recordedSingle : strings.today.intake.recordedMultiple, { amount: intake.quantity })}{intake.remainingQuantity !== "0" && ` · ${t(strings.today.intake.remaining, { amount: intake.remainingQuantity })}`}{intake.recipeId !== occurrence?.recipeId && ` · ${t(strings.today.intake.previousMeal)}`}</p>}
            {eatenFromBatch > 0 && <p role="status" className="today-success">{t(eatenFromBatch === 1 ? strings.today.intake.recordedSingle : strings.today.intake.recordedMultiple, {
              amount: formatNumber(eatenFromBatch, { maximumFractionDigits: 12 }),
            })}</p>}
            {hasPreparedMeal && occurrence && !occurrence.leftoverSourceDate &&
              <Link className="today-text-action" to={leftoverReviewPath({ date: occurrence.date, slotName: mealSlot }, `/today?${new URLSearchParams({ workspace: workspaceId })}`, workspaceId)}>
                {t(strings.today.day.reviewPrepared)}
              </Link>}
            {!needsPreparedIntake && (intake || canLog) && <div className="today-intake-actions">
              <button type="button" className="today-text-action" onClick={() => void (intake ? savePortion(intake.quantity, intake.remainingQuantity, true) : savePortion(occurrence?.quantity ?? "", "0"))} disabled={intakeBusy || hasPendingPortion || checkingPreparation || coverage.state !== "ready" && (intakeDrafts.online || Boolean(intake))}>{intakeBusy ? t(strings.today.intake.updating) : hasPendingPortion ? t(strings.actualDrafts.portionPending) : intake ? intakeDrafts.online ? t(strings.today.intake.undoEaten) : t(strings.actualDrafts.draftUndo) : intakeDrafts.online ? t(strings.today.intake.ateThis) : t(strings.actualDrafts.draftEaten)}</button>
              {canLog && <details className="meal-intake-form" key={`${occurrence?.date}:${occurrence?.slotName}:${occurrence?.recipeId}:${intake?.quantity}:${intake?.remainingQuantity}`}>
                <summary>{intake ? t(strings.today.intake.correct) : t(strings.today.intake.logDifferent, { amount: occurrence?.quantity })}</summary>
                <form onSubmit={(event) => {
                  event.preventDefault();
                  const form = new FormData(event.currentTarget);
                  const quantity = form.get("quantity");
                  const remaining = form.get("remaining");
                  void savePortion(typeof quantity === "string" ? quantity : "", typeof remaining === "string" ? remaining : "");
                }}>
                  <label>{t(strings.today.intake.eatenPortions)}<input name="quantity" type="number" min="0.001" step="any" required defaultValue={intake?.quantity ?? occurrence?.quantity} /></label>
                  <label>{t(strings.today.intake.stillPlanned)}<input name="remaining" type="number" min="0" step="any" required defaultValue={intake?.remainingQuantity ?? "0"} /></label>
                  <button type="submit" className="today-secondary-action" disabled={intakeBusy || hasPendingPortion || checkingPreparation || intakeDrafts.online && coverage.state !== "ready"}>{intakeDrafts.online ? t(strings.today.intake.save) : t(strings.actualDrafts.savePortion)}</button>
                </form>
              </details>}
            </div>}
          </div>
          <MealMediaFrame workspaceId={workspaceId} className="today-hero-scene" preferScene recipeId={occurrence?.recipeId} recipeRevision={occurrence?.recipeRevision} label={occurrence?.recipeName ?? t(strings.today.day.plannedMeal)} fallbackText={t(strings.recipe.noPhoto)} priority />
        </article>
      )}
      {swapFeedback && <SwapFeedback key={`${occurrenceKey(swapFeedback)}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {reviewingDraft && draft?.nutritionFit && <PlanNutritionReview days={draft.nutritionFit} />}
      {reviewingDraft && draft?.evaluation?.evidenceGaps?.map((gap) => <p key={gap} className="text-sm text-app-muted">{gap}</p>)}
      {state === "ready" && !hasDraft && <article className="today-empty-state"><h2>{t(strings.today.day.nothingPlanned)}</h2><p>{t(strings.today.day.emptyDescription)}</p><button type="button" className="today-primary-action" onClick={() => void makeTodayDraft()}>{t(strings.today.day.draftMeals)}</button></article>}
      {state === "ready" && draft && (
        <details className="today-overview" open={openRecordedNutrition || undefined}>
          <summary className="today-day-summary">
            <CalendarDays size={23} aria-hidden="true" />
            <div><h2 id="today-overview-heading">{t(strings.today.wholeDay)}</h2><p>{t(strings.today.daySubtitle)}</p></div>
            <span>{t(strings.today.viewDay)} <span aria-hidden="true">›</span></span>
          </summary>
          <div className="today-day-content">
            {!savedMealFinding && (isBatchSource || occurrence?.leftoverSourceDate) && occurrence?.reason && <p className="text-sm text-app-muted-foreground">{occurrence.reason}</p>}
            <div className="today-day-utilities">
              {hasSavedPlan && !reviewingDraft && <button type="button" className="today-secondary-action" onClick={() => void makeTodayDraft()}>{t(strings.today.replanDay)}</button>}
              <Link className="today-text-action" to="/nutrition">{t(strings.today.manageGoals)} <span aria-hidden="true">›</span></Link>
            </div>
          {draft.occurrences.filter((item) => item !== occurrence).length === 0 && <p className="today-overview-empty">{t(strings.today.day.noOtherSlots)}</p>}
          <div className="today-slot-list">{draft.occurrences.filter((item) => item !== occurrence).map((item, index) => {
            const itemKey = `${item.date}:${item.slotName ?? "meal"}`;
            return <article key={`${item.date}-${item.slotName ?? index}`} className="today-slot-row">
              <span className="today-slot-name">{localizedMealSlot(item.slotName)}</span>
              <div><h3>{item.recipeName || t(strings.today.day.intentionallyOpen)}</h3><p>{item.recipeName ? item.reason : t(strings.today.day.openSlotDescription)}</p></div>
              <button type="button" aria-pressed={selectedOccurrenceKey === itemKey} onClick={() => { setSelectedOccurrenceKey(itemKey); }}>{selectedOccurrenceKey === itemKey ? t(strings.today.day.selected) : t(strings.today.day.selectSlot, { slot: localizedMealSlot(item.slotName) })}</button>
            </article>;
          })}</div>
          {draft.unresolved.map((item) => <div key={`${item.date}-${item.slotName ?? "meal"}-${item.code}`} className="today-unresolved"><strong>{item.slotName ? t(strings.today.day.slotReview, { slot: localizedMealSlot(item.slotName) }) : t(strings.today.day.mealReview)}</strong><p>{item.message}</p></div>)}
          <div className="today-nutrition" id="today-nutrition" ref={todayNutritionRef} tabIndex={-1}>
            <NutritionScopeTabs scope={nutritionScope} onChange={setNutritionScope} />
            <p className="text-sm text-app-muted-foreground">{t(scopeDescriptions[nutritionScope])}</p>
            {coverage.state === "loading" && <p role="status">{t(strings.today.day.checkNutrients)}</p>}
            {coverage.state === "error" && <div className="space-y-2">
              <p role="status">{t(strings.today.day.nutrientsUnavailable)}</p>
              <button type="button" className="today-text-action" onClick={() => {
                todayNutritionRef.current?.focus();
                setIntakeRefresh((current) => current + 1);
              }}>{t(strings.today.day.retryNutrients)}</button>
            </div>}
            {coverage.state === "ready" && selectedCoverage && <CoverageTable coverage={selectedCoverage} />}
          </div>
          </div>
        </details>
      )}
      {state === "ready" && (
        <section className="today-week-section" aria-labelledby="today-week-heading">
          <div className="today-section-heading">
            <h2 id="today-week-heading" ref={weekHeading} tabIndex={-1}>{t(strings.today.week.heading)}</h2>
            <Link to="/week">{t(strings.today.week.open)} <span aria-hidden="true">›</span></Link>
          </div>
          {weekReadState === "loading" && <p role="status" className="text-sm text-app-muted-foreground">{t(strings.today.week.loading)}</p>}
          {weekReadState === "error" && <div className="space-y-2">
            <p role="status" className="text-sm text-app-warning">{t(strings.today.week.unavailable)}</p>
            <button type="button" className="today-text-action" onClick={() => { weekHeading.current?.focus(); reloadWeek(); }}>{t(strings.today.week.retry)}</button>
          </div>}
          {weekReadState === "ready" && <ol className="today-week-strip" aria-label={t(strings.today.week.heading)}>
            {Array.from({ length: 7 }, (_, index) => {
              const date = addLocalDays(localDateString(), index);
              const meals = weekDraft?.occurrences.filter((item) => item.date === date && item.recipeId) ?? [];
              const preview = meals.find((item) => item.slotName === "dinner") ?? meals[0];
              return <li key={date}>
                <Link to={`/week?range=day&date=${date}`} aria-label={t(strings.today.week.dayMeal, { day: formatWeekday(date), meal: preview?.recipeName ?? t(strings.today.week.noMealLower) })}>
                  <span className="today-week-day">{formatWeekday(date)}</span>
                  {preview ? <MealMediaFrame workspaceId={workspaceId} className="today-week-photo" recipeId={preview.recipeId} recipeRevision={preview.recipeRevision} label={preview.recipeName} fallbackText={t(strings.recipe.noPhoto)} thumbnailOnly decorative /> : <span className="today-week-photo" aria-hidden="true"><span>＋</span></span>}
                  <strong>{preview?.recipeName ?? t(strings.today.week.noMeal)}</strong>
                </Link>
              </li>;
            })}
          </ol>}
        </section>
      )}
      {state === "ready" && <section className="today-shopping-footer" aria-label={t(strings.today.ready)}>
        <h2>{t(strings.today.ready)}</h2>
        <div>
          <Link to={`/groceries?fromDate=${todayLocal}&toDate=${todayLocal}`}><ShoppingBasket size={19} aria-hidden="true" />{t(strings.today.checkIngredients)}</Link>
          <Link to="/groceries"><ListChecks size={19} aria-hidden="true" />{t(strings.today.openGroceries)}</Link>
        </div>
      </section>}
      {state === "ready" && hasSavedPlan && !reviewingDraft && !swapOpen && occurrence?.recipeId && <MealDeviationFeedback key={`${occurrenceKey(occurrence)}:${occurrence.recipeId}`} workspaceId={workspaceId} meal={occurrence} />}
      {state === "ready" && <section aria-labelledby="today-supplements-heading" className="today-supplements">
        <div className="today-section-heading"><h2 id="today-supplements-heading">{t(strings.today.supplements.heading)}</h2><span>{t(strings.today.supplements.expectedToday)}</span></div>
        <p>{t(strings.today.supplements.explanation)}</p>
        {supplementState === "loading" && <p role="status">{t(strings.today.supplements.checking)}</p>}
        {supplementState === "error" && <p role="status">{t(strings.today.supplements.unavailable)}</p>}
        {supplementState === "ready" && (dueSupplements.length === 0
          ? <p>{t(strings.today.supplements.noSchedule)}</p>
          : <ul aria-label={t(strings.today.supplements.scheduledToday)}>
            {dueSupplements.map((schedule) => {
              const contributions = scheduledSupplementNutrients(schedule, catalog);
              return <li key={`${schedule.id}:${schedule.revision}`}>
                <Trans t={t} i18nKey={strings.today.supplements.scheduledItem} values={{
                  product: contributions[0]?.productName ?? schedule.productRevisionId,
                  dose: schedule.dose,
                  unit: schedule.doseUnit,
                }} components={{ productName: <strong /> }} />
                {schedule.localTimes.length > 0 && <span> · {formatList(schedule.localTimes)}</span>}
                <ul>{contributions.map((item, index) => {
                  const evidence = item.unresolvedReason || t(strings.today.supplements.expected, {
                    amount: item.amount, unit: item.unit, evidence: item.evidence || t(strings.today.supplements.catalogEvidence),
                  });
                  return <li key={`${schedule.id}:${schedule.revision}:${item.nutrientId}:${index}`}>
                    {item.nutrientId
                      ? t(strings.today.supplements.namedContribution, { name: item.nutrientId, evidence })
                      : t(strings.today.supplements.contribution, { evidence })}
                  </li>;
                })}</ul>
              </li>;
            })}
          </ul>)}
        <Link className="today-text-action" to="/nutrition#nutrition-supplement-intake">{t(strings.nutritionPage.supplementIntake.heading)}</Link>
      </section>}
      {swapOpen && <><div className="today-swap-backdrop" aria-hidden="true" /><div ref={swapSheet} role="dialog" aria-labelledby="today-swap-heading" aria-modal="true" className="today-swap-sheet">
        <header className="today-swap-header">
          <h2 id="today-swap-heading">{t(strings.today.swap.heading)}</h2>
          {!swapPreview && <button type="button" className="today-secondary-action" onClick={closeSwap}>{t(strings.actions.cancel)}</button>}
        </header>
        {error && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-4 text-app-danger">{error}</p>}
        <p className="today-swap-context">{t(strings.today.swap.context, { slot: occurrence?.slotName ? localizedMealSlot(occurrence.slotName) : t(strings.today.swap.thisMeal) })}</p>
        {swapCandidates.length === 0 ? <div className="today-swap-empty"><p role="status">{t(strings.today.swap.empty)}</p>{swapBlockingReasons.length > 0 && <><h3>{t(strings.today.swap.exclusions)}</h3><ul aria-label={t(strings.today.swap.savedExclusions)}>{swapBlockingReasons.map((reason, index) => <li key={`${reason.code}:${reason.rule}:${reason.reference}:${index}`}>{reason.message}{reason.rule ? ` · ${reason.rule}` : ""}</li>)}</ul><p>{t(strings.today.swap.reviewRules)}</p><div className="today-swap-actions"><Link className="today-secondary-action" to="/meals">{t(strings.today.swap.reviewMeals)}</Link><Link className="today-secondary-action" to="/kitchen?tab=preferences">{t(strings.today.swap.reviewRestrictions)}</Link></div></>}</div> : <ul className="today-swap-candidates" aria-label={t(strings.today.swap.alternatives)}>{rankedSwapCandidates.map((recipe) => {
          const selected = Boolean(swapPreview && replacementId === recipe.recipeId);
          return <li key={`${recipe.recipeId}:${recipe.recipeRevision}`}><div><h3>{recipe.name}</h3><p>{recipe.fitReasons[0]?.message ?? t(strings.today.swap.meetsRules)}</p><p className="today-swap-evidence">{t(strings.today.swap.unknownEffort)} <span aria-hidden="true">·</span> {t(strings.today.swap.unknownProtein)}</p></div><button type="button" className="today-secondary-action" data-dialog-initial-focus
            aria-label={selected ? undefined : t(strings.today.swap.reviewNamed, { recipe: recipe.name })}
            disabled={selected} onClick={(event) => {
              swapReviewTrigger.current = event.currentTarget;
              setReplacementId(recipe.recipeId);
              setSwapPreview(undefined);
              void makeSwapPreview(recipe.recipeId);
            }}>{t(selected ? strings.today.day.selected : strings.today.swap.review)}</button></li>;
        })}</ul>}
        <div className="today-swap-reasons" role="group" aria-label={t(strings.today.swap.reasons)}>{swapReasonOptions.map(({ id, label }) => <button type="button" key={id} aria-pressed={swapReason === id} onClick={() => void chooseSwapReason(id)}>{t(label)}</button>)}</div>
        <p className="today-swap-context">{t(strings.today.swap.evidenceExplanation)}</p>
        {Object.values(swapReasonInsights).some((insight) => insight === "loading") && <p role="status" className="today-swap-context">{t(strings.today.swap.checkingEvidence)}</p>}
        {swapPreview && <>
          <ul className="mt-4 space-y-1 text-sm text-app-foreground">
            {swapPreview.preview.changes.map((change) => <li key={`${change.date}-${change.slotName}`}>
              {t(strings.today.swap.change, {
                date: change.date, slot: localizedMealSlot(change.slotName), before: change.beforeName, after: change.afterName,
              })}
            </li>)}
          </ul>
          <SwapNutrition changes={swapPreview.preview.nutritionChanges} />
          {swapNeedsImpactReview
            ? <TodaySwapImpact review={swapPreview} nutritionUnavailable={targetImpactNotReported} locked={occurrence?.locked} headingRef={(heading) => { swapReviewStart.current = heading; }} />
            : <p ref={(note) => { swapReviewStart.current = note; }} tabIndex={-1} className="mt-3 text-sm text-app-muted-foreground">{t(strings.today.swap.singleSlot)}</p>}
        </>}
        {swapPreview && <OverlayActionBar
          className="today-swap-actions"
          label={t(strings.actions.swapLabel)}
          maxLabelLength={OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters}
          actions={[
            { id: "apply-swap", label: swapNeedsImpactReview ? t(strings.actions.applyChanges) : t(strings.actions.confirmSwap), onSelect: () => void applySwap(), primary: true },
            { id: "choose-another-meal", label: t(strings.actions.chooseAnother), onSelect: () => { returnToSwapChoices.current = true; setReplacementId(""); setSwapPreview(undefined); setError(undefined); } },
            { id: "cancel-swap", label: t(strings.actions.cancel), onSelect: closeSwap },
          ]}
        />}
      </div></>}
    </section>
  );
}


function TodaySwapImpact({ review, nutritionUnavailable, locked, headingRef }: {
  review: Awaited<ReturnType<typeof previewSwap>>;
  nutritionUnavailable: boolean;
  locked?: boolean;
  headingRef: (heading: HTMLHeadingElement | null) => void;
}) {
  const { t } = useTranslation();
  const { leftoverChanges, relatedOccurrences, preparedBatchImpacts, prepChanges, shoppingChanges } = review.preview;
  return <section aria-label={t(strings.today.swap.impact)} className="mt-4 rounded border bg-app-surface p-3">
    <h3 ref={headingRef} tabIndex={-1} className="font-medium text-app-foreground">{t(strings.today.swap.impactReview)}</h3>
    {nutritionUnavailable && <p className="mt-2 text-sm">{t(strings.today.swap.noNutritionImpact)}</p>}
    {locked && <p className="mt-2 text-sm">{t(strings.today.swap.lockedSlot)}</p>}
    <PrepImpact changes={prepChanges} />
    {leftoverChanges && leftoverChanges.length > 0 && <div className="mt-2 text-sm text-app-foreground">
      <h4 className="font-medium">{t(strings.today.swap.leftoverChanges)}</h4>
      <ul className="mt-1 list-disc pl-5">
        {leftoverChanges.map(({ meal, formerSource, freshCooking }) => <li key={`${meal.date}-${meal.slotName}`}>
          {t(freshCooking ? strings.today.swap.leftoverCookFresh : strings.today.swap.leftoverUseReplacement, {
            date: meal.date, slot: localizedMealSlot(meal.slotName),
            sourceDate: formerSource.date, sourceSlot: localizedMealSlot(formerSource.slotName),
          })}
        </li>)}
      </ul>
    </div>}
    {relatedOccurrences.length > 0 && <div className="mt-2 text-sm text-app-foreground">
      <h4 className="font-medium">{t(strings.today.swap.laterUses)}</h4>
      <p>{t(strings.today.swap.laterUsesDescription)}</p>
      <ul className="mt-1 list-disc pl-5">
        {relatedOccurrences.map((item) => <li key={`${item.date}-${item.slotName}`}>
          {t(strings.today.swap.relatedMeal, {
            date: item.date, slot: localizedMealSlot(item.slotName), recipe: item.recipeName, revision: item.recipeRevision,
          })}
          {item.locked && ` · ${t(strings.today.swap.locked)}`}
        </li>)}
      </ul>
    </div>}
    {preparedBatchImpacts.length > 0 && <div className="mt-2 text-sm text-app-foreground">
      <h4 className="font-medium">{t(strings.today.swap.preparedPortions)}</h4>
      <p>{t(strings.today.swap.preparedDescription)}</p>
      <ul className="mt-1 list-disc pl-5">
        {preparedBatchImpacts.map((item) => <li key={`${item.recipeId}-${item.recipeRevision}-${item.batchId}`}>
          {t(strings.today.swap.preparedBatch, {
            recipe: item.recipeName, revision: item.recipeRevision, batch: item.batchId, amount: item.available, unit: item.unit,
          })}
        </li>)}
      </ul>
    </div>}
    {shoppingChanges.length > 0
      ? <ul className="mt-2 space-y-2 text-sm text-app-foreground">
        {shoppingChanges.map((change) => {
          const line = change.after ?? change.before;
          if (!line) return null;
          return <li key={change.key}>
            <strong>{t(change.after ? strings.today.swap.shoppingAdded : strings.today.swap.shoppingRemoved)}:</strong>{" "}
            {t(strings.today.swap.shoppingLine, {
              label: line.label, need: line.need, stock: line.stock, missing: line.missing,
              packages: line.packageCount, price: line.price,
            })}
          </li>;
        })}
      </ul>
      : <p className="mt-1 text-sm text-app-muted-foreground">
        {t(strings.today.swap.noShopping, { dates: review.affectedDates.join(", ") })}
      </p>}
    <p className="mt-2 text-xs text-app-muted-foreground">{t(strings.today.swap.reviewOnly)}</p>
  </section>;
}


function addLocalDays(date: string, amount: number) {
  const value = new Date(`${date}T12:00:00`);
  value.setDate(value.getDate() + amount);
  return localDateString(value);
}
function formatTodayDate(date: string) {
  return formatDate(new Date(`${date}T12:00:00`), { month: "long", day: "numeric", year: "numeric" });
}
function formatWeekday(date: string, weekday: "short" | "long" = "short") {
  return formatDate(new Date(`${date}T12:00:00Z`), { weekday, timeZone: "UTC" });
}
function batchUnit(unit: string | undefined, amount: string) {
  return unit && !/^servings?$/i.test(unit) ? unit : i18n.t(strings.kitchen.servingUnit, { count: Number(amount) });
}

function isStalePlanConflict(err: unknown) {
  if (err instanceof ConnectError && err.code === Code.Aborted) return true;
  const isStaleText = (value: unknown) => typeof value === "string" && /aborted|stale|changed elsewhere|revision/i.test(value);
  if (typeof err !== "object" || err === null) return isStaleText(err);
  return ("message" in err && isStaleText(err.message)) || ("code" in err && isStaleText(err.code));
}

function describeTodayChanges(before: PlanDraft | undefined, after: PlanDraft | undefined) {
  if (!before || !after) return [];
  const previous = new Map(before.occurrences.map((item) => [`${item.date}|${item.slotName ?? "meal"}`, item]));
  const current = new Map(after.occurrences.map((item) => [`${item.date}|${item.slotName ?? "meal"}`, item]));
  const changes: string[] = [];
  const slotLabel = (item: PlanOccurrence) => i18n.t(strings.today.changes.slot, { date: item.date, slot: localizedMealSlot(item.slotName) });
  const openSlot = i18n.t(strings.today.day.openSlotLower);
  for (const [key, item] of current) {
    const prior = previous.get(key);
    const slot = slotLabel(item);
    if (!prior) changes.push(i18n.t(strings.today.changes.added, { slot, meal: item.recipeName || openSlot }));
    if (item.recipeId && (item.householdQuantity || prior?.householdQuantity) && (prior?.householdQuantity ?? prior?.quantity) !== (item.householdQuantity ?? item.quantity)) {
      changes.push(i18n.t(strings.household.review, { slot, amount: item.householdQuantity ?? item.quantity }));
    }
    if (prior && (prior.recipeId !== item.recipeId || prior.locked !== item.locked || prior.mode !== item.mode || prior.quantity !== item.quantity)) {
      const label = prior.locked === item.locked ? strings.today.changes.replaced
        : item.locked ? strings.today.changes.replacedLocked : strings.today.changes.replacedUnlocked;
      changes.push(i18n.t(label, { slot, before: prior.recipeName || openSlot, after: item.recipeName || openSlot }));
    }
  }
  for (const [key, item] of previous) {
    if (!current.has(key)) changes.push(i18n.t(strings.today.changes.removed, { slot: slotLabel(item), meal: item.recipeName || openSlot }));
  }
  return changes;
}

function TodayChangeList({ changes, empty }: { changes: string[]; empty: string }) {
  return changes.length ? <ul>{changes.map((change) => <li key={change}>{change}</li>)}</ul> : <p>{empty}</p>;
}
