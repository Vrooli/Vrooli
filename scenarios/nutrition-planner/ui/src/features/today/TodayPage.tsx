import { EatingStrip, TodayShoppingCard } from "./TodaySidebar";
import { TodayTimeline } from "./TodayTimeline";
import "./today.css";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { Trans } from "react-i18next";
import { ArrowRight, CalendarDays, Clock3 } from "lucide-react";
import { Link, useNavigate, useOutletContext, useSearchParams } from "react-router-dom";
import { OverlayActionBar, OVERLAY_ACTION_BAR_CONTRACT } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import { formatDate, formatList, formatNumber } from "../../i18n/format";

import { applyPlan, exploreRecipes, generatePlan, getPlan, getPreparedCoverage, previewSwap, type ExploreFitReason, type ExploreRecipe, type PlanDraft, type PlanOccurrence, type PreparedCoverageGroup, type SavedMealEligibility } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { MealDeviationFeedback, SwapFeedback } from "../preferences/MealFeedback";
import { TodayWeekStrip } from "./TodayWeekStrip";
import { SwapUndo } from "../week/SwapUndo";
import { setMealIntake, type CoverageSlice } from "../../api/nutrition";
import { CoverageTable, NutritionScopeTabs, SwapNutrition } from "../nutrition/CoverageTable";
import { scopeDescriptions, type NutritionScope } from "../nutrition/nutrients";
import { PlanNutritionReview } from "../nutrition/PlanNutritionReview";
import { useCoverage } from "../nutrition/useCoverage";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { mealCoverageQuery } from "./useMealCoverage";
import { useQueries, useQuery } from "@tanstack/react-query";
import { getRecipe, getRecipeRevision } from "../../api/recipes";
import { getProfile } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { getMealTiming, type TimingWindow } from "../../api/timing";
import { listFastSchedules, type FastSchedule } from "../../api/fasting";
import { listSupplementSchedules, scheduleAppliesOnLocalDate, type SupplementSchedule } from "../../api/supplement";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { leftoverReviewPath, prepRecipePath } from "../../lib/prepLinks";
import { clockMinute, localDateString, localInstantString, minuteClock } from "../../lib/dates";
import { isFlexibleMeal, mealPrioritiesPath } from "../../lib/priorityScope";
import { selectors } from "../../consts/selectors";
import { scheduledSupplementNutrients } from "../../lib/supplementNutrition";
import { MealMediaFrame } from "../media/mealMedia";
import { Plate } from "../../nooch/Plate";
import { FuelCard } from "../../nooch/FuelCard";
import { NoochIcon } from "../../nooch/icons";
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

function occurrenceKey(item?: Pick<PlanOccurrence, "date" | "slotName">) {
  return item ? `${item.date}:${item.slotName ?? "meal"}` : "";
}

export function TodayPage() {
  const tools = useOutletContext<{ openCapture: () => void; openMovement: () => void; openPrep: (minutes: number) => void } | undefined>();
  const { t } = useTranslation();
  const [draft, setDraft] = useState<PlanDraft>();
  const [savedDraft, setSavedDraft] = useState<PlanDraft>();
  const [latestSwapUndoId, setLatestSwapUndoId] = useState<string>();
  const todayHeading = useRef<HTMLHeadingElement>(null);
  const mealHeading = useRef<HTMLHeadingElement>(null);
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
  const [timingWindows, setTimingWindows] = useState<TimingWindow[]>([]);
  const [fastSchedules, setFastSchedules] = useState<FastSchedule[]>([]);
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
  const [clock, setClock] = useState(() => new Date());
  useEffect(() => {
    let timer: number;
    const tick = () => {
      window.clearTimeout(timer);
      const at = new Date();
      setClock(at);
      timer = window.setTimeout(tick, 60_000 - at.getTime() % 60_000);
    };
    tick();
    window.addEventListener("focus", tick);
    return () => { window.clearTimeout(timer); window.removeEventListener("focus", tick); };
  }, []);
  const todayLocal = localDateString(clock);
  const dueSupplements = supplements.filter((schedule) => scheduleAppliesOnLocalDate(schedule, todayLocal));
  const coverage = useCoverage(workspaceId, todayLocal, todayLocal, draft, intakeRefresh, state === "ready");
  const daily = coverage.days[0];
  const dayGroup = [0, 6].includes(clock.getDay()) ? "weekend" : "weekday";
  const eatMinute = (slot?: string) => (slot ? eatMinuteFor(timingWindows, slot, dayGroup) : undefined);
  const eatenSlots = new Set((daily?.mealIntakes ?? []).map((recorded) => recorded.slotName));
  const todayOccurrences = (draft?.occurrences ?? [])
    .filter((item) => item.date === todayLocal)
    .slice()
    .sort((left, right) => orderMinute(eatMinute(left.slotName), left.slotName) - orderMinute(eatMinute(right.slotName), right.slotName));

  // Explicit selections allow review and corrections. Automatic focus follows
  // the first outstanding meal as coverage and timing arrive independently.
  const remainingMeals = todayOccurrences.filter(item => item.recipeId && !eatenSlots.has(item.slotName ?? "meal"));
  const occurrence = draft?.occurrences.find(item => occurrenceKey(item) === selectedOccurrenceKey)
    ?? remainingMeals[0] ?? todayOccurrences.find(item => item.recipeId) ?? draft?.occurrences[0];
  const recordedFocus = occurrence?.date === todayLocal && eatenSlots.has(occurrence.slotName ?? "meal");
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
  const { data: ingredients } = useQuery({
    queryKey: ["meal-ingredients", workspaceId, recipeId, recipeRevision],
    enabled: Boolean(workspaceId && recipeId && recipeRevision),
    queryFn: async () => {
      if (!recipeId || !recipeRevision) return [];
      const recipe = await getRecipeRevision(workspaceId, recipeId, BigInt(recipeRevision));
      return recipe.ingredients;
    },
    staleTime: Infinity,
    retry: false,
  });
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
  // The one sentence that answers the day (redesign principle: answer first).
  // It reads the same coverage the fuel card does: the plan is where the day
  // lands, the recorded slice is what is already eaten, and the first target is
  // the goal. Unknown stays unknown — the clause is only added when known.
  const dayAnswer = (() => {
    if (!hasSavedPlan && !hasDraft) return t(strings.today.day.answer.nothing);
    const mealCount = remainingMeals.length;
    const remaining = mealCount === 0 && eatenSlots.size ? t(strings.today.board.allRecorded) : mealCount === 1
      ? t(strings.today.day.answer.remainingOne)
      : t(strings.today.day.answer.remainingMany, { count: mealCount });
    const planned = coverage.state === "ready" ? daily?.planned?.nutrients.find((nutrient) => nutrient.nutrientId === "energy_kcal") : undefined;
    const recorded = coverage.state === "ready" ? daily?.recorded?.nutrients.find((nutrient) => nutrient.nutrientId === "energy_kcal") : undefined;
    const forecast = coverage.state === "ready" ? daily?.expected?.nutrients.find(item => item.nutrientId === "energy_kcal") : undefined;
    const land = knownNumber(forecast?.known) ?? knownNumber(planned?.known) ?? knownNumber(recorded?.known);
    const target = planned?.targets[0] ?? forecast?.targets[0] ?? recorded?.targets[0];
    const lower = knownNumber(target?.lower);
    const upper = knownNumber(target?.upper);
    const landingText = land === undefined ? "" : t(strings.today.day.answer.landing, { kcal: formatNumber(Math.round(land)) });
    let fitText = "";
    if (land !== undefined && lower !== undefined && upper !== undefined) {
      fitText = land < lower ? t(strings.today.day.answer.short, { kcal: formatNumber(Math.round(lower - land)) })
        : land > upper ? t(strings.today.day.answer.over, { kcal: formatNumber(Math.round(land - upper)) })
          : t(strings.today.day.answer.inside);
    }
    return t(strings.today.day.answer.summary, { remaining, landingText, fitText });
  })();

  // The redesign's clock: the learned eating window for this slot, the live fast
  // and the per-meal facts. All are read-only projections of real data.
  const nowMinute = clock.getHours() * 60 + clock.getMinutes();
  const occurrenceMinute = eatMinute(occurrence?.slotName);
  const yesterday = new Date(clock.getFullYear(), clock.getMonth(), clock.getDate() - 1);
  const fastSchedule = fastSchedules.find(schedule => {
    const window = describeFast(schedule, nowMinute);
    return window && !window.eating && window.elapsed > nowMinute && scheduledOn(schedule, yesterday);
  }) ?? fastSchedules.find(schedule => scheduledOn(schedule, clock));
  const closesToday = scheduledOn(fastSchedule, clock);
  const windowState = describeFast(fastSchedule, nowMinute);
  const fast = windowState && !windowState.eating && windowState.elapsed > nowMinute && !scheduledOn(fastSchedule, yesterday)
    ? undefined : windowState;
  const recipes = todayOccurrences.filter((item): item is PlanOccurrence & { recipeId: string } => Boolean(item.recipeId));
  const automaticHero = hasDraft && !reviewingDraft && !selectedOccurrenceKey && !savedMealFinding && !staleToday && coverage.state === "ready";
  const done = automaticHero && recipes.length > 0 && !remainingMeals.length && !intakeRefresh &&
    recipes.every(item => daily?.mealIntakes.some(record => record.slotName === item.slotName && record.remainingQuantity === "0"));
  const tomorrow = addLocalDays(todayLocal, 1);
  const firstTomorrow = weekDraft?.occurrences.filter(item => item.date === tomorrow && item.recipeId)
    .sort((a, b) => orderMinute(undefined, a.slotName) - orderMinute(undefined, b.slotName))[0];
  const mealQueries = useQueries({
    queries: recipes.map(item => mealCoverageQuery(workspaceId, item.recipeId, BigInt(item.recipeRevision ?? 0), item.quantity ?? "1")),
  });
  const focusedCoverage = mealQueries[recipes.findIndex(item => item === occurrence)]?.data;
  const fuelMeals = recipes.map((item, i) => {
    const minute = eatMinute(item.slotName);
    const recorded = daily?.mealIntakes.find(entry => entry.slotName === item.slotName);
    const matches = !recorded || recorded.recipeId === item.recipeId && recorded.recipeRevision === BigInt(item.recipeRevision ?? 0) && Number(recorded.quantity) === Number(item.quantity);
    return {
      recipeId: item.recipeId,
      name: item.recipeName || t(strings.today.day.plannedMeal),
      time: minute === undefined ? undefined : formatMinute(minute),
      eaten: Boolean(recorded),
      nutrients: Object.fromEntries(matches ? mealQueries[i]?.data?.nutrients.map(n => [n.nutrientId, knownNumber(n.known)]) ?? [] : []),
      onOpen: () => setSelectedOccurrenceKey(occurrenceKey(item)),
    };
  });
  const mealFacts = focusedCoverage ? mealFactsOf(focusedCoverage) : undefined;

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
      setSelectedOccurrenceKey("");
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

  // The redesign times the day: the learned eating windows (Timing) and the
  // fasting schedule place each meal on a clock. Both are non-critical, so a
  // failure simply leaves the day untimed rather than blocking the screen.
  useEffect(() => {
    if (!workspaceId) return;
    let mounted = true;
    void getMealTiming(workspaceId)
      .then(({ windows }) => { if (mounted) setTimingWindows(windows); })
      .catch(() => { /* Untimed Today is still a complete Today. */ });
    return () => { mounted = false; };
  }, [workspaceId]);

  useEffect(() => {
    if (!workspaceId) return;
    let mounted = true;
    void listFastSchedules(workspaceId)
      .then(({ schedules }) => {
        if (!mounted) return;
        setFastSchedules(schedules);
      })
      .catch(() => { /* Fasting is optional. */ });
    return () => { mounted = false; };
  }, [workspaceId]);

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
    void listSupplementSchedules(workspaceId).then(async (items) => {
      const revisions = mounted && items.length ? await listCatalogRevisions(workspaceId).catch(() => []) : [];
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
      setSelectedOccurrenceKey("");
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
    const { workspaceId, date, slotName, recipeId, recipeRevision, planRevision, quantity, remainingQuantity, previous, undo, loggedAt, eatenMinute } = entry;
    await setMealIntake({
      workspaceId, expectedPlanRevision: BigInt(planRevision), date, slotName, recipeId, recipeRevision: BigInt(recipeRevision),
      quantity, remainingQuantity, ...(undo && { undo }), ...(loggedAt && { loggedAt }), ...(eatenMinute !== undefined && { eatenMinute }),
      ...(reviewed && { expectedIntake: previous ? { ...previous, recipeRevision: BigInt(previous.recipeRevision) } : {} }),
    });
    setIntakeRefresh((current) => current + 1);
    if (!undo) setNutritionScope("recorded");
  }

  // The timeline's check records a meal as eaten in one tap (the redesign's
  // "say what happened, barely"), straight from the plan without opening the
  // focused meal first.
  async function recordEatenFor(item: PlanOccurrence) {
    if (!workspaceId || !draft || !item.recipeId || !item.recipeRevision || item.recipeRevision < 1) return;
    if (intakeBusy || coverage.state !== "ready") return;
    const slotName = item.slotName ?? "meal";
    const previous = daily?.mealIntakes.find((record) => record.slotName === slotName);
    setIntakeBusy(true);
    setError(undefined);
    try {
      await setMealIntake({
        workspaceId, expectedPlanRevision: draft.currentRevision, date: item.date, slotName,
        recipeId: previous?.recipeId ?? item.recipeId, recipeRevision: previous?.recipeRevision ?? BigInt(item.recipeRevision),
        quantity: previous?.quantity ?? item.quantity ?? "1", remainingQuantity: previous?.remainingQuantity ?? "0",
        expectedIntake: previous ? { recipeId: previous.recipeId, recipeRevision: previous.recipeRevision,
          quantity: previous.quantity, remainingQuantity: previous.remainingQuantity } : {},
        ...(previous && { undo: true }),
      });
      setIntakeRefresh((current) => current + 1);
    } catch (err) {
      setError(todayError(err, previous ? strings.today.errors.undoPortion : strings.today.errors.savePortion));
    } finally {
      setIntakeBusy(false);
    }
  }

  async function savePortion(quantity: string, remainingQuantity: string, undo = false, eatenMinute?: number) {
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
      quantity: eaten, remainingQuantity: remaining, undo, loggedAt: localInstantString(), ...(eatenMinute !== undefined && { eatenMinute }),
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
    setSelectedOccurrenceKey("");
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

  const shoppingCard = <TodayShoppingCard day={todayLocal} workspaceId={tools ? workspaceId : ""} />;
  const sidebarPrep = [prepDay, ...(weekDraft?.prep?.days ?? [])].find(day => day && day.elapsedMinutes > 0 && day.meals.length);

  return (
    <section data-testid={selectors.pages.today} aria-labelledby="today-heading" className="today-page flex flex-col gap-4">
      <header className="today-page-heading rise">
        <h1 id="today-heading" ref={todayHeading} tabIndex={-1} className="d1">{formatTodayHeading(todayLocal)}</h1>
        {state === "ready" && <p className="say today-page-answer">{dayAnswer}</p>}
      </header>
      <CookingRecovery />
      {state === "loading" && <p role="status" className="rounded border border-app-border bg-app-surface p-5 text-app-muted-foreground">{t(strings.today.day.loading)}</p>}
      {state === "error" && <div className="space-y-3 rounded border border-app-danger bg-app-surface-muted p-5">
        <p role="alert" className="text-app-danger">{error}</p>
        <button type="button" className="today-secondary-action" onClick={retryDay}>{t(strings.errorBoundary.retry)}</button>
      </div>}
      {state === "ready" && error && !swapOpen && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-4 text-app-danger">{error}</p>}
      <ActualDraftReview title={t(strings.actualDrafts.portionTitle)} {...intakeDrafts} summarize={summarizePortionDraft}
        validate={validatePortionDraft} commit={confirmPortion} onAlreadyRecorded={() => setIntakeRefresh((current) => current + 1)} />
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
      {state === "ready" && (<>
        <div className="t-grid">
        {done ? (
          <section className="card hero done rise">
            <div className="hero-t">
              <div className="sec">{t(strings.today.board.allRecorded)}</div>
              <h2 className="d1 hero-name">{t(strings.today.board.dayComplete)}</h2>
              {firstTomorrow?.recipeName && <p className="mut">{t(strings.today.board.tomorrowMeal, { meal: firstTomorrow.recipeName })}</p>}
              <div className="hero-acts">
                <Link className="btn lg" to={`/week?range=day&date=${tomorrow}`}><NoochIcon name="week" />{t(strings.today.board.seeTomorrow)}</Link>
                {tools && <button type="button" className="btn lg ghost" onClick={tools.openCapture}><NoochIcon name="plus" />{t(strings.today.board.addMore)}</button>}
              </div>
            </div>
            <div className="hero-a">{firstTomorrow?.recipeId && <div className="hero-plate"><Plate seed={firstTomorrow.recipeId} name={firstTomorrow.recipeName} /></div>}</div>
          </section>
        ) : automaticHero && fast && !fast.eating && nowMinute < fast.opens && !eatenSlots.size && occurrence?.recipeName && tools ? (
          <section className="card hero fasting rise">
            <div className="hero-t">
              <div className="sec">{t(strings.today.board.fastUntil, { time: formatMinute(fast.opens) })}</div>
              <h2 className="d1 hero-name">{t(strings.today.board.fastRemaining, { time: formatDuration(fast.left) })}</h2>
              <p className="mut">{t(strings.today.board.fastProgress, { elapsed: formatDuration(fast.elapsed), total: formatDuration(fast.total), meal: occurrence.recipeName })}</p>
              <div className="hero-acts">
                <button type="button" className="btn pri lg" onClick={() => tools.openPrep(Math.min(45, fast.left))}><NoochIcon name="timer" />{t(strings.today.board.prepDuringFast)}</button>
                <button type="button" className="btn lg" onClick={() => setSelectedOccurrenceKey(occurrenceKey(occurrence))}>{t(strings.today.board.viewNext)}</button>
              </div>
            </div>
            <div className="hero-a">
              <div className="fast-clock">
                <svg viewBox="0 0 220 220" aria-hidden="true">
                  <circle cx="110" cy="110" r="102" stroke="var(--fill2)" />
                  <circle cx="110" cy="110" r="102" stroke="currentColor" pathLength="1" strokeDasharray="1" strokeDashoffset={fast.left / fast.total} />
                </svg>
                <span className="num">{clockHm(fast.elapsed)}</span>
              </div>
            </div>
          </section>
        ) : hasDraft && draft ?
        <article className="today-hero card hero rise" aria-label={t(recordedFocus ? strings.today.board.eaten : strings.today.day.nextMeal)}>
          <div className="hero-t">
            <p className="sec">
              {recordedFocus ? t(strings.today.board.eaten) : occurrence
                ? t(occurrenceMinute !== undefined ? strings.today.board.nextAt : strings.today.board.next, {
                    slot: capitalize(localizedMealSlot(occurrence.slotName) ?? ""),
                    time: occurrenceMinute !== undefined ? formatMinute(occurrenceMinute) : "",
                  })
                : t(strings.today.day.readyWhenYouAre)}
              {!recordedFocus && occurrence && occurrenceMinute !== undefined && (() => {
                const mins = occurrenceMinute - nowMinute;
                const label = mins <= 0 ? t(strings.today.board.soon)
                  : mins < 60 ? t(strings.today.board.inMinutes, { count: mins })
                    : t(strings.today.board.inTime, { time: formatDuration(mins) });
                return <span className={`chip${mins <= 30 ? " act" : ""}`} style={{ marginInlineStart: 8 }}>{label}</span>;
              })()}
            </p>
            <h2 className="d1 hero-name" ref={mealHeading} tabIndex={-1} aria-label={occurrence?.recipeName || undefined}>
              {occurrence?.recipeId && occurrence.recipeName
                ? <button type="button" aria-label={t(strings.today.day.seeRecipeMap)} onClick={() => void openRecipe()}>{occurrence.recipeName}</button>
                : occurrence?.recipeName || (occurrence ? t(strings.today.day.openSlot) : t(strings.today.day.chooseMeal))}</h2>
            {savedMealFinding
              ? <div role="status" className="mt-3 space-y-1 rounded-lg border border-app-danger bg-app-surface-muted px-3 py-2 text-sm">
                <strong className="text-app-danger">{t(savedPlanFindingStatusKey(savedMealFinding.status))}</strong>
                {savedMealFinding.reasons.length > 0 && <ul className="list-disc ps-5">
                  {savedMealFinding.reasons.map((reason, index) => <li key={`${reason.code}:${reason.rule}:${index}`}>{savedPlanReasonText(t, reason)}</li>)}
                </ul>}
              </div>
              : !isBatchSource && !occurrence?.leftoverSourceDate && <p className="mut">{occurrence?.recipeName ? ingredients?.length ? formatList(ingredients.map(item => item.name).slice(0, 6)) : occurrence.reason : occurrence ? t(strings.today.day.openSlotDescription) : t(strings.today.day.savedMealsAppear)}</p>}
            {occurrence?.leftoverSourceDate && <p>{t(strings.today.day.leftoversFrom, { date: formatTodayDate(occurrence.leftoverSourceDate), slot: localizedMealSlot(occurrence.leftoverSourceSlot) })}</p>}
            {occurrence?.householdQuantity && occurrence.householdQuantity !== occurrence.quantity && !isBatchSource && !occurrence.leftoverSourceDate && <p>{t(strings.household.prepAndPersonal, { amount: occurrence.householdQuantity, personal: occurrence.quantity })}</p>}
            {!savedMealFinding && isBatchSource && prepMeal?.batchYield && <p className="today-hero-batch">
              {batchAmounts.length > 0 ? <>
                <strong>{t(strings.today.day.batchCook, { amount: prepMeal.batchYield, unit: batchUnit(prepMeal.servingUnit, prepMeal.batchYield) })}</strong>
                {batchAmounts.map((amount, index) => <span className="today-batch-allocation" key={index}>{" · "}{amount}</span>)}
              </> : t(prepMeal.laterUses?.length === 1 ? strings.today.day.batchForOne : strings.today.day.batchForMany, {
                amount: prepMeal.batchYield, unit: batchUnit(prepMeal.servingUnit, prepMeal.batchYield),
              })}
            </p>}
            {mealFacts && (mealFacts.kcal !== undefined || mealFacts.protein !== undefined || mealFacts.carbs !== undefined || mealFacts.fat !== undefined) && (
              <div className="facts tnum" style={{ marginTop: 14 }}>
                {mealFacts.kcal !== undefined && <span className="fact">{t(strings.today.board.factKcal, { value: formatNumber(Math.round(mealFacts.kcal)) })}</span>}
                {mealFacts.protein !== undefined && <span className="fact">{t(strings.today.board.factProtein, { value: formatNumber(Math.round(mealFacts.protein)) })}</span>}
                {mealFacts.carbs !== undefined && <span className="fact">{t(strings.today.board.factCarbs, { value: formatNumber(Math.round(mealFacts.carbs)) })}</span>}
                {mealFacts.fat !== undefined && <span className="fact">{t(strings.today.board.factFat, { value: formatNumber(Math.round(mealFacts.fat)) })}</span>}
              </div>
            )}
            {elapsedMinutes > 0 && <p className="hero-note">
              <Clock3 aria-hidden="true" size={16} />
              {t(strings.today.timing, { active: activeMinutes, elapsed: elapsedMinutes })}
            </p>}
            <div className="hero-acts">
              {savedMealFinding
                ? <Link className="btn pri lg" to={`/week?${new URLSearchParams({ workspace: workspaceId, start: savedMealFinding.date, date: savedMealFinding.date, range: "day" })}`}>{t(strings.setupPlanImpact.reviewWeek)} <ArrowRight size={18} aria-hidden="true" /></Link>
                : occurrence?.recipeId && (occurrence.leftoverSourceDate
                ? <Link className="btn pri lg" to={leftoverReviewPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" }, `/today?${new URLSearchParams({ workspace: workspaceId })}`, workspaceId)}>{t(strings.today.day.reviewPrepared)} <ArrowRight size={18} aria-hidden="true" /></Link>
                : <button type="button" className="btn pri lg" onClick={() => startCookingForOccurrence()} disabled={!occurrence.recipeRevision || occurrence.recipeRevision < 1}><NoochIcon name="flame" />{t(strings.recipe.startCook)}</button>)}
              {!needsPreparedIntake && (intake || canLog) && <button type="button" className="btn lg" onClick={() => void (intake ? savePortion(intake.quantity, intake.remainingQuantity, true) : savePortion(occurrence?.quantity ?? "", "0"))} disabled={intakeBusy || hasPendingPortion || checkingPreparation || coverage.state !== "ready" && (intakeDrafts.online || Boolean(intake))}>{!intake && <NoochIcon name="check" />}{intakeBusy ? t(strings.today.intake.updating) : hasPendingPortion ? t(strings.actualDrafts.portionPending) : intake ? intakeDrafts.online ? t(strings.today.intake.undoEaten) : t(strings.actualDrafts.draftUndo) : intakeDrafts.online ? t(strings.today.intake.ateThis) : t(strings.actualDrafts.draftEaten)}</button>}
              {!savedMealFinding && occurrence?.recipeId && <button type="button" className="btn lg ghost" onClick={() => void openSwap()}>{t(strings.today.swap.button)}</button>}
              {!savedMealFinding && hasSavedPlan && !reviewingDraft && occurrence && occurrence.date === todayLocal && isFlexibleMeal(occurrence) &&
                <Link className="lnk sm today-priority-link" to={mealPrioritiesPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" })}>{t(strings.kitchenPreferences.setMealPriorities)}</Link>}
              {reviewingDraft && <button type="button" className="btn lg ghost" onClick={() => void savePlan()} disabled={action === "saving" || staleToday || Boolean(staleSwapReplacement) || requiredNutritionConflict}>{action === "saving" ? t(strings.today.day.saving) : t(strings.today.day.save)}</button>}
            </div>
            {!savedMealFinding && occurrence?.recipeId && (!occurrence.recipeRevision || occurrence.recipeRevision < 1) && <p className="text-sm text-app-warning">{t(strings.today.errors.unpinnedMeal)}</p>}
            {action === "saved" && <p role="status" className="today-success">{t(strings.today.day.saved)}</p>}
            {latestSwapUndoId && !reviewingDraft && !staleToday && <SwapUndo key={latestSwapUndoId} workspaceId={workspaceId} undoId={latestSwapUndoId}
              onUndone={refreshAfterSwapUndo}
              onReviewLatest={() => { void refreshAfterSwapUndo().catch((err: unknown) => setError(todayError(err, strings.today.errors.loadLatest))); }} />}
            {intake && <p role="status" className="today-success">{t(intake.quantity === "1" ? strings.today.intake.recordedSingle : strings.today.intake.recordedMultiple, { amount: intake.quantity })}{intake.remainingQuantity !== "0" && ` · ${t(strings.today.intake.remaining, { amount: intake.remainingQuantity })}`}{intake.recipeId !== occurrence?.recipeId && ` · ${t(strings.today.intake.previousMeal)}`}{intake.eatenMinute !== undefined && ` · ${t(strings.today.intake.eatenAtValue, { time: minuteClock(intake.eatenMinute) })}`}</p>}
            {eatenFromBatch > 0 && <p role="status" className="today-success">{t(eatenFromBatch === 1 ? strings.today.intake.recordedSingle : strings.today.intake.recordedMultiple, {
              amount: formatNumber(eatenFromBatch, { maximumFractionDigits: 12 }),
            })}</p>}
            {hasPreparedMeal && occurrence && !occurrence.leftoverSourceDate &&
              <Link className="today-text-action" to={leftoverReviewPath({ date: occurrence.date, slotName: mealSlot }, `/today?${new URLSearchParams({ workspace: workspaceId })}`, workspaceId)}>
                {t(strings.today.day.reviewPrepared)}
              </Link>}
            {!needsPreparedIntake && (intake || canLog) && <div className="today-intake-actions">

              {canLog && <details className="meal-intake-form" key={`${occurrence?.date}:${occurrence?.slotName}:${occurrence?.recipeId}:${intake?.quantity}:${intake?.remainingQuantity}`}>
                <summary>{intake ? t(strings.today.intake.correct) : t(strings.today.intake.logDifferent, { amount: occurrence?.quantity })}</summary>
                <form onSubmit={(event) => {
                  event.preventDefault();
                  const form = new FormData(event.currentTarget);
                  const quantity = form.get("quantity");
                  const remaining = form.get("remaining");
                  const eatenAt = form.get("eatenAt");
                  void savePortion(typeof quantity === "string" ? quantity : "", typeof remaining === "string" ? remaining : "", false,
                    typeof eatenAt === "string" ? clockMinute(eatenAt) : undefined);
                }}>
                  <label>{t(strings.today.intake.eatenPortions)}<input name="quantity" type="number" min="0.001" step="any" required defaultValue={intake?.quantity ?? occurrence?.quantity} /></label>
                  <label>{t(strings.today.intake.stillPlanned)}<input name="remaining" type="number" min="0" step="any" required defaultValue={intake?.remainingQuantity ?? "0"} /></label>
                  <label>{t(strings.today.intake.eatenAt)}<input name="eatenAt" type="time" defaultValue={intake?.eatenMinute !== undefined ? minuteClock(intake.eatenMinute) : ""} /></label>
                  <button type="submit" className="today-secondary-action" disabled={intakeBusy || hasPendingPortion || checkingPreparation || intakeDrafts.online && coverage.state !== "ready"}>{intakeDrafts.online ? t(strings.today.intake.save) : t(strings.actualDrafts.savePortion)}</button>
                </form>
              </details>}
            </div>}
          </div>
          <MealMediaFrame workspaceId={workspaceId} className="hero-a" fallbackContent={<><div className="hero-mat" /><div className="hero-plate"><Plate state={recordedFocus ? "eaten" : occurrenceMinute !== undefined && elapsedMinutes > 0 && occurrenceMinute - nowMinute <= elapsedMinutes ? "cooking" : "full"} seed={occurrence?.recipeId || occurrence?.recipeName || "meal"} name={occurrence?.recipeName} ingredients={ingredients} /></div></>} preferScene recipeId={occurrence?.recipeId} recipeRevision={occurrence?.recipeRevision} label={occurrence?.recipeName ?? t(strings.today.day.plannedMeal)} fallbackText={t(strings.recipe.noPhoto)} priority />
        </article> : <section className="today-empty-state card hero empty-hero rise">
        <div className="hero-t">
          <div className="sec">{t(strings.today.day.emptyKicker)}</div>
          <h2 className="d1 hero-name">{t(strings.today.day.emptyTitle)}</h2>
          <p className="mut nooch-empty-note">{t(strings.today.day.emptyDescription)}</p>
          <div className="row wrap hero-acts">
            <button type="button" className="btn pri lg" onClick={() => void navigate(`/week?start=${todayLocal}&range=all`, { state: { fillWeek: workspaceId } })}><NoochIcon name="spark" size={20} />{t(strings.today.day.planWeek)}</button>
            <Link className="btn lg" to="/setup"><NoochIcon name="sliders" size={20} />{t(strings.today.day.setupFirst)}</Link>
          </div>
        </div>
        <div className="hero-a"><div className="hero-mat" /><div className="hero-plate" style={{ opacity: 0.9 }}><Plate seed="tofubowl" art={{
          vessel: "bowl", ceramic: "cream", base: "brownrice",
          items: [["tofu", 8], ["broccoli", 6], ["carrot", 6], ["scallion", 8], ["sesame", 0], ["soy", 0]],
        }} /></div></div>
      </section>}
        <FuelCard workspaceId={workspaceId} day={daily} meals={fuelMeals} onMovement={tools?.openMovement} className="today-fuel" />
        </div>
        <div className="t-grid two">
          <TodayTimeline now={nowMinute} workspaceId={workspaceId} date={todayLocal} day={daily} coverageState={coverage.state}
            meals={todayOccurrences.map(item => {
              const minute = eatMinute(item.slotName);
              return { item, ingredients: item === occurrence ? ingredients : undefined, minute, sortMinute: orderMinute(minute, item.slotName),
                tasks: draft?.prep?.days.find(day => day.date === todayLocal)?.tasks?.filter(task => task.slotName === item.slotName),
                label: capitalize(localizedMealSlot(item.slotName ?? "meal") ?? "") };
            })}
            supplements={dueSupplements.map(schedule => ({
              id: schedule.id, times: schedule.localTimes,
              name: scheduledSupplementNutrients(schedule, catalog)[0]?.productName ?? schedule.productRevisionId,
            }))}
            fast={closesToday ? fast : undefined} busy={intakeBusy || reviewingDraft} openCapture={tools?.openCapture}
            openMeal={item => void openRecipe(item)} toggle={item => void recordEatenFor(item)} />
          <div className="col today-side">
            {fast && (
              <section className="card pad rise today-fast">
                <div className="row" style={{ gap: 14 }}>
                  <span style={{ position: "relative", display: "grid", placeItems: "center", flex: "none" }}>
                    <svg width={72} height={72} viewBox="0 0 72 72" style={{ transform: "rotate(-90deg)" }} aria-hidden="true">
                      <circle cx="36" cy="36" r="32" fill="none" stroke="var(--fill2)" strokeWidth="7" />
                      <circle cx="36" cy="36" r="32" fill="none" stroke={fast.eating ? "var(--ok)" : "var(--ink)"} strokeWidth="7" strokeLinecap="round" strokeDasharray={(2 * Math.PI * 32).toFixed(1)} strokeDashoffset={((2 * Math.PI * 32) * (1 - Math.min(1, fast.elapsed / fast.total))).toFixed(1)} />
                    </svg>
                    <span className="num" style={{ position: "absolute", fontSize: 17 }}>{clockHm(fast.eating ? fast.left : fast.elapsed)}</span>
                  </span>
                  <div className="grow col" style={{ gap: 2 }}>
                    <span className="h">{fast.eating ? t(strings.today.board.fastOpen) : t(strings.today.board.fasting)}</span>
                    <span className="sm mut">{fast.eating
                      ? t(strings.today.board.fastOpenHelp, { time: formatMinute(fast.closes), hours: Math.round((1440 - fast.total) / 60), open: formatMinute(fast.opens) })
                      : t(strings.today.board.fastHelp, { elapsed: formatDuration(fast.elapsed), open: formatMinute(fast.opens) })}</span>
                  </div>
                  <Link className="ib" to="/nutrition#nutrition-fasting" aria-label={t(strings.today.board.fastSettings)}><NoochIcon name="sliders" size={19} /></Link>
                </div>
                <EatingStrip opens={fast.opens} closes={fast.closes} now={nowMinute} format={formatMinute}
                  meals={todayOccurrences.filter(item => item.recipeId).map(item => ({
                    name: item.recipeName, eaten: eatenSlots.has(item.slotName ?? "meal"),
                    minute: daily?.mealIntakes.find(entry => entry.slotName === item.slotName)?.eatenMinute ?? eatMinute(item.slotName),
                  }))} />
              </section>
            )}
            {tools && (
              <section className="card pad rise timecard">
                <div className="row" style={{ gap: 12, alignItems: "flex-start" }}>
                  <span className="glyph act" aria-hidden="true"><NoochIcon name="timer" size={22} /></span>
                  <div className="grow col" style={{ gap: 2 }}>
                    <span className="h">{t(strings.today.board.gotTime)}</span>
                    <span className="sm mut">{sidebarPrep
                      ? sidebarPrep.meals.length === 1
                        ? t(strings.today.board.prepMealTime, { meal: sidebarPrep.meals[0]?.recipeName, elapsed: formatDuration(sidebarPrep.elapsedMinutes) })
                        : t(strings.today.board.prepHelp, { elapsed: formatDuration(sidebarPrep.elapsedMinutes), count: sidebarPrep.meals.length })
                      : t(strings.today.board.prepPrompt)}</span>
                  </div>
                </div>
                <div className="row wrap" style={{ gap: 6, marginTop: 12 }}>
                  <button type="button" className="chip" onClick={() => tools.openPrep(20)}>{t(strings.today.board.prep20)}</button>
                  <button type="button" className="chip" onClick={() => tools.openPrep(45)}>{t(strings.today.board.prep45)}</button>
                  <button type="button" className="chip" onClick={() => tools.openPrep(75)}>{t(strings.today.board.prep75)}</button>
                </div>
              </section>
            )}
            {shoppingCard}
          </div>
        </div>
        </>)}
      {swapFeedback && <SwapFeedback key={`${occurrenceKey(swapFeedback)}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {reviewingDraft && (draft?.nutritionFit || draft?.evaluation?.evidenceGaps?.length) && (
        <details className="today-plan-review">
          <summary className="btn sm ghost">{t(strings.today.board.reviewPlan)}</summary>
          {draft.nutritionFit && <PlanNutritionReview days={draft.nutritionFit} />}
          {draft.evaluation?.evidenceGaps?.map((gap) => <p key={gap} className="text-sm text-app-muted">{gap}</p>)}
        </details>
      )}
      {state === "ready" && (
        <TodayWeekStrip workspaceId={workspaceId} state={weekReadState} draft={weekDraft}
          dates={Array.from({ length: 7 }, (_, index) => addLocalDays(todayLocal, index))}
          refresh={intakeRefresh} eatenSlots={eatenSlots} onRetry={reloadWeek} />
      )}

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
      {swapOpen && <>
      <div className="today-swap-backdrop" aria-hidden="true" />
      <div ref={swapSheet} role="dialog" aria-labelledby="today-swap-heading" aria-modal="true" className="today-swap-sheet">
        <header className="today-swap-header"><h2 id="today-swap-heading">{t(strings.today.swap.heading)}</h2>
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
/** The redesign's Today title: the weekday, month and day the person lives in. */
function formatTodayHeading(date: string) {
  return formatDate(new Date(`${date}T12:00:00`), { weekday: "long", month: "long", day: "numeric" });
}
function formatWeekday(date: string, weekday: "short" | "long" = "short") {
  return formatDate(new Date(`${date}T12:00:00Z`), { weekday, timeZone: "UTC" });
}
/** A coverage value may be the literal "unknown"; only real numbers become ones. */
function knownNumber(value: string | undefined): number | undefined {
  if (!value || value === "unknown") return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

/** The learned eating time for one slot on this day group, if Timing has one. */
function eatMinuteFor(windows: readonly TimingWindow[], slot: string, dayGroup: string): number | undefined {
  const candidates = windows.filter((window) => window.activity === "eat" && window.slotName === slot);
  if (candidates.length === 0) return undefined;
  const chosen = candidates.find((window) => window.dayGroup === dayGroup) ?? candidates[0];
  return chosen ? chosen.startMinute : undefined;
}

/** "1:30 pm" for a local minute after midnight, locale-aware. */
function formatMinute(minute: number): string {
  return formatDate(new Date(2020, 0, 1, Math.floor(minute / 60) % 24, minute % 60), { hour: "numeric", minute: "2-digit" });
}

function capitalize(value: string): string {
  return value ? value.charAt(0).toLocaleUpperCase() + value.slice(1) : value;
}

/** "1 h 10" or "45 min" for a duration. */
function formatDuration(minutes: number): string {
  const total = Math.max(0, Math.round(minutes));
  const hours = Math.floor(total / 60);
  const rest = total % 60;
  if (hours <= 0) return `${rest} min`;
  return rest ? `${hours} h ${rest}` : `${hours} h`;
}

/** "6:20" — hours and minutes of elapsed time, as the fast ring reads it. */
function clockHm(minutes: number): string {
  const total = Math.max(0, Math.round(minutes));
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, "0")}`;
}

const DEFAULT_SLOT_MINUTE: Record<string, number> = { breakfast: 480, lunch: 720, snack: 900, dinner: 1080 };
/** Sort key: the learned eat time when known, otherwise the usual slot order. */
function orderMinute(eat: number | undefined, slot?: string): number {
  return eat ?? DEFAULT_SLOT_MINUTE[(slot ?? "meal").toLowerCase()] ?? 900;
}

export type FastState = { eating: boolean; elapsed: number; total: number; left: number; opens: number; closes: number };

/**
 * The live fast window derived from the saved schedule. `durationMinutes` is the
 * fasting length, so the eating window is the rest of the day and it opens when
 * the fast ends.
 */
function scheduledOn(schedule: FastSchedule | undefined, at: Date) {
  const date = localDateString(at);
  return schedule?.active && schedule.startDate <= date && (!schedule.endDate || schedule.endDate >= date) &&
    (schedule.weekdays.length ? schedule.weekdays.includes(at.getDay()) : schedule.startDate === date);
}

function describeFast(schedule: FastSchedule | undefined, now: number): FastState | undefined {
  if (!schedule?.active) return undefined;
  const fastStart = clockMinute(schedule.startTime);
  if (fastStart === undefined || schedule.durationMinutes <= 0 || schedule.durationMinutes >= 1440) return undefined;
  const fastEnd = (fastStart + schedule.durationMinutes) % 1440;
  const eatingWindow = 1440 - schedule.durationMinutes;
  const inEating = fastEnd <= fastStart
    ? now >= fastEnd && now < fastStart
    : now >= fastEnd || now < fastStart;
  if (inEating) {
    const elapsed = (now - fastEnd + 1440) % 1440;
    return { eating: true, elapsed, total: eatingWindow, left: eatingWindow - elapsed, opens: fastEnd, closes: fastStart };
  }
  const elapsed = (now - fastStart + 1440) % 1440;
  return { eating: false, elapsed, total: schedule.durationMinutes, left: schedule.durationMinutes - elapsed, opens: fastEnd, closes: fastStart };
}

/** The four headline figures for one meal, in the unit the fuel card uses. */
function mealFactsOf(slice: CoverageSlice): { kcal?: number; protein?: number; carbs?: number; fat?: number } {
  const value = (id: string) => knownNumber(slice.nutrients.find((nutrient) => nutrient.nutrientId === id)?.known);
  return { kcal: value("energy_kcal"), protein: value("protein"), carbs: value("carbohydrate"), fat: value("fat") };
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
