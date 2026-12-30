import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button } from "@vrooli/react-component-library/Button/2";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { NoochIcon } from "../../nooch/icons";
import { useQueryClient } from "@tanstack/react-query";
import { dismissWeeklyDraft, weeklyDraftQueryKey, type WeeklyDraftProposal } from "../../api/weeklyDrafts";
import { mealPlanQueryKey } from "../../api/queryKeys";
import { useLiveBusy } from "../../lib/useLiveBusy";
import { useLiveRefresh } from "../../lib/useLiveRefresh";
import { WeekDayEnergy } from "./WeekDayEnergy";
import { WeekPlanTools } from "./WeekPlanTools";
import { SavedWeekNutrition } from "./SavedWeekNutrition";
import { WeeklyDraftControls } from "./WeeklyDraftControls";
import { SwapUndo } from "./SwapUndo";
import { getCurrentLocale, getLocaleConfig, i18n, useTranslation } from "../../i18n";
import { formatList, formatNumber } from "../../i18n/format";
import { Trans } from "react-i18next";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { applyPlan, exploreRecipes, getPlan, previewSwap, type CheckoutBudget, type CheckoutBudgetReview, type DependentSwapChoice, type PlanDayNutritionFit, type PlanDraft, type PlanOccurrence, type PrepMeal, type PrepSlot, type PrepWorkload, type SavedMealEligibility, type SwapShoppingChange } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { SwapFeedback } from "../preferences/MealFeedback";
import { generateWeek } from "./generateWeek";
import { listRecipes } from "../../api/recipes";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { ensureWorkspace } from "../../api/workspace";
import { exportWeeklyPDF } from "../../api/portability";
import { useDialogFocusTrap } from "../../lib/useDialogFocusTrap";
import { localDateString } from "../../lib/dates";
import { nutritionEventURL, useMealCalendarTarget } from "../calendar/mealCalendar";
import { plannedRecipePath } from "../../lib/prepLinks";
import { isFlexibleMeal, mealPrioritiesPath } from "../../lib/priorityScope";
import { savedPlanFindingStatusKey, savedPlanReasonText } from "../onboarding/savedPlanLabels";
import { scheduledSupplementNutrients } from "../../lib/supplementNutrition";
import { selectors } from "../../consts/selectors";
import { CoverageNutrientRow, CoverageTable, NutritionScopeTabs } from "../nutrition/CoverageTable";
import { leadingKnownNutrient } from "../nutrition/coverageLead";
import { scopeDescriptions } from "../nutrition/nutrients";
import { PlanNutritionReview } from "../nutrition/PlanNutritionReview";
import { useCoverage } from "../nutrition/useCoverage";
import { listSupplementSchedules, scheduleAppliesOnLocalDate, type SupplementSchedule } from "../../api/supplement";
import { ArrowDownRight, CheckCircle2, ChevronDown, ChevronLeft, ChevronRight, CookingPot, Info, ShoppingBasket, RotateCw, SlidersHorizontal } from "lucide-react";
import { MealMediaFrame } from "../media/mealMedia";
import { WeekPrep } from "./WeekPrep";
import { WeekCheckoutBudget, WeekCheckoutBudgetReview } from "./WeekCheckoutBudget";
import { WeekNutritionDay } from "./WeekNutritionDay";
import { SwapReview } from "./SwapReview";
import { MealMoveDialog } from "./MealMoveDialog";
import { WeekMealPicker } from "./WeekMealPicker";
import { PreparedShortfall } from "./PreparedShortfall";
import "./weekPhoneMeals.css";
import "./weekAllocations.css";
import "./weekEvidence.css";
import "./weekWorkspace.css";
import { sameMealSlot, weekBatchAllocations, weekDayPath, weekMealId, type WeekBatchAllocation } from "./weekAllocations";
import {
  describeWeekChanges, evidenceGap, fitReasonMessage, formatDay, formatDateHeading, formatLongDate, formatShortDate, formatWeekday,
  mealSlotLabel, operationError, reviewDate, shoppingFacts, slotOrder, supplementContribution, unresolvedMessage, userControlledSlotLabel, type WeekChange,
} from "./weekCopy";

const copy = strings.week;

type ScheduledDraft = Omit<PlanDraft, "currentRevision" | "occurrences" | "unresolved" | "inputReferences"> & {
  occurrences?: PlanOccurrence[] | null;
  unresolved?: PlanDraft["unresolved"] | null;
  inputReferences?: string[] | null;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isString(value: unknown): value is string { return typeof value === "string"; }
function isNumber(value: unknown): value is number { return typeof value === "number" && Number.isFinite(value); }
function isBoolean(value: unknown): value is boolean { return typeof value === "boolean"; }
function isStringArray(value: unknown): value is string[] { return Array.isArray(value) && value.every(isString); }

function isOptionalFields(record: Record<string, unknown>, fields: Record<string, (value: unknown) => boolean>) {
  return Object.entries(fields).every(([key, accepts]) => record[key] === undefined || accepts(record[key]));
}

function isPlanOccurrence(value: unknown): value is PlanOccurrence {
  return isRecord(value) && isString(value.date) && isString(value.recipeId) && isString(value.recipeName)
    && isString(value.reason) && isBoolean(value.locked) && isOptionalFields(value, {
      slotName: isString, mode: isString, quantity: isString, householdQuantity: isString, recipeRevision: isNumber,
      leftoverSourceDate: isString, leftoverSourceSlot: isString, userSelected: isBoolean,
    });
}

function isUnresolved(value: unknown): value is PlanDraft["unresolved"][number] {
  return isRecord(value) && isString(value.date) && isString(value.code) && isString(value.message)
    && isOptionalFields(value, { slotName: isString, candidateIds: isStringArray, quantity: isString, householdQuantity: isString });
}

function isPrepSlot(value: unknown): value is PrepSlot {
  return isRecord(value) && isString(value.date) && isString(value.slotName);
}

function isPrepWorkload(value: unknown): value is PrepWorkload {
  return isRecord(value) && isNumber(value.activeMinutes) && isNumber(value.elapsedMinutes) && isNumber(value.separateActiveMinutes)
    && isNumber(value.savingsMinutes) && isNumber(value.unknownMeals) && Array.isArray(value.days) && value.days.every((day) =>
      isRecord(day) && isString(day.date) && isNumber(day.activeMinutes) && isNumber(day.elapsedMinutes)
      && isNumber(day.separateActiveMinutes) && Array.isArray(day.meals) && day.meals.every((meal) =>
        isRecord(meal) && isString(meal.slotName) && isString(meal.recipeName) && isString(meal.recipeId) && isNumber(meal.revision)
        && isOptionalFields(meal, { portions: isString, householdPortions: isString, batchYield: isString, servingUnit: isString,
          methodId: isString, methodName: isString, preparationMode: isString, leftoverFrom: isPrepSlot,
          laterUses: (items) => Array.isArray(items) && items.every(isPrepSlot), reuseOptions: (items) => Array.isArray(items) && items.every(isPrepSlot), unknown: isString }))
      && isOptionalFields(day, { tasks: (tasks) => Array.isArray(tasks) && tasks.every((task) => isRecord(task) && isString(task.slotName)
        && isString(task.label) && isNumber(task.startMinute) && isNumber(task.activeMinutes) && isNumber(task.passiveMinutes)) }));
}

function isNutritionFit(value: unknown): value is PlanDayNutritionFit[] {
  return Array.isArray(value) && value.every((day) => isRecord(day) && isString(day.date)
    && ["within_bounds", "outside_bounds", "incomplete", "required_conflict", "historical"].includes(String(day.status))
    && isBoolean(day.searchLimited) && Array.isArray(day.targets) && day.targets.every((target) => isRecord(target)
      && isString(target.nutrientId) && isString(target.unit) && isString(target.known) && isBoolean(target.complete)
      && isStringArray(target.unresolved) && isString(target.lower) && isString(target.upper) && isString(target.status)
      && isString(target.reason) && isString(target.provenance) && isString(target.enforcement))
    && isOptionalFields(day, { search: (search) => isRecord(search) && ["timed_out", "bounded", "infeasible"].includes(String(search.outcome))
      && isNumber(search.choiceLimit) && isNumber(search.beamWidth) && isNumber(search.seconds) }));
}

function isCheckoutBudgetReview(value: unknown): value is CheckoutBudgetReview {
  return isRecord(value) && isString(value.amount) && isString(value.currency) && isString(value.fromDate) && isString(value.toDate)
    && ["within_budget", "over_budget", "incomplete"].includes(String(value.status))
    && isOptionalFields(value, { knownAmount: isString, unknownItems: isStringArray, unknownSlots: isNumber });
}

function isScheduledDraft(value: unknown): value is ScheduledDraft {
  return isRecord(value) && (value.occurrences === undefined || value.occurrences === null
    || (Array.isArray(value.occurrences) && value.occurrences.every(isPlanOccurrence)))
    && (value.unresolved === undefined || value.unresolved === null || (Array.isArray(value.unresolved) && value.unresolved.every(isUnresolved)))
    && (value.inputReferences === undefined || value.inputReferences === null || isStringArray(value.inputReferences))
    && isString(value.runId) && isNumber(value.seed) && isOptionalFields(value, {
      prep: isPrepWorkload, nutritionFit: isNutritionFit,
      evaluation: (evaluation) => isRecord(evaluation) && isBoolean(evaluation.complete)
        && isOptionalFields(evaluation, { evidenceGaps: isStringArray }),
      checkoutBudget: isCheckoutBudgetReview,
    });
}

function datesFrom(start: Date): string[] { return Array.from({ length: 7 }, (_, index) => { const date = new Date(start); date.setDate(start.getDate() + index); return localDateString(date); }); }
function agendaFromSearch(value: string | null, compact: boolean): "all" | "day" {
  if (value === "day") return "day";
  if (value === "all") return "all";
  return compact ? "day" : "all";
}
function exploreSlotPath(date: string, slot: string, revision: bigint, expectedRecipeId: string, workspaceId?: string) {
  const params = new URLSearchParams({ date, slot, basePlanRevision: revision.toString(), expectedRecipeId });
  if (expectedRecipeId) params.set("replace", "occurrence");
  if (workspaceId) params.set("workspace", workspaceId);
  return `/meals/explore?${params.toString()}`;
}
function groceriesPath(workspaceId: string, fromDate: string, toDate: string) {
  const params = new URLSearchParams({ fromDate, toDate });
  if (workspaceId) params.set("workspace", workspaceId);
  return `/groceries?${params.toString()}`;
}

export function WeekPage() {
  const { t } = useTranslation();
  const rtl = getLocaleConfig(getCurrentLocale()).dir === "rtl";
  const Previous = rtl ? ChevronRight : ChevronLeft;
  const Next = rtl ? ChevronLeft : ChevronRight;
  const cache = useQueryClient();
  const mealCalendar = useMealCalendarTarget(true);
  const mealCalendarURL = mealCalendar.isSuccess ? mealCalendar.data : undefined;
  const location = useLocation();
  const { hash } = location;
  const navigation: unknown = location.state;
  const pendingScheduledDraft = useRef<WeeklyDraftProposal>();
  const [scheduledPeriod, setScheduledPeriod] = useState("");
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedView = searchParams.get("view");
  const requestedAgenda = searchParams.get("range");
  const initialView = requestedView === "nutrition" || requestedView === "time-cost" ? requestedView : "meals";
  const initialAgenda = agendaFromSearch(requestedAgenda, typeof window !== "undefined" && window.innerWidth < 1100);
  const requestedNutritionScope = searchParams.get("scope");
  const initialNutritionScope = requestedNutritionScope === "recorded" || requestedNutritionScope === "expected" ? requestedNutritionScope : "planned";
  const requestedStart = searchParams.get("start");
  const fillWeek = useRef(isRecord(navigation) && navigation.fillWeek
    ? { workspace: navigation.fillWeek, start: requestedStart } : undefined);
  useEffect(() => {
    if (isRecord(navigation) && navigation.fillWeek) {
      setSearchParams(current => current, { replace: true, state: null });
    }
  }, [navigation, setSearchParams]);
  const start = useMemo(() => {
    const requested = requestedStart;
    if (requested && /^\d{4}-\d{2}-\d{2}$/.test(requested)) {
      const date = new Date(requested + "T00:00:00");
      if (!Number.isNaN(date.getTime())) return date;
    }
    const date = new Date();
    date.setHours(0, 0, 0, 0);
    return date;
  }, [requestedStart]);
  const [workspaceId, setWorkspaceId] = useState("");
  const [draft, setDraft] = useState<PlanDraft>();
  const [savedDraft, setSavedDraft] = useState<PlanDraft>();
  const [latestSwapUndoId, setLatestSwapUndoId] = useState<string>();
  const weekHeading = useRef<HTMLDivElement>(null);
  const [hasPlan, setHasPlan] = useState(false);
  const [savedMealEligibility, setSavedMealEligibility] = useState<SavedMealEligibility>();
  const [recipes, setRecipes] = useState<{ id: string; name: string }[]>([]);
  const [swapMatches, setSwapMatches] = useState<Awaited<ReturnType<typeof exploreRecipes>>>();
  const [supplements, setSupplements] = useState<SupplementSchedule[]>([]);
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [view, setView] = useState<"meals" | "nutrition" | "time-cost">(initialView);
  const [nutritionScope, setNutritionScope] = useState<"planned" | "recorded" | "expected">(initialNutritionScope);
  const [agenda, setAgenda] = useState<"all" | "day">(initialAgenda);
  const [selectedDate, setSelectedDate] = useState(searchParams.get("date") ?? "");
  const [reload, setReload] = useState(0);
  const [load, setLoad] = useState<{ dates: string[]; reload: number; status: "ready" | "error" }>();
  const [error, setError] = useState("");
  const [mealMove, setMealMove] = useState<{ source: PrepSlot; destination?: PrepSlot }>();
  const [mealMoveSaved, setMealMoveSaved] = useState(false);
  const closeMealMove = useCallback(() => setMealMove(undefined), []);
  const [swapDate, setSwapDate] = useState("");
  const [swapSlotName, setSwapSlotName] = useState("");
  const [unlockSelected, setUnlockSelected] = useState(false);
  const [replacementId, setReplacementId] = useState("");
  const [previewingSwap, setPreviewingSwap] = useState(false);
  const applyingSwap = useRef(false);
  const [savingSwap, setSavingSwap] = useState(false);
  const swapHeading = useRef<HTMLHeadingElement>(null);
  const swapPicker = useRef<HTMLSelectElement>(null);
  const swapRequest = useRef(0);
  const [swapFeedback, setSwapFeedback] = useState<PreferenceMeal>();
  const [swapPreview, setSwapPreview] = useState<Awaited<ReturnType<typeof previewSwap>>>();
  const [dependentChoices, setDependentChoices] = useState<DependentSwapChoice[]>([]);
  const [retryDependentChoices, setRetryDependentChoices] = useState<DependentSwapChoice[]>();
  const [exporting, setExporting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [generating, setGenerating] = useState(false);
  const [budgetDraft, setBudgetDraft] = useState<PlanDraft>();
  const [prepNeedsRefresh, setPrepNeedsRefresh] = useState(false);
  const [staleConflict, setStaleConflict] = useState(false);
  const [refreshingConflict, setRefreshingConflict] = useState(false);
  const [staleSwapError, setStaleSwapError] = useState("");
  const staleSwapAlertRef = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (!staleSwapError) return;
    const alert = staleSwapAlertRef.current;
    alert?.focus();
  }, [staleSwapError]);
  const [remoteDraft, setRemoteDraft] = useState<PlanDraft>();
  const [remoteHasPlan, setRemoteHasPlan] = useState(false);
  const [remoteMealEligibility, setRemoteMealEligibility] = useState<SavedMealEligibility>();
  const [mergeCandidate, setMergeCandidate] = useState<PlanDraft>();
  const [mergeConflicts, setMergeConflicts] = useState<string[]>([]);
  const [staleSwapIntent, setStaleSwapIntent] = useState<{ date: string; slotName: string; replacementRecipeId: string; unlockSelected?: boolean; dependentChoices: DependentSwapChoice[]; shoppingChanges: Awaited<ReturnType<typeof previewSwap>>["preview"]["shoppingChanges"] }>();
  const staleTitle = useRef<HTMLHeadingElement>(null);
  const latestChangesTitle = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (staleConflict && staleSwapIntent && !staleSwapError) (remoteDraft ? latestChangesTitle : staleTitle).current?.focus();
  }, [staleConflict, staleSwapIntent, staleSwapError, remoteDraft]);
  const currentSwapMeal = savedDraft?.occurrences.find((meal) => meal.date === swapDate && (meal.slotName ?? "meal") === swapSlotName);
  const suggestedSwaps = (swapMatches?.candidates ?? []).filter((recipe) => recipe.recipeId !== currentSwapMeal?.recipeId);
  const otherSwaps = unlockSelected ? [] : recipes.filter((recipe) => recipe.id !== currentSwapMeal?.recipeId && !suggestedSwaps.some((suggestion) => suggestion.recipeId === recipe.id));
  const selectedSwapReason = suggestedSwaps.find((recipe) => recipe.recipeId === replacementId)?.fitReasons.find((reason) => reason.code.startsWith("meal_slot"))
    ?? swapMatches?.blockingReasons.find((reason) => reason.code === "meal_slot_mismatch" && reason.reference === "recipe.meal_slots." + replacementId);
  const appliedTitle = useRef<HTMLHeadingElement>(null);
  const [appliedReview, setAppliedReview] = useState<{ changes: WeekChange[]; locked?: PlanOccurrence[]; shoppingChanges?: SwapShoppingChange[] }>();
  const [compact, setCompact] = useState(() => typeof window !== "undefined" && window.innerWidth < 1100);
  const [phone, setPhone] = useState(() => typeof window !== "undefined" && window.innerWidth < 640);
  const phoneMeals = phone && view === "meals";
  const boardMeals = !compact && view === "meals";
  const desktopWeek = !compact;
  const swapImpact = swapPreview?.preview;
  const reviewingSwap = Boolean(swapPreview);
  const swapNeedsImpactReview = Boolean(swapImpact && (
    swapPreview.affectedDates.length > 1
    || swapImpact.shoppingChanges.length
    || swapImpact.nutritionChanges?.length
    || swapImpact.relatedOccurrences.length
    || swapImpact.leftoverChanges?.length
    || swapImpact.prepChanges?.length
    || swapImpact.preparedBatchImpacts.length
  ));
  const closeSwap = useCallback(() => {
    if (applyingSwap.current) return;
    swapRequest.current++;
    setSwapDate("");
    setSwapSlotName("");
    setUnlockSelected(false);
    setSwapPreview(undefined);
    setDependentChoices([]);
    setRetryDependentChoices(undefined);
    setPreviewingSwap(false);
  }, []);
  useDialogFocusTrap(Boolean(swapDate), closeSwap, "[role=\"dialog\"]");
  useEffect(() => {
    if (reviewingSwap) swapHeading.current?.focus();
    else if (swapDate) swapPicker.current?.focus();
  }, [reviewingSwap, swapDate]);
  useEffect(() => {
    if (appliedReview?.changes.length) appliedTitle.current?.focus();
  }, [appliedReview]);
  const dates = useMemo(() => datesFrom(start), [start]);
  const state = load?.dates === dates && load.reload === reload ? load.status : "loading";
  const activeDate = dates.includes(selectedDate) ? selectedDate : (dates[0] ?? "");
  const visibleDates = agenda === "all" ? dates : dates.filter((date) => date === activeDate);
  const coverage = useCoverage(workspaceId, dates[0] ?? "", dates[6] ?? "", draft, 0, state === "ready");
  const selectedCoverage = coverage.state === "ready" ? coverage.days.find((day) => day.date === activeDate) : undefined;
  const selectedScope = selectedCoverage?.[nutritionScope];
  const nutritionGlance = phone && selectedScope ? leadingKnownNutrient(selectedScope) : undefined;

  function changeWeek(direction: number) {
    setSwapFeedback(undefined);
    setAppliedReview(undefined);
    const next = new Date(start.getFullYear(), start.getMonth(), start.getDate() + direction * 7);
    setSearchParams((current) => {
      const updated = new URLSearchParams(current);
      updated.set("start", localDateString(next));
      updated.delete("date");
      return updated;
    });
  }

  function updateView(next: "meals" | "nutrition" | "time-cost") {
    setView(next);
    setSearchParams((current) => { const updated = new URLSearchParams(current); updated.set("view", next); return updated; });
  }

  function updateAgenda(next: "all" | "day") {
    setAgenda(next);
    setSearchParams((current) => { const updated = new URLSearchParams(current); updated.set("range", next); return updated; });
  }

  function updateSelectedDate(next: string) {
    setSelectedDate(next);
    setSearchParams((current) => { const updated = new URLSearchParams(current); updated.set("date", next); return updated; });
  }

  function updateNutritionScope(next: "planned" | "recorded" | "expected") {
    setNutritionScope(next);
    setSearchParams((current) => { const updated = new URLSearchParams(current); updated.set("scope", next); return updated; });
  }

  useEffect(() => {
    const nextView = searchParams.get("view");
    const nextAgenda = searchParams.get("range");
    setView(nextView === "nutrition" || nextView === "time-cost" ? nextView : "meals");
    setAgenda(agendaFromSearch(nextAgenda, compact));
    const nextScope = searchParams.get("scope");
    setNutritionScope(nextScope === "recorded" || nextScope === "expected" ? nextScope : "planned");
    const requestedDate = searchParams.get("date");
    if (requestedDate) setSelectedDate(requestedDate);
  }, [searchParams, compact]);

  useEffect(() => {
    const resize = () => {
      setCompact(window.innerWidth < 1100);
      setPhone(window.innerWidth < 640);
    };
    window.addEventListener("resize", resize);
    return () => window.removeEventListener("resize", resize);
  }, []);

  const loadScheduledDraft = useCallback((proposal: WeeklyDraftProposal, currentRevision: bigint) => {
    if (proposal.baseRevision !== currentRevision) {
      setError(i18n.t(copy.scheduleStale));
      return;
    }
    try {
      const proposed: unknown = JSON.parse(proposal.draftJson);
      if (!isScheduledDraft(proposed)) throw new Error("The scheduled plan draft is invalid.");
      setDraft({
        ...proposed,
        occurrences: proposed.occurrences ?? [],
        unresolved: proposed.unresolved ?? [],
        inputReferences: proposed.inputReferences ?? [],
        currentRevision,
      });
      setScheduledPeriod(proposal.period);
      setAppliedReview(undefined);
      setError("");
    } catch {
      setError(i18n.t(copy.scheduleOpenFailed));
    }
  }, []);

  useEffect(() => {
    let mounted = true;
    setError("");
    setScheduledPeriod("");
    void ensureWorkspace().then(async (workspace) => {
      const [saved, available, schedules] = await Promise.all([getPlan({ workspaceId: workspace.id, fromDate: dates[0] ?? "", toDate: dates[6] ?? "" }), listRecipes(workspace.id), listSupplementSchedules(workspace.id)]);
      const catalogRevisions = mounted && schedules.length ? await listCatalogRevisions(workspace.id).catch(() => []) : [];
      let proposal: PlanDraft | undefined;
      let generationError = "";
      if (mounted && fillWeek.current?.workspace === workspace.id && fillWeek.current.start === dates[0]) {
        fillWeek.current = undefined;
        try {
          proposal = await generateWeek(workspace.id, dates, saved.draft, saved.draft.checkoutBudget, "fill");
        } catch (err) {
          generationError = isStalePlanConflict(err) ? i18n.t(copy.changedWhileReviewing) : operationError(err, copy.draftFailed);
        }
      }
      if (mounted) {
        cache.setQueryData(mealPlanQueryKey(workspace.id, dates[0] ?? "", dates[6] ?? ""), saved);
        setDraft(proposal ?? saved.draft);
        if (generationError) setError(generationError);
        if (proposal?.checkoutBudget) setBudgetDraft(proposal);
        setWorkspaceId(workspace.id); setSavedDraft(saved.draft); setLatestSwapUndoId(saved.latestUndo?.id); setSavedMealEligibility(saved.savedMealEligibility); setPrepNeedsRefresh(false); setHasPlan(saved.hasPlan); setRecipes(available.map((recipe) => ({ id: recipe.id, name: recipe.name }))); setSupplements(schedules); setCatalog(catalogRevisions); setSelectedDate((current) => dates.includes(current) ? current : (dates[0] ?? "")); setLoad({ dates, reload, status: "ready" });
        const pending = pendingScheduledDraft.current;
        if (pending && pending.fromDate === dates[0]) {
          pendingScheduledDraft.current = undefined;
          loadScheduledDraft(pending, saved.draft.currentRevision);
        }
      }
    }).catch((err: unknown) => { if (mounted) { setError(operationError(err, copy.loadFailed)); setLoad({ dates, reload, status: "error" }); } });
    return () => { mounted = false; };
  }, [cache, dates, loadScheduledDraft, reload]);

  function reviewScheduledDraft(proposal: WeeklyDraftProposal) {
    if (proposal.fromDate === dates[0] && savedDraft) {
      loadScheduledDraft(proposal, savedDraft.currentRevision);
      return;
    }
    pendingScheduledDraft.current = proposal;
    setSearchParams((current) => {
      const updated = new URLSearchParams(current);
      updated.set("start", proposal.fromDate);
      updated.delete("date");
      return updated;
    });
  }

  useEffect(() => {
    setSwapMatches(undefined);
    if (!workspaceId || !swapDate || !swapSlotName) return;
    let current = true;
    void exploreRecipes(workspaceId, swapDate, swapSlotName).then((result) => {
      if (current) setSwapMatches(result);
    }).catch(() => {
      // The manual picker stays available if suggestions could not be loaded.
    });
    return () => { current = false; };
  }, [workspaceId, swapDate, swapSlotName]);

  async function makeWeekDraft(baseDraft = savedDraft, requiredBudget: CheckoutBudget | null | undefined = draft?.checkoutBudget) {
    if (!workspaceId || generating || saving) return;
    setGenerating(true);
    setScheduledPeriod("");
    try {
      setError("");
      setAppliedReview(undefined);
      const proposal = await generateWeek(workspaceId, dates, baseDraft, requiredBudget);
      setBudgetDraft(proposal.checkoutBudget ? proposal : undefined);
      setDraft(proposal);
      if (draft?.checkoutBudget && proposal.currentRevision === baseDraft?.currentRevision) setStaleConflict(false);
      setPrepNeedsRefresh(false);
    } catch (err) {
      setError(operationError(err, copy.draftFailed));
    } finally {
      setGenerating(false);
    }
  }

  async function reviewLatestWeek() {
    if (!workspaceId) return;
    setStaleSwapError("");
    setRefreshingConflict(true);
    try {
      const latest = await getPlan({ workspaceId, fromDate: dates[0] ?? "", toDate: dates[6] ?? "" }, { fresh: true });
      setError("");
      setRemoteDraft(latest.draft);
      setRemoteHasPlan(latest.hasPlan);
      setRemoteMealEligibility(latest.savedMealEligibility);
      const result = mergeWeekDraft(savedDraft ?? draft ?? latest.draft, draft ?? latest.draft, latest.draft);
      setMergeCandidate(result.conflicts.length === 0 ? result.draft : undefined);
      setMergeConflicts(result.conflicts);
    } catch (err) {
      setError(operationError(err, copy.loadLatestFailed));
    } finally {
      setRefreshingConflict(false);
    }
  }

  function keepMergedDraft() {
    if (!mergeCandidate || !remoteDraft) return;
    setSavedDraft(remoteDraft);
    setDraft(mergeCandidate);
    setPrepNeedsRefresh(true);
    setHasPlan(remoteHasPlan); setSavedMealEligibility(remoteMealEligibility);
    setError("");
    setAppliedReview(undefined);
    setStaleConflict(false);
    setRemoteDraft(undefined);
    setMergeCandidate(undefined);
  }

  function useLatestWeek() {
    if (!remoteDraft) return;
    setDraft(remoteDraft);
    setPrepNeedsRefresh(false);
    setSavedDraft(remoteDraft);
    setHasPlan(remoteHasPlan); setSavedMealEligibility(remoteMealEligibility);
    setError("");
    setAppliedReview(undefined);
    setStaleConflict(false);
    setRemoteDraft(undefined);
    setMergeCandidate(undefined);
    setMergeConflicts([]);
    setStaleSwapIntent(undefined);
  }

  async function makeSwapPreview(choices: DependentSwapChoice[] = []) {
    if (!draft || !workspaceId || !swapDate || !swapSlotName || !replacementId) return;
    const requested = ++swapRequest.current;
    setPreviewingSwap(true);
    setError("");
    try {
      const preview = await previewSwap({
        workspaceId, expectedRevision: draft.currentRevision, date: swapDate, slotName: swapSlotName,
        replacementRecipeId: replacementId, ...(unlockSelected && { unlockSelected }),
        ...(choices.length > 0 && { dependentChoices: choices }),
      });
      if (requested === swapRequest.current) {
        setSwapPreview(preview);
        setDependentChoices(choices);
        setRetryDependentChoices(undefined);
      }
    } catch (err) {
      if (requested === swapRequest.current) {
        if (reviewingSwap) setRetryDependentChoices(choices);
        setError(operationError(err, copy.swapPreviewFailed));
      }
    } finally {
      if (requested === swapRequest.current) setPreviewingSwap(false);
    }
  }

  function chooseDependent(choice: DependentSwapChoice) {
    const choices = dependentChoices.filter(({ date, slotName }) => date !== choice.date || slotName !== choice.slotName);
    if (choice.replacementRecipeId || choice.leaveUnresolved) choices.push(choice);
    void makeSwapPreview(choices);
  }

  async function applySwap() {
    if (!swapPreview || !workspaceId || applyingSwap.current || previewingSwap || retryDependentChoices) return;
    applyingSwap.current = true;
    setSavingSwap(true);
    try {
      const applied = await applyPlan({ workspaceId, expectedRevision: swapPreview.revision, draft: swapPreview.preview.draft });
      const saved = { ...swapPreview.preview.draft, inputReferences: applied.inputReferences ?? swapPreview.preview.draft.inputReferences, currentRevision: applied.revision };
      const savedMeal = savedDraft?.occurrences.find((meal) => meal.date === swapDate && (meal.slotName ?? "meal") === swapSlotName);
      const original = mealFromSwapChanges(swapPreview.preview.changes, swapDate, swapSlotName, savedMeal);
      if (original?.recipeId && original.recipeId !== replacementId) setSwapFeedback(original);
      const affected = [...swapPreview.preview.changes, ...(swapPreview.preview.leftoverChanges ?? []).map(({ meal }) => meal)];
      const isAffected = (meal: PlanOccurrence) => affected.some((slot) => slot.date === meal.date && slot.slotName === (meal.slotName ?? "meal"));
      const scopedBefore = savedDraft && { ...savedDraft, occurrences: savedDraft.occurrences.filter(isAffected) };
      const scopedAfter = { ...saved, occurrences: saved.occurrences.filter(isAffected) };
      setAppliedReview({
        changes: describeWeekChanges(scopedBefore, scopedAfter, formatShortDate),
        locked: savedDraft?.occurrences.filter((meal) => meal.locked && !isAffected(meal)),
        shoppingChanges: swapPreview.preview.shoppingChanges,
      });
      setDraft(saved);
      setSavedDraft(saved);
      setLatestSwapUndoId(applied.undoId);
      setHasPlan(true);
      setPrepNeedsRefresh(true);
      void refreshPrep(applied.revision); setSwapDate(""); setSwapSlotName(""); setSwapPreview(undefined); setStaleSwapIntent(undefined); setStaleConflict(false); setRemoteDraft(undefined); setError("");
    } catch (err) {
      if (isStalePlanConflict(err)) {
        setError("");
        setStaleSwapError("");
        setDraft(swapPreview.preview.draft);
        setStaleConflict(true);
        setStaleSwapIntent({ date: swapDate, slotName: swapSlotName, replacementRecipeId: replacementId, unlockSelected, dependentChoices, shoppingChanges: swapPreview.preview.shoppingChanges });
        setSwapDate(""); setSwapSlotName(""); setSwapPreview(undefined);
      } else {
        setError(operationError(err, copy.applySwapFailed));
      }
    } finally {
      applyingSwap.current = false;
      setSavingSwap(false);
    }
  }

  async function reviewStaleSwapAgain(latest?: PlanDraft) {
    const base = latest ?? draft;
    if (!staleSwapIntent || !base || !workspaceId || refreshingConflict) return;
    const { date, slotName, replacementRecipeId } = staleSwapIntent;
    // An overlapping edit invalidates the old dependent selections and any
    // permission to unlock the source. Keep only the proposed replacement.
    const dependentChoices = latest ? [] : staleSwapIntent.dependentChoices;
    const unlockSelected = !latest && staleSwapIntent.unlockSelected === true;
    setStaleSwapError("");
    setRefreshingConflict(true);
    try {
      const refreshed = await previewSwap({ workspaceId, expectedRevision: base.currentRevision, date, slotName, replacementRecipeId,
        ...(unlockSelected && { unlockSelected }), ...(dependentChoices.length > 0 && { dependentChoices }) });
      if (latest) {
        setDraft(latest);
        setSavedDraft(latest);
        setSavedMealEligibility(remoteMealEligibility);
        setHasPlan(remoteHasPlan);
        setPrepNeedsRefresh(false);
        setStaleConflict(false);
        setRemoteDraft(undefined);
        setMergeConflicts([]);
        setStaleSwapIntent({ ...staleSwapIntent, dependentChoices, unlockSelected });
      }
      setSwapDate(date); setSwapSlotName(slotName); setUnlockSelected(unlockSelected); setReplacementId(replacementRecipeId); setSwapPreview(refreshed); setError("");
      setDependentChoices(dependentChoices);
      setRetryDependentChoices(undefined);
    } catch (err) {
      const blockedFreshCooking = err instanceof ConnectError && err.code === Code.FailedPrecondition && err.rawMessage.includes("cannot be verified for fresh cooking");
      setStaleSwapError(blockedFreshCooking ? t(copy.lockedFreshUnavailable) : err instanceof ConnectError ? t(copy.refreshSwapFailed) : operationError(err, copy.refreshSwapFailed));
      if (isStalePlanConflict(err)) {
        setRemoteDraft(undefined);
        setStaleConflict(true);
      }
    } finally {
      setRefreshingConflict(false);
    }
  }

  function updateOccurrence(date: string, slotName: string, update: (occurrence: PlanDraft["occurrences"][number]) => PlanDraft["occurrences"][number]) {
    setAppliedReview(undefined);
    setDraft((current) => current ? { ...current, occurrences: current.occurrences.map((occurrence) => occurrence.date === date && (occurrence.slotName ?? "meal") === slotName ? update(occurrence) : occurrence) } : current);
  }

  function toggleLock(date: string, slotName: string) {
    updateOccurrence(date, slotName, (occurrence) => ({ ...occurrence, locked: !occurrence.locked }));
  }

  function skipOccurrence(date: string, slotName: string) {
    const source = draft?.prep?.days.find((day) => day.date === date)?.meals.find((meal) => meal.slotName === slotName);
    const outsideWeek = source?.laterUses?.find((meal) => !dates.includes(meal.date));
    if (outsideWeek) {
      setError(t(copy.removeLeftoverFirst, { date: formatShortDate(outsideWeek.date) }));
      return;
    }
    setAppliedReview(undefined);
    setPrepNeedsRefresh(true);
    setDraft((current) => current ? { ...current, nutritionFit: undefined, occurrences: current.occurrences.map((meal) => {
      if (meal.date === date && (meal.slotName ?? "meal") === slotName) {
        return { ...meal, recipeId: "", recipeRevision: undefined, householdQuantity: undefined, recipeName: "", mode: "open", locked: false, userSelected: undefined, reason: "Skipped by the user; this slot remains open.", leftoverSourceDate: undefined, leftoverSourceSlot: undefined };
      }
      if (meal.leftoverSourceDate === date && meal.leftoverSourceSlot === slotName) {
        return { ...meal, leftoverSourceDate: undefined, leftoverSourceSlot: undefined };
      }
      return meal;
    }) } : current);
  }

  function changePortionSource(date: string, slotName: string, source?: PrepSlot) {
    setPrepNeedsRefresh(true);
    updateOccurrence(date, slotName, (meal) => ({
      ...meal, leftoverSourceDate: source?.date, leftoverSourceSlot: source?.slotName,
    }));
  }

  async function refreshPrep(revision: bigint) {
    try {
      const refreshed = await getPlan({ workspaceId, fromDate: dates[0] ?? "", toDate: dates[6] ?? "" });
      if (refreshed.draft.currentRevision !== revision) return;
      setDraft((current) => current?.currentRevision === revision ? { ...current, prep: refreshed.draft.prep } : current);
      setSavedDraft((current) => current?.currentRevision === revision ? { ...current, prep: refreshed.draft.prep } : current);
      setSavedMealEligibility(refreshed.savedMealEligibility);
      setPrepNeedsRefresh(false);
    } catch {
      setError(t(copy.refreshPrepFailed));
    }
  }

  async function refreshAfterSwapUndo() {
    const result = await getPlan({ workspaceId, fromDate: dates[0] ?? "", toDate: dates[6] ?? "" }, { fresh: true });
    setDraft(result.draft);
    setSavedDraft(result.draft);
    setSavedMealEligibility(result.savedMealEligibility);
    setLatestSwapUndoId(result.latestUndo?.id);
    setHasPlan(result.hasPlan);
    setPrepNeedsRefresh(false);
    setAppliedReview(undefined);
    setSwapFeedback(undefined);
    setError("");
    requestAnimationFrame(() => {
      const heading = weekHeading.current?.querySelector<HTMLElement>("#week-heading");
      if (heading) { heading.tabIndex = -1; heading.focus(); }
    });
  }

  async function saveWeek() {
    if (!draft || !workspaceId || generating || requiredBudgetConflict) return;
    const savedChanges = describeWeekChanges(savedDraft, draft);
    setSaving(true);
    try {
      const applied = await applyPlan({ workspaceId, expectedRevision: draft.currentRevision, draft });
      const saved = { ...draft, inputReferences: applied.inputReferences ?? draft.inputReferences, currentRevision: applied.revision, checkoutBudget: undefined };
      if (prepNeedsRefresh || savedMealEligibility) void refreshPrep(applied.revision);
      setDraft(saved);
      setSavedDraft(saved);
      setHasPlan(true);
      setAppliedReview({ changes: savedChanges });
      if (scheduledPeriod) {
        const period = scheduledPeriod;
        setScheduledPeriod("");
        void dismissWeeklyDraft(workspaceId, period)
          .then((status) => cache.setQueryData(weeklyDraftQueryKey(workspaceId), status))
          .catch(() => setError(t(copy.dismissDraftFailed)));
      }
      setError("");
      setStaleConflict(false);
    } catch (err) {
      setError(operationError(err, copy.saveFailed));
      if (isStalePlanConflict(err)) setStaleConflict(true);
    } finally {
      setSaving(false);
    }
  }

  async function downloadPDF(pageSize: "A4" | "LETTER") {
    const fromDate = dates[0], toDate = dates.at(-1);
    if (!draft || !workspaceId || !fromDate || !toDate) return;
    setExporting(true);
    try {
      const result = await exportWeeklyPDF({ workspaceId, expectedRevision: draft.currentRevision, fromDate, toDate, pageSize });
      const bytes = new Uint8Array(result.content);
      const url = URL.createObjectURL(new Blob([bytes.buffer], { type: "application/pdf" }));
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = result.filename;
      anchor.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(operationError(err, copy.exportFailed));
    } finally {
      setExporting(false);
    }
  }

  const occurrenceCount = draft?.occurrences.filter((item) => item.recipeId).length ?? 0;
  const openCount = draft?.occurrences.filter((item) => userControlledSlotLabel(item) === copy.openSlotHeading).length ?? 0;
  const socialCount = draft?.occurrences.filter((item) => userControlledSlotLabel(item) === copy.socialMealHeading).length ?? 0;
  const lockedCount = draft?.occurrences.filter((item) => item.locked).length ?? 0;
  const slotNames = Array.from(new Set([...(draft?.occurrences ?? []).map((item) => item.slotName || "meal"), ...(draft?.unresolved ?? []).map((item) => item.slotName).filter((slot): slot is string => Boolean(slot))])).sort((a, b) => slotOrder(a) - slotOrder(b));
  const rangeLabel = dates.length ? `${formatShortDate(dates[0] ?? "")} – ${formatShortDate(dates[6] ?? "")}` : "";
  const reviewingDraft = Boolean(draft && savedDraft && (draft.occurrences !== savedDraft.occurrences || draft.unresolved !== savedDraft.unresolved));
  useEffect(() => {
    if (!hash.startsWith("#week-meal-") || state !== "ready") return;
    const meal = document.getElementById(hash.slice(1));
    const prepDetails = meal?.querySelector<HTMLDetailsElement>(":scope > .week-prep-meal-overview");
    if (prepDetails) prepDetails.open = true;
    meal?.focus();
  }, [hash, state, view, selectedDate]);
  const batches = useMemo(() => draft && !reviewingDraft && !prepNeedsRefresh && !staleConflict
    ? weekBatchAllocations(draft) : undefined, [draft, reviewingDraft, prepNeedsRefresh, staleConflict]);
  const prepMeals = useMemo(() => new Map(!draft || reviewingDraft || prepNeedsRefresh || staleConflict
    ? []
    : (draft.prep?.days ?? []).flatMap(({ date, meals }) => meals.map((meal) =>
      [weekMealId({ date, slotName: meal.slotName }), meal] as const))), [draft, reviewingDraft, prepNeedsRefresh, staleConflict]);
  const mealContext = { firstDate: dates[0] ?? "", lastDate: dates[6] ?? "", batches, prepMeals };
  const draftChanges = draft && savedDraft ? describeWeekChanges(savedDraft, draft) : [];
  const draftNeedsSave = Boolean(draft && savedDraft && (draftChanges.length > 0 || (reviewingDraft && draft.unresolved.length > 0) || (!hasPlan && draft.occurrences.length > 0)));
  const displayedEligibility = savedMealEligibility?.planRevision === draft?.currentRevision ? savedMealEligibility : undefined;
  const requiredNutritionConflict = draft?.nutritionFit?.some((day) => day.status === "required_conflict");
  const checkoutBudget = draft?.checkoutBudget;
  const checkoutBudgetStale = Boolean(checkoutBudget && (staleConflict || draft !== budgetDraft));
  const requiredBudgetConflict = checkoutBudget && (checkoutBudgetStale || checkoutBudget.status !== "within_budget");
  const appliedDateCount = new Set(appliedReview?.changes.map((change) => change.date)).size;
  const appliedHeading = appliedDateCount > 1
    ? t(copy.appliedHeadingMany, { countText: formatNumber(appliedDateCount) })
    : t(copy.appliedHeading);
  const swapUndo = latestSwapUndoId && !reviewingDraft && !staleConflict && <SwapUndo key={latestSwapUndoId}
    workspaceId={workspaceId} undoId={latestSwapUndoId} onUndone={refreshAfterSwapUndo}
    onReviewLatest={() => { void refreshAfterSwapUndo().catch((err: unknown) => setError(operationError(err, copy.loadFailed))); }} />;
  const moveDates = dates.filter((date) => date >= localDateString());
  const openMealMove = hasPlan && !draftNeedsSave && !reviewingDraft && !staleConflict && !staleSwapIntent && moveDates.length
    ? (source: PrepSlot, destination?: PrepSlot) => { setMealMoveSaved(false); setMealMove({ source, destination }); }
    : undefined;
  const liveBusy = saving || generating || savingSwap || Boolean(swapDate) || Boolean(mealMove) || staleConflict;
  useLiveBusy(liveBusy);
  useLiveRefresh(async (signal) => {
    if (!workspaceId || state !== "ready" || !draft || liveBusy) return;
    const latest = await getPlan({ workspaceId, fromDate: dates[0] ?? "", toDate: dates[6] ?? "" }, { fresh: true, signal });
    if (signal.aborted) return;
    cache.setQueryData(mealPlanQueryKey(workspaceId, dates[0] ?? "", dates[6] ?? ""), latest);
    if (latest.draft.currentRevision === draft.currentRevision && latest.hasPlan === hasPlan) {
      // A local save produces its own cursor advance; keep the saved receipt
      // and any open editor untouched when the plan is already current.
      setSavedMealEligibility(latest.savedMealEligibility);
      setLatestSwapUndoId(latest.latestUndo?.id);
      return;
    }
    const dirty = Boolean(savedDraft && (draft.occurrences !== savedDraft.occurrences || draft.unresolved !== savedDraft.unresolved
      || draftNeedsSave || draft.checkoutBudget));
    if (dirty) {
      setRemoteDraft(latest.draft);
      setRemoteHasPlan(latest.hasPlan);
      setRemoteMealEligibility(latest.savedMealEligibility);
      const result = mergeWeekDraft(savedDraft ?? draft, draft, latest.draft);
      setMergeCandidate(result.conflicts.length === 0 ? result.draft : undefined);
      setMergeConflicts(result.conflicts);
      setStaleConflict(true);
      return;
    }
    setDraft(latest.draft);
    setSavedDraft(latest.draft);
    setHasPlan(latest.hasPlan);
    setSavedMealEligibility(latest.savedMealEligibility);
    setLatestSwapUndoId(latest.latestUndo?.id);
    setPrepNeedsRefresh(false);
    setAppliedReview(undefined);
    setError("");
  }, state === "ready" && Boolean(workspaceId));

  function applyMealMove(moved: PlanDraft, destination: PrepSlot, undoId?: string) {
    const visible = new Set(dates);
    const scoped = {
      ...moved,
      occurrences: moved.occurrences.filter((meal) => visible.has(meal.date)),
      unresolved: moved.unresolved.filter((gap) => visible.has(gap.date)),
    };
    setDraft(scoped);
    setSavedDraft(scoped);
    setLatestSwapUndoId(undoId);
    setAppliedReview(undefined);
    setSwapFeedback(undefined);
    setMealMoveSaved(true);
    setError("");
    setPrepNeedsRefresh(true);
    closeMealMove();
    updateSelectedDate(destination.date);
    void refreshPrep(moved.currentRevision);
    requestAnimationFrame(() => document.getElementById(weekMealId(destination))?.focus({ preventScroll: true }));
  }
  const openSwap = (date: string, slotName: string, unlock = false) => {
    setSwapFeedback(undefined);
    setSwapDate(date);
    setSwapSlotName(slotName);
    setUnlockSelected(unlock);
    setError("");
    setReplacementId("");
    setSwapPreview(undefined);
  };
  const previousWeek = <IconButton aria-label={t(copy.previousWeek)} shape="rounded" surface="ghost" onClick={() => changeWeek(-1)}><Previous aria-hidden="true" /></IconButton>;
  const nextWeek = <IconButton aria-label={t(copy.nextWeek)} shape="rounded" surface="ghost" onClick={() => changeWeek(1)}><Next aria-hidden="true" /></IconButton>;
  const save = draftNeedsSave && <Button type="button" size="lg" data-testid={selectors.weekActions.save} onClick={() => void saveWeek()} disabled={generating || saving || staleConflict || Boolean(staleSwapIntent) || !draft || requiredNutritionConflict || requiredBudgetConflict}>{t(saving ? copy.saving : copy.save)}</Button>;
  const staleSwapAlert = staleSwapIntent && staleSwapError && <p role="alert" ref={staleSwapAlertRef} tabIndex={-1} className="rounded-md border border-app-danger bg-app-surface-muted p-3 text-sm text-app-danger">{staleSwapError}</p>;
  const summary = <div className="week-summary" aria-label={t(copy.summary)}>
    <span><Trans t={t} i18nKey={copy.assignedMeals} count={occurrenceCount} values={{ countText: formatNumber(occurrenceCount) }} components={{ count: <strong /> }} /></span>
    <span><Trans t={t} i18nKey={copy.intentionallyOpen} count={openCount} values={{ countText: formatNumber(openCount) }} components={{ count: <strong /> }} /></span>
    {socialCount > 0 && <span>{t(copy.daySocial, { count: socialCount, countText: formatNumber(socialCount) })}</span>}
    <span><Trans t={t} i18nKey={copy.lockedCount} values={{ countText: formatNumber(lockedCount) }} components={{ count: <strong /> }} /></span>
    <Link data-testid={selectors.weekActions.reviewGroceries} to={groceriesPath(workspaceId, dates[0] ?? "", dates[6] ?? "")}>{t(copy.reviewGroceries)} <Next aria-hidden="true" /></Link>
  </div>;
  const selectCalendarDate = (date: string) => {
    setSelectedDate(date);
    setAgenda("day");
    setSearchParams((current) => {
      const updated = new URLSearchParams(current);
      updated.set("date", date);
      updated.set("range", "day");
      return updated;
    });
  };
  const showBoard = boardMeals && agenda === "all" && state === "ready" && Boolean(draft);
  const dayStrip = <div className="week-calendar-dates" role="group" aria-label={t(copy.selectedDay)}>
      {dates.map((date) => {
        const day = showBoard && coverage.state === "ready" ? coverage.days.find(entry => entry.date === date) : undefined;
        const energy = day?.planned?.nutrients.find(item =>
          item.nutrientId === "energy_kcal" && item.known.trim() && Number.isFinite(Number(item.known)));
        const incomplete = view === "nutrition" && coverage.state === "ready" &&
          coverage.days.find((day) => day.date === date)?.[nutritionScope]?.nutrients.some((nutrient) => !nutrient.complete);
        return <button key={date} type="button" aria-label={incomplete ? `${formatLongDate(date)} · ${t(strings.nutritionPage.incompleteEvidence)}` : formatLongDate(date)}
          aria-describedby={energy ? "week-energy-" + date : undefined}
          aria-current={date === localDateString() ? "date" : undefined}
          aria-pressed={activeDate === date && (agenda === "day" || view === "nutrition")} onClick={() => selectCalendarDate(date)}>
          <span>{showBoard && date === localDateString() ? t(strings.layout.nav.today) : formatWeekday(date)}</span><strong>{formatDay(date)}</strong>
          {day && energy && <WeekDayEnergy energy={energy} day={day} id={"week-energy-" + date} />}
          {incomplete && <span className="week-calendar-evidence" aria-hidden="true" />}
        </button>;
      })}
    </div>;
  const calendar = <section className={showBoard ? "week-board-period" : "week-calendar"} aria-label={t(copy.chooseDay)}>
    {showBoard ? <div className="week-stepper">
      {previousWeek}<strong aria-live="polite">{rangeLabel}</strong>{nextWeek}
    </div> : <div className="week-period">
      <div className="week-period-copy" aria-live="polite">
        <strong>{rangeLabel}</strong>
      </div>
      <div className="week-stepper">{previousWeek}{nextWeek}</div>
    </div>}
    {!showBoard && dayStrip}
  </section>;

  const staleReview = staleConflict && <section className={`week-stale-review${staleSwapIntent ? " has-swap" : ""}`} aria-label={t(copy.staleRegion)}>
      <header><h1 id="week-review-heading" tabIndex={-1} ref={staleTitle}>{t(copy.draftRetained)}</h1>
        {staleSwapIntent && remoteDraft && savedDraft && <p>{t(copy.staleSwapRevisions, { draft: formatNumber(savedDraft.currentRevision), current: formatNumber(remoteDraft.currentRevision) })}</p>}
      </header>
      <div className="week-stale-banner">
        <Info aria-hidden="true" />
        <div><strong>{t(copy.changedWhileReviewing)}</strong><p>{t(staleSwapIntent ? copy.swapUnapplied : copy.staleHelp)}</p></div>
      </div>
      {!remoteDraft && <button type="button" className="week-primary-button" disabled={refreshingConflict} onClick={() => void reviewLatestWeek()}>{t(refreshingConflict ? copy.loadingLatest : copy.reviewLatest)}</button>}
      {remoteDraft && <div className="week-stale-diffs">
        <section className="week-stale-draft">
          <h2>{t(copy.keepConsidering)}</h2>
          {!staleSwapIntent && <p>{t(copy.localDraft)}</p>}
          <ChangeList changes={describeWeekChanges(savedDraft, draft, staleSwapIntent ? formatShortDate : undefined)} empty={t(copy.noLocalChanges)} />
        </section>
        <section className="week-stale-latest">
          <h2 tabIndex={-1} ref={latestChangesTitle}>{t(copy.reviewWhatChanged)}</h2>
          {!staleSwapIntent && <p>{t(copy.latestChanges)}</p>}
          <ChangeList changes={describeWeekChanges(savedDraft, remoteDraft, staleSwapIntent ? formatShortDate : undefined)} empty={t(copy.onlyRevisionChanged)} />
          {mergeConflicts.length ? <div><p>{t(staleSwapIntent ? copy.swapOverlap : copy.mergeConflict)}</p>{!staleSwapIntent && <ul>{mergeConflicts.map((item) => <li key={item}>{item}</li>)}</ul>}</div> : <p>{t(copy.mergeAvailable)}</p>}
          {staleSwapAlert}
          <div className="week-stale-actions">
            {!mergeConflicts.length && mergeCandidate && <button type="button" className="week-primary-button" onClick={keepMergedDraft}>{t(copy.rebase)}</button>}
            {staleSwapIntent && mergeConflicts.length > 0 && <button type="button" className="week-primary-button" disabled={refreshingConflict} onClick={() => void reviewStaleSwapAgain(remoteDraft)}>{t(copy.reviewChangedSwap)}</button>}
            <button type="button" className="week-quiet-button" disabled={refreshingConflict} onClick={useLatestWeek}>{t(staleSwapIntent ? strings.actions.keepPlan : copy.useLatest)}</button>
            <button type="button" className="week-quiet-button" disabled={refreshingConflict} onClick={() => { setSavedDraft(remoteDraft); setDraft(remoteDraft); setHasPlan(remoteHasPlan); setSavedMealEligibility(remoteMealEligibility); setStaleConflict(false); setRemoteDraft(undefined); setMergeConflicts([]); setStaleSwapIntent(undefined); void makeWeekDraft(remoteDraft); }}>{t(copy.replanLatest)}</button>
          </div>
        </section>
      </div>}
      {!remoteDraft && staleSwapAlert}
      {staleSwapIntent && staleSwapIntent.shoppingChanges.length > 0 && <details className="week-swap-detail">
        <summary>{t(copy.staleShoppingTitle)}</summary>
        <p>{t(copy.staleSwapHelp)}</p>
        <ul className="week-swap-facts">{staleSwapIntent.shoppingChanges.map(({ key, before, after }) => {
          const line = after ?? before;
          return line && <li key={key}>{t(before && after ? copy.shoppingChanged : after ? copy.shoppingAdded : copy.shoppingRemoved)} {t(copy.shoppingHistoricalLine, shoppingFacts(line))}</li>;
        })}</ul>
      </details>}
    </section>;
  const appliedReceipt = draft && appliedReview && appliedReview.changes.length > 0 && <section className="week-applied-review" data-testid={selectors.weekActions.applied} aria-label={t(copy.savedChangesRegion)}>
      <header className="week-applied-header">
        <CheckCircle2 aria-hidden="true" />
        <div><h1 id="week-review-heading" ref={appliedTitle} tabIndex={-1}>{appliedHeading}</h1>
        <p>{t(copy.appliedRevision, { revision: formatNumber(draft.currentRevision) })}</p></div>
      </header>
      <div className="week-applied-summary">
        <h2>{t(copy.planAfterChoice)}</h2>
        <AppliedMealChanges changes={appliedReview.changes} swapDraft={appliedReview.shoppingChanges ? draft : undefined} />
        {Boolean(appliedReview.locked?.length) && <ul className="week-applied-locked">
          {appliedReview.locked?.map((meal) => <li key={`${meal.date}:${meal.slotName}`}>{formatShortDate(meal.date)} · {mealSlotLabel(meal.slotName ?? "meal")} · {meal.recipeName} <small>{t(copy.locked)}</small></li>)}
        </ul>}
      </div>
      <aside>
        <h2>{t(copy.reviewWhatFollows)}</h2>
        <div className="week-applied-actions">
          <Link className="week-primary-button" to={groceriesPath(workspaceId, dates[0] ?? "", dates[6] ?? "")}>{t(appliedReview.shoppingChanges?.length ? copy.reviewGroceryChanges : copy.reviewGroceries)} <Next aria-hidden="true" /></Link>
          {swapUndo}
        </div>
        {appliedReview.shoppingChanges && appliedReview.shoppingChanges.length > 0 && <details className="week-swap-detail">
          <summary>{t(copy.savedShoppingLines, { countText: formatNumber(appliedReview.shoppingChanges.length) })}</summary>
          <ul className="week-swap-facts">{appliedReview.shoppingChanges.map(({ key, before, after }) => {
            const line = after ?? before;
            return line && <li key={key}><strong>{t(before && after ? copy.shoppingChanged : after ? copy.shoppingAdded : copy.shoppingRemoved)} {line.label}</strong>
              <p>{t(copy.shoppingLine, shoppingFacts(line))}</p></li>;
          })}</ul>
        </details>}
        <p>{t(copy.savedGroceryHelp)}</p>
      </aside>
    </section>;
  const tools = state === "ready" && draft && <WeekPlanTools phone={phone} workspaceId={workspaceId} hasPlan={hasPlan}
            replanDisabled={generating || saving} exportDisabled={exporting || !draft} exporting={exporting}
            onReplan={() => void makeWeekDraft()} onExport={(format) => void downloadPDF(format)}
            drafts={(dismiss) => <WeeklyDraftControls workspaceId={workspaceId} preventReview={draftNeedsSave} expanded
              onReview={(proposal) => { dismiss(); reviewScheduledDraft(proposal); }} />}
            budget={(dismiss) => <WeekCheckoutBudget key={dates[0]} busy={generating || saving} expanded
              onDraft={(budget) => { dismiss(); void makeWeekDraft(savedDraft, budget); }} />} />;
  const leadReview = state === "ready" && (staleReview || appliedReceipt);

  return (
    <section data-testid={selectors.pages.week} aria-labelledby={leadReview ? "week-review-heading" : "week-heading"} data-board={showBoard || undefined} className={`week-page flex flex-col gap-6${phoneMeals ? " is-phone-meals" : phone ? " is-phone-evidence" : ""}${boardMeals ? " is-board-meals" : desktopWeek ? " is-desktop-evidence" : ""}`}>
      {leadReview}
      <div ref={weekHeading} className="week-title-group">
        <PageHeader className="week-route-header" density="compact" headingId="week-heading" level={leadReview ? 2 : 1} title={t(copy.heading)}
          actions={showBoard ? calendar : tools}
        />
      </div>
      {showBoard && <div className="week-planner-tools">
        <Link className="btn" to="/kitchen?tab=preferences"><SlidersHorizontal size={16} />{t(strings.kitchenPreferences.priorities)}</Link>
        {tools}
      </div>}
      {state === "ready" && hasPlan && view !== "nutrition" && coverage.state === "loading" &&
        <p role="status" className="rounded-md border border-app-border bg-app-surface-muted p-3 text-sm">{t(copy.checkingEvidence)}</p>}
      {state === "ready" && hasPlan && view !== "nutrition" && coverage.state === "error" &&
        <p role="status" className="rounded-md border border-app-border bg-app-surface-muted p-3 text-sm">{t(copy.coverageUnavailable)}</p>}
      <Tabs variant="segmented" density="compact" ariaLabel={t(copy.planView)} active={view}
        items={[{ id: "meals", label: t(copy.mealsView) }, { id: "nutrition", label: t(copy.nutritionView) }, { id: "time-cost", label: t(copy.timeCost) }]}
        onChange={(item) => { if (item === "meals" || item === "nutrition" || item === "time-cost") updateView(item); }}
        panels={{ [view]: <div className={`week-workspace${desktopWeek && !showBoard ? " has-calendar-rail" : ""}`}>
          {!showBoard && calendar}
          <div className="week-agenda-content">
            {state === "loading" && <p role="status" className="rounded border bg-app-surface p-5 text-app-muted-foreground">{t(copy.loading)}</p>}
            {state === "error" && <div className="rounded border border-app-danger bg-app-surface-muted p-5">
              <p role="alert" className="text-app-danger">{error}</p>
              <Button type="button" onClick={() => setReload((attempt) => attempt + 1)}>{t(strings.errorBoundary.retry)}</Button>
            </div>}
            {state === "ready" && draft && <>
              <div className={showBoard ? "week-board-intro" : "text-sm text-app-muted-foreground"}>
                <span>{t(hasPlan ? copy.savedPlan : copy.draftWeek)}</span>
                {showBoard && <>
                  {" · "}<Trans t={t} i18nKey={copy.assignedMeals} count={occurrenceCount} values={{ countText: formatNumber(occurrenceCount) }} components={{ count: <strong /> }} />
                  {Boolean(draft.prep?.activeMinutes) && <> · {t(strings.recipe.activeMinutes, { minutes: formatNumber(draft.prep?.activeMinutes ?? 0) })}</>}
                  {hasPlan && <button className="btn sm ghost" type="button" onClick={() => void makeWeekDraft()} disabled={generating || saving}><RotateCw size={15} />{t(copy.replan)}</button>}
                </>}
              </div>
              {save && <div className="week-save-row">{save}</div>}
              {hasPlan && savedDraft && <PreparedShortfall
                key={workspaceId + ":" + (dates[0] ?? "")} workspaceId={workspaceId} fromDate={dates[0] ?? ""} toDate={dates[6] ?? ""}
                draft={savedDraft} disabled={reviewingDraft || staleConflict || Boolean(swapDate)}
                onRefresh={refreshAfterSwapUndo} onSelectMeal={({ date }) => { if (dates.includes(date)) updateSelectedDate(date); }} />}
              {!hasPlan && draft.occurrences.length === 0 && draft.unresolved.length === 0 && (
                <article className="week-empty wk-empty rise">
                  <span className="glyph act" aria-hidden="true"><NoochIcon name="spark" size={22} /></span>
                  <div className="col" style={{ gap: 6, maxWidth: "54ch" }}>
                    <h2 className="d3">{t(copy.noSavedMealsHeading)}</h2>
                    <p className="mut">{t(copy.emptyHelp)}</p>
                    <div className="row wrap" style={{ gap: 8, marginTop: 8 }}>
                      <button type="button" className="btn pri" disabled={generating} onClick={() => void makeWeekDraft()}><NoochIcon name="spark" size={18} />{t(copy.planMyWeek)}</button>
                      <Link className="btn ghost" to="/setup">{t(strings.today.day.setupFirst)}</Link>
                    </div>
                  </div>
                </article>
              )}
              {reviewingDraft && <WeekReview draft={draft} saved={savedDraft} />}
              {checkoutBudget && <WeekCheckoutBudgetReview review={checkoutBudget} stale={checkoutBudgetStale}
                busy={generating || saving} onRetry={() => void makeWeekDraft()} onUsePreference={() => void makeWeekDraft(savedDraft, null)} />}
              {reviewingDraft && (draft.nutritionFit || draft.evaluation?.evidenceGaps?.length) && (
                <details className="week-plan-review">
                  <summary className="btn sm ghost">{t(strings.today.board.reviewPlan)}</summary>
                  {draft.nutritionFit && <PlanNutritionReview days={draft.nutritionFit} />}
                  {draft.evaluation?.evidenceGaps?.map((gap) => <p key={gap} className="text-sm text-app-muted">{evidenceGap(gap)}</p>)}
                </details>
              )}
              {!appliedReview?.changes.length && swapUndo}
              {swapFeedback && <SwapFeedback key={`${swapFeedback.date}:${swapFeedback.slotName}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
              {staleSwapIntent && !staleConflict && <section className="week-stale-review" aria-label={t(copy.swapNeedsReview)}>
                <h2>{t(copy.refreshSwapHeading)}</h2>
                <p>{t(copy.refreshSwapHelp)}</p>
                {staleSwapAlert}
                <div className="week-stale-actions"><button type="button" className="week-primary-button" disabled={refreshingConflict} onClick={() => void reviewStaleSwapAgain()}>{t(copy.refreshSwap)}</button><button type="button" className="week-quiet-button" disabled={refreshingConflict} onClick={() => { if (savedDraft) setDraft(savedDraft); setStaleSwapIntent(undefined); }}>{t(copy.discardLocal)}</button></div>
              </section>}
              {!showBoard && <header className="week-agenda-heading">
                <h2>{agenda === "all" ? t(copy.weekOverview) : formatDateHeading(activeDate)}</h2>
                <button className="week-scope-link" type="button" onClick={() => updateAgenda(agenda === "day" ? "all" : "day")}>
                  {t(agenda === "day" ? copy.allWeek : copy.singleDay)} <Next aria-hidden="true" />
                </button>
              </header>}
              {view === "nutrition" && <NutritionScopeTabs scope={nutritionScope} onChange={updateNutritionScope} />}
              {view === "meals" && (
                <>
                  {displayedEligibility?.unavailable && <p role="status">{t(strings.setupPlanImpact.evidenceNeeded)}</p>}
                  {showBoard && <div className="week-grid rise">
                    {dayStrip}
                    <WeekBoard
                    prep={draft.prep}
                    workspaceId={workspaceId}
                    mealCalendarURL={mealCalendarURL}
                    allowMealScheduling={hasPlan && !draftNeedsSave && !staleConflict}
                    mealContext={mealContext}
                    allowPriorities={hasPlan && !draftNeedsSave}
                    dates={dates}
                    slotNames={slotNames}
                    occurrences={draft.occurrences}
                    savedMealEligibility={displayedEligibility}
                    unresolved={draft.unresolved}
                    planRevision={draft.currentRevision}
                    onSwap={openSwap}
                    onMove={openMealMove}
                    onToggleLock={toggleLock}
                    onSkip={skipOccurrence}
                  /></div>}
                  {(compact || agenda === "day") && <WeekAgenda
                    phone={phoneMeals}
                    showDate={agenda === "all"}
                    workspaceId={workspaceId}
                    mealCalendarURL={mealCalendarURL}
                    allowMealScheduling={hasPlan && !draftNeedsSave && !staleConflict}
                    mealContext={mealContext}
                    allowPriorities={hasPlan && !draftNeedsSave}
                    dates={visibleDates}
                    occurrences={draft.occurrences}
                    savedMealEligibility={displayedEligibility}
                    unresolved={draft.unresolved}
                    selectedDate={activeDate}
                    planRevision={draft.currentRevision}
                    supplements={supplements}
                    catalog={catalog}
                    onSwap={openSwap}
                    onMove={openMealMove}
                    onToggleLock={toggleLock}
                    onSkip={skipOccurrence}
                  />}
                  {showBoard && <button className="week-scope-link" type="button" onClick={() => updateAgenda("day")}>{t(copy.singleDay)} <Next aria-hidden="true" /></button>}
                  {hasPlan && coverage.state === "ready" && <SavedWeekNutrition days={coverage.days} onReview={() => updateView("nutrition")} />}
                  {summary}
                </>
              )}
              {view === "nutrition" && (
                <>
                  {nutritionGlance && <section className="week-nutrition-glance" aria-labelledby="week-nutrition-glance-heading">
                    <h2 id="week-nutrition-glance-heading">{t(strings.weekNutritionDay.knownSoFar)}</h2>
                    <dl className="coverage-grid"><CoverageNutrientRow item={nutritionGlance} /></dl>
                  </section>}
                  <div className="week-nutrition-layout">
                  <section className="week-nutrition-chronology" aria-labelledby="week-nutrition-date">
                    <h2 id="week-nutrition-date">{t(strings.weekNutritionDay.fullDay, { date: formatLongDate(activeDate) })}</h2>
                    <WeekNutritionDay
                      meals={draft.occurrences.filter((meal) => meal.date === activeDate)}
                      intakes={selectedCoverage?.mealIntakes ?? []}
                      evidenceReady={coverage.state === "ready"}
                      showRemaining={nutritionScope === "expected" && activeDate >= localDateString()}
                      schedules={supplements.filter((schedule) => scheduleAppliesOnLocalDate(schedule, activeDate))}
                      catalog={catalog}
                      batches={batches}
                      addSnackPath={exploreSlotPath(activeDate, "snack", draft.currentRevision, "", workspaceId)}
                      workspaceId={workspaceId}
                    />
                  </section>
                  <aside className="week-context-summary week-nutrition-rail" aria-labelledby="week-nutrition-bounds">
                    {nutritionScope !== "recorded" && selectedCoverage?.recorded &&
                      !selectedCoverage.recorded.contributions.length && !selectedCoverage.mealIntakes.length &&
                      <section className={`week-nutrition-status${nutritionScope === "planned" ? " is-planned" : ""}`} aria-labelledby={nutritionScope === "planned" ? "week-nutrition-status-heading" : undefined}>
                        {nutritionScope === "planned" && <h2 id="week-nutrition-status-heading">{t(strings.weekNutritionDay.noIntakeHeading)}</h2>}
                        <p>{t(strings.weekNutritionDay.noIntake)}</p>
                      </section>}
                    <h2 id="week-nutrition-bounds">{t(strings.weekNutritionDay.bounds)}</h2>
                    <p>{t(scopeDescriptions[nutritionScope])}</p>
                    {coverage.state === "loading" && <p role="status">{t(copy.checkingEvidence)}</p>}
                    {coverage.state === "error" && <p role="status">{t(copy.coverageUnavailable)}</p>}
                    {selectedScope && <CoverageTable coverage={selectedScope} omitNutrientId={nutritionGlance?.nutrientId} />}
                    {agenda === "all" && coverage.state === "ready" && <details className="week-other-nutrition">
                      <summary>{t(copy.dailyScopes)}</summary>
                      {visibleDates.filter((date) => date !== activeDate).map((date) => {
                        const day = coverage.days.find((item) => item.date === date)?.[nutritionScope];
                        return day && <details key={date}>
                          <summary>{formatLongDate(date)}</summary>
                          <CoverageTable coverage={day} />
                        </details>;
                      })}
                    </details>}
                    <Link to="/nutrition">{t(copy.manageGoals)} <Next aria-hidden="true" /></Link>
                  </aside>
                  </div>
                </>
              )}
              {view === "time-cost" && <WeekPrep
                draft={draft} dates={visibleDates} workspaceId={workspaceId}
                returnPath={"/week?" + new URLSearchParams({ workspace: workspaceId, view: "time-cost", range: agenda, date: activeDate, start: dates[0] ?? "" }).toString()}
                pending={prepNeedsRefresh} saved={!reviewingDraft && hasPlan}
                onReuse={changePortionSource}
              />}
              {view !== "meals" && summary}
            </>}
          </div>
        </div> }}
      />
      {mealMoveSaved && <p role="status" className="sr-only">{t(strings.mealMove.saved)}</p>}
      {mealMove && savedDraft && <MealMoveDialog
        workspaceId={workspaceId} saved={savedDraft} source={mealMove.source} initialDestination={mealMove.destination}
        dates={moveDates} slotNames={slotNames} onClose={closeMealMove} onApplied={applyMealMove}
        onRefresh={() => { closeMealMove(); void refreshAfterSwapUndo().catch((err: unknown) => setError(operationError(err, copy.loadFailed))); }}
      />}
      {swapDate && (<>
        <div className="today-swap-backdrop" aria-hidden="true" />
        <div role="dialog" aria-labelledby="swap-heading" aria-modal="true" className={`today-swap-sheet week-swap-dialog${swapPreview && (unlockSelected || swapNeedsImpactReview) ? " is-impact-review" : ""}`}>
          <div className="week-swap-dialog-content">
          <h2 id="swap-heading" tabIndex={-1} ref={swapHeading} className="font-semibold text-app-foreground">{t(swapPreview ? copy.reviewSwap : copy.chooseSwap)}</h2>
          <p className="mt-1 text-sm text-app-foreground">{swapPreview ? t(copy.reviewSwapHelp) : t(copy.previewSwapFor, { date: reviewDate(swapDate), slot: mealSlotLabel(swapSlotName) })}</p>
          {unlockSelected && <p className="mt-2 rounded-md border border-app-border bg-app-surface-muted p-3 text-sm">{t(swapPreview ? copy.unlockSwapReview : copy.unlockSwapHelp)}</p>}
          {error && !retryDependentChoices && <p role="alert" className="mt-2 text-sm text-app-danger">{error}</p>}
          {!swapPreview && <>
          <WeekMealPicker id="replacement-recipe" slot={swapSlotName} pickerRef={swapPicker}
            suggested={suggestedSwaps.map((recipe) => ({ id: recipe.recipeId, name: recipe.name }))} other={otherSwaps}
            value={replacementId} disabled={previewingSwap}
            onChange={(id) => { setReplacementId(id); setSwapPreview(undefined); setError(""); }} />
          {unlockSelected && swapMatches && suggestedSwaps.length === 0 && <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.noReviewedReplacement)}</p>}
          {selectedSwapReason && <p className="mt-2 text-sm text-app-muted-foreground">{fitReasonMessage(selectedSwapReason, swapSlotName)}</p>}
          </>}
          {swapPreview && <SwapReview review={swapPreview} source={{ date: swapDate, slotName: swapSlotName }} saved={savedDraft} workspaceId={workspaceId}
            fullReview={unlockSelected || swapNeedsImpactReview} disabled={savingSwap} refreshing={previewingSwap}
            repairError={retryDependentChoices ? error : undefined} onChooseDependent={unlockSelected ? undefined : chooseDependent}
            onRetryRepairs={() => { if (retryDependentChoices) void makeSwapPreview(retryDependentChoices); }}
            onBack={() => { setSwapPreview(undefined); setDependentChoices([]); setRetryDependentChoices(undefined); setError(""); }} />}
          </div>
          <OverlayActionBar
            className="week-swap-action-bar"
            label={t(strings.actions.weekSwapLabel)}
            actions={[
              { id: "preview-or-apply-swap", label: t(savingSwap ? copy.saving : swapPreview ? unlockSelected || swapNeedsImpactReview ? copy.applySwap : strings.actions.confirmSwap : strings.actions.preview), onSelect: () => void (swapPreview ? applySwap() : makeSwapPreview()), disabled: previewingSwap || savingSwap || !replacementId || Boolean(retryDependentChoices), primary: true },
              { id: "cancel-or-keep-plan", label: swapPreview ? t(strings.actions.keepPlan) : t(strings.actions.cancel), onSelect: closeSwap, disabled: savingSwap },
            ]}
          />
        </div>
      </>)}
      {error && state === "ready" && !swapDate && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-4 text-app-danger">{error}</p>}
    </section>
  );
}

interface WeekOccurrenceActions {
  savedMealEligibility?: SavedMealEligibility;
  workspaceId: string;
  mealCalendarURL?: string;
  allowMealScheduling: boolean;
  mealContext: { firstDate: string; lastDate: string; batches?: Map<string, WeekBatchAllocation>; prepMeals: Map<string, PrepMeal> };
  allowPriorities: boolean;
  onSwap: (date: string, slotName: string, unlock?: boolean) => void;
  onMove?: (source: PrepSlot, destination?: PrepSlot) => void;
  onToggleLock: (date: string, slotName: string) => void;
  onSkip: (date: string, slotName: string) => void;
}

function WeekMealArt({ workspaceId, item, className }: { workspaceId: string; item?: PlanDraft["occurrences"][number]; className: string }) {
  return <MealMediaFrame workspaceId={workspaceId} recipeId={item?.recipeId} recipeRevision={item?.recipeRevision} className={className} label={item?.recipeName ?? ""} fallbackText="" thumbnailOnly decorative />;
}

function scheduledMealURL(base: string, workspaceId: string, item: PlanOccurrence, planRevision: bigint): string | undefined {
  if (!item.recipeId || item.recipeRevision === undefined || !item.recipeName) return;
  const start = new Date(`${item.date}T12:00:00`);
  if (Number.isNaN(start.getTime())) return;
  const end = new Date(start.getTime() + 60 * 60 * 1000);
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return nutritionEventURL(base, {
    workspaceId,
    sourceEventId: `meal:${item.date}:${item.slotName ?? "meal"}:${planRevision}`,
    planRevision,
    eventKind: "meal",
    title: item.recipeName,
    notes: `Planned ${item.slotName ?? "meal"}${item.quantity ? ` · ${item.quantity} portion(s)` : ""}`,
    startAt: start.toISOString(),
    endAt: end.toISOString(),
    timezone,
    recipeId: item.recipeId,
    recipeRevision: item.recipeRevision,
  });
}

function MealOccurrence({ item, unresolved, planRevision, phone = false, board = false, onDragMeal, onDragEnd, ...actions }: {
  item: PlanOccurrence; unresolved?: PlanDraft["unresolved"][number]; planRevision: bigint; phone?: boolean; board?: boolean;
  onDragMeal?: (event: DragEvent<HTMLElement>, source: PrepSlot) => void; onDragEnd?: () => void;
} & WeekOccurrenceActions) {
  const { t } = useTranslation();
  const date = item.date;
  const slotName = item.slotName ?? "meal";
  const mealSlot = { date, slotName };
  const id = weekMealId(mealSlot);
  const canMove = Boolean(actions.onMove && item.recipeId && item.recipeRevision && !item.locked && date >= localDateString());
  const controlledLabel = userControlledSlotLabel(item);
  const open = controlledLabel === copy.openSlotHeading;
  const finding = actions.savedMealEligibility?.findings.find((entry) =>
    entry.date === date && entry.slotName === slotName && entry.recipeId === item.recipeId
    && Number(entry.recipeRevision) === (item.recipeRevision ?? 0));

  const repairLock = Boolean(finding && item.locked);
  const { firstDate, lastDate, batches } = actions.mealContext;
  const batch = batches?.get(id);
  const source = item.leftoverSourceDate && item.leftoverSourceSlot
    ? { date: item.leftoverSourceDate, slotName: item.leftoverSourceSlot } : undefined;
  const mealDayPath = (target: PrepSlot, view: "meals" | "time-cost") =>
    weekDayPath(target, firstDate, lastDate, actions.workspaceId, view);
  const recipeReturn = mealDayPath(mealSlot, "meals");
  const recipePath = !item.recipeId || !item.recipeRevision ? undefined
    : plannedRecipePath(item.recipeId, BigInt(item.recipeRevision), mealSlot, recipeReturn);
  const scheduleMealHref = actions.allowMealScheduling && actions.mealCalendarURL
    ? scheduledMealURL(actions.mealCalendarURL, actions.workspaceId, item, planRevision) : undefined;
  const namedSlot = (target: PrepSlot) => t(copy.namedAllocationSlot, {
    day: formatWeekday(target.date), slot: mealSlotLabel(target.slotName),
  });
  const portions = (amount: string) => t(Number(amount) === 1 ? copy.portionOne : copy.portionOther, { amount });
  const description = <>
    <span className="week-meal-slot">{mealSlotLabel(slotName)}</span>
    <strong>{item.recipeName || t(controlledLabel ?? copy.recipeUnselected)}</strong>
    {!controlledLabel && <span className="week-meal-meta">{batch
      ? t(batch.ownPortions ? copy.batchAllocation : copy.plannedBatch, { yield: portions(batch.yield), amount: batch.ownPortions, slot: mealSlotLabel(slotName) })
      : <>
        {item.quantity ? portions(item.quantity) : t(copy.unknownPortions)}
        {item.householdQuantity && item.householdQuantity !== item.quantity && <> · {t(strings.household.amount, { amount: item.householdQuantity })}</>}
        {!source && item.leftoverSourceDate && <> · {t(copy.leftoversFrom, { date: formatShortDate(item.leftoverSourceDate) })}</>}
      </>}
    </span>}
    {(item.locked || open || (!item.recipeId && !controlledLabel)) && <span className={`week-meal-status${item.locked ? " is-locked" : ""}`}>{t(item.locked ? copy.locked : open ? copy.openSlot : copy.chooseMeal)}</span>}
  </>;
  const review = finding ? <span className="week-meal-review">
          <strong>{t(savedPlanFindingStatusKey(finding.status))}</strong>
          {finding.reasons.map((reason, index) => <span key={`${reason.code}:${index}`}>{savedPlanReasonText(t, reason)}</span>)}
        </span> : unresolved && <span className="week-meal-review" role="status"><strong>{t(copy.eligibilityReview)}</strong><span>{unresolvedMessage(unresolved)}</span></span>;
  const mealActions = <div className="week-meal-actions">
        {scheduleMealHref && <a href={scheduleMealHref} target="_blank" rel="noreferrer">{t(strings.mealCalendar.scheduleMeal)}</a>}
        {recipePath && <Link data-testid={selectors.weekMeal.openRecipe({ recipe: item.recipeId })} to={recipePath}>{t(strings.weekPrep.openRecipe)}</Link>}
        <Link to={exploreSlotPath(date, slotName, planRevision, item.recipeId)}>{t(unresolved || finding ? copy.reviewOptions : copy.exploreOptions)}</Link>
        {item.recipeId && <button type="button" onClick={() => actions.onSwap(date, slotName, repairLock)}>{t(repairLock ? copy.unlockAndReview : copy.swapMeal)}</button>}
        {canMove && <button type="button" onClick={() => actions.onMove?.(mealSlot)}>{t(strings.mealMove.title)}</button>}
        {!open && item.recipeId && <button type="button" onClick={() => actions.onToggleLock(date, slotName)}>{t(item.locked ? copy.unlock : copy.lock)}</button>}
        {item.recipeId && <button type="button" onClick={() => actions.onSkip(date, slotName)}>{t(copy.skip)}</button>}
        {actions.allowPriorities && date >= localDateString() && isFlexibleMeal(item) &&
          <Link className="week-meal-priorities" to={mealPrioritiesPath({ date, slotName })}
            aria-label={t(strings.kitchenPreferences.setNamedMealPriorities, { slot: mealSlotLabel(slotName), date: formatLongDate(date) })}>
            {t(strings.kitchenPreferences.setMealPriorities)}
          </Link>}
      </div>;
  const allocationLinks = (batch || source) && <ul className="week-allocation-links">
    {source && <li><Link to={mealDayPath(source, "meals")}>
      <ArrowDownRight aria-hidden="true" />{t(copy.batchFrom, { meal: namedSlot(source) })}
    </Link></li>}
    {batch?.laterMeals.map((target) => <li key={weekMealId(target)}><Link to={mealDayPath(target, "meals")}>
      <ArrowDownRight aria-hidden="true" />
      {t(target.portions ? copy.batchReservedFor : copy.batchFor, { amount: target.portions, meal: namedSlot(target) })}
    </Link></li>)}
  </ul>;
  const allocations = batch && batch.laterMeals.length > 1 ? <details className="week-more-allocations">
    <summary><ChevronDown aria-hidden="true" />{t(copy.batchReservedMeals, { countText: formatNumber(batch.laterMeals.length) })}</summary>
    {allocationLinks}
  </details> : allocationLinks;
  const handoffs = batch && <div className="week-allocation-handoffs">
    <Link to={mealDayPath(mealSlot, "time-cost")}><CookingPot aria-hidden="true" />{t(copy.viewPreparation)}</Link>
    <Link to={groceriesPath(actions.workspaceId, date, date)}><ShoppingBasket aria-hidden="true" />{t(copy.reviewGroceries)}</Link>
  </div>;

  return <>
    {/* The Move meal button provides the keyboard and touch path. */}
    {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
    <article id={id} tabIndex={-1} draggable={canMove && Boolean(onDragMeal)}
      onDragStart={canMove && onDragMeal ? (event) => onDragMeal(event, mealSlot) : undefined} onDragEnd={onDragEnd}
      className={`week-meal-card${item.locked ? " is-locked" : ""}${batch ? " has-batch-allocation" : ""}`} data-week-occurrence="">
      {(!board || item.recipeId) && <WeekMealArt workspaceId={actions.workspaceId} item={item} className="week-meal-art" />}
      {phone || board ? <details className="week-meal-disclosure">
        <summary data-testid={selectors.weekMeal.disclosure({ recipe: item.recipeId })}><span className="week-meal-copy">{description}</span><ChevronDown aria-hidden="true" /></summary>
        {mealActions}
      </details> : <div className="week-meal-copy">{description}</div>}
      {allocations}
      {review}
      {!phone && !board && mealActions}
      {!phone && handoffs}
    </article>
    {phone && handoffs}
  </>;
}

function WeekBoard({ dates, slotNames, occurrences, unresolved, prep, ...actions }: {
  prep?: PrepWorkload;
  dates: string[];
  slotNames: string[];
  occurrences: PlanDraft["occurrences"];
  unresolved: PlanDraft["unresolved"];
  planRevision: bigint;
} & WeekOccurrenceActions) {
  const { t } = useTranslation();
  const [dragSource, setDragSource] = useState<PrepSlot>();
  const [dragDestination, setDragDestination] = useState<PrepSlot>();
  const endDrag = () => { setDragSource(undefined); setDragDestination(undefined); };
  const startDrag = (event: DragEvent<HTMLElement>, source: PrepSlot) => {
    if (event.target instanceof Element && event.target.closest("a, button, input, select")) {
      event.preventDefault();
      return;
    }
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("application/vnd.nooch.meal-slot", weekMealId(source));
    setDragSource(source);
  };
  const slots = slotNames.length ? slotNames : ["dinner"];
  return (
    <div className="week-board" style={{ gridTemplateRows: `auto repeat(${slots.length}, minmax(140px, auto))` }}>
      <div className="week-board-labels" aria-hidden="true">
        <CookingPot size={16} />
        {slots.map(slot => <span key={slot}>{mealSlotLabel(slot)}</span>)}
      </div>
      <ol aria-label={t(copy.board)}>
      {dates.map((date) => <li key={date} className="week-board-day" aria-current={date === localDateString() ? "date" : undefined}>
        <h3 className="sr-only"><time dateTime={date}>{formatDateHeading(date)}</time></h3>
        <div className="week-board-time">
          {prep?.days.filter(day => day.date === date && day.activeMinutes > 0).map(day =>
            <Link key={date} to={weekDayPath({ date, slotName: day.meals[0]?.slotName ?? "dinner" }, actions.mealContext.firstDate, actions.mealContext.lastDate, actions.workspaceId, "time-cost")}>
              {t(strings.recipe.activeMinutes, { minutes: formatNumber(day.activeMinutes) })}
            </Link>)}
        </div>
        <div className="week-board-meals">
          {slots.map((slot) => {
            const item = occurrences.find((occurrence) => occurrence.date === date && (occurrence.slotName ?? "meal") === slot);
            const unresolvedItem = unresolved.find((entry) => entry.date === date && (entry.slotName ? entry.slotName === slot : item ? entry.candidateIds?.includes(item.recipeId) : slot === slots[0]));
            const destination = { date, slotName: slot };
            const dropReady = dragSource && !sameMealSlot(dragSource, destination) && !item?.locked && date >= localDateString();
            // The Move meal action supplies the keyboard and touch path.
            // eslint-disable-next-line jsx-a11y/no-static-element-interactions
            return <div key={slot} className="week-board-slot"
              data-meal-drop-ready={dropReady && dragDestination && sameMealSlot(dragDestination, destination) || undefined}
              onDragOver={dropReady ? (event) => {
                event.preventDefault();
                event.dataTransfer.dropEffect = "move";
                if (!dragDestination || !sameMealSlot(dragDestination, destination)) setDragDestination(destination);
              } : undefined}
              onDragLeave={() => { if (dragDestination && sameMealSlot(dragDestination, destination)) setDragDestination(undefined); }}
              onDrop={dropReady ? (event) => {
                event.preventDefault();
                actions.onMove?.(dragSource, destination);
                endDrag();
              } : undefined}
            >{item ? <MealOccurrence item={item} unresolved={unresolvedItem} board onDragMeal={startDrag} onDragEnd={endDrag} {...actions} /> : <div className="week-no-occurrence"><strong>{mealSlotLabel(slot)}</strong><span>{unresolvedItem ? unresolvedMessage(unresolvedItem) : t(copy.noMealChosen)}</span><Link to={exploreSlotPath(date, slot, actions.planRevision, "")}>{t(copy.exploreSlot, { slot: mealSlotLabel(slot) })}</Link></div>}</div>;
          })}
        </div>
      </li>)}
      </ol>
    </div>
  );
}

function WeekAgenda({ dates, occurrences, unresolved, selectedDate, supplements, catalog, planRevision, phone, showDate, ...actions }: {
  dates: string[];
  occurrences: PlanDraft["occurrences"];
  unresolved: PlanDraft["unresolved"];
  selectedDate: string;
  supplements: SupplementSchedule[];
  catalog: CatalogRevision[];
  planRevision: bigint;
  phone: boolean;
  showDate: boolean;
} & WeekOccurrenceActions) {
  const { t } = useTranslation();
  return (
    <ol className="week-phone-agenda" aria-label={t(copy.agenda)}>
      {dates.map((date) => {
        const items = occurrences.filter((occurrence) => occurrence.date === date).sort((a, b) => slotOrder(a.slotName ?? "meal") - slotOrder(b.slotName ?? "meal"));
        const unresolvedItems = unresolved.filter((entry) => entry.date === date);
        const unresolvedItem = unresolvedItems[0];
        const unassignedWarnings = unresolvedItems.filter((entry) => !items.some((item) => entry.slotName ? entry.slotName === (item.slotName ?? "meal") : entry.candidateIds?.includes(item.recipeId)));
        const assignedCount = items.filter((item) => Boolean(item.recipeId)).length;
        const openCount = items.filter((item) => userControlledSlotLabel(item) === copy.openSlotHeading).length;
        const socialCount = items.filter((item) => userControlledSlotLabel(item) === copy.socialMealHeading).length;
        const toChooseCount = items.length - assignedCount - openCount - socialCount;
        const scheduled = supplements.filter((item) => scheduleAppliesOnLocalDate(item, date));
        return <li key={date} className={selectedDate === date ? "is-selected" : ""}>
          <header className={showDate ? undefined : "week-agenda-day-meta"}>{showDate && <time dateTime={date}>{formatLongDate(date)}</time>}<div className="week-day-heading-meta"><span className={`week-day-count${assignedCount === items.length && assignedCount ? " is-assigned-only" : ""}`}>{items.length ? [
            t(copy.dayAssigned, { countText: formatNumber(assignedCount) }),
            openCount && t(copy.dayOpen, { countText: formatNumber(openCount) }),
            socialCount && t(copy.daySocial, { count: socialCount, countText: formatNumber(socialCount) }),
            toChooseCount && t(copy.dayToChoose, { countText: formatNumber(toChooseCount) }),
          ].filter(Boolean).join(" · ") : t(unresolvedItem ? copy.needsChoice : copy.noSavedMeals)}</span><span className={showDate ? "week-day-full-day" : "sr-only"}>{t(copy.fullDay)}</span></div></header>
          {items.length ? <div className="week-agenda-meals">{items.map((item) => <MealOccurrence key={`${date}-${item.slotName}`} item={item} unresolved={unresolvedItems.find((entry) => entry.slotName ? entry.slotName === (item.slotName ?? "meal") : entry.candidateIds?.includes(item.recipeId))} planRevision={planRevision} phone={phone} {...actions} />)}</div> : unresolvedItems.length ? <div className="week-unresolved-day-list">{unresolvedItems.map((entry) => { const slot = entry.slotName || "dinner"; return <p key={`${entry.date}-${slot}-${entry.code}`}>{t(copy.warningLine, { subject: entry.slotName ? mealSlotLabel(entry.slotName) : t(copy.needsChoice), message: unresolvedMessage(entry) })} <Link to={exploreSlotPath(date, slot, planRevision, entry.candidateIds?.[0] ?? "")}>{t(copy.exploreSlot, { slot: mealSlotLabel(slot) })}</Link></p>; })}</div> : <p>{t(copy.noMealForDate)} <Link to={exploreSlotPath(date, "dinner", planRevision, "")}>{t(copy.exploreSlot, { slot: mealSlotLabel("dinner") })}</Link></p>}
          {items.length > 0 && unassignedWarnings.map((entry) => { const slot = entry.slotName || "dinner"; return <p key={`${entry.date}-${slot}-${entry.code}`} className="week-unresolved-day-warning">{t(copy.warningLine, { subject: entry.slotName ? mealSlotLabel(entry.slotName) : t(copy.needsReview), message: unresolvedMessage(entry) })} <Link to={exploreSlotPath(date, slot, planRevision, entry.candidateIds?.[0] ?? "")}>{t(copy.exploreSlot, { slot: mealSlotLabel(slot) })}</Link></p>; })}
          {(!phone || scheduled.length > 0) && <section className="week-agenda-supplements" aria-label={t(copy.supplementSchedule, { date: formatLongDate(date) })}>
            <header><strong>{t(copy.supplements)}</strong><span>{t(copy.optional)}</span></header>
            {scheduled.length ? scheduled.map((item) => <p key={`${item.id}:${item.revision}`}>{scheduledSupplementNutrients(item, catalog).map((contribution, index) => <span key={`${contribution.nutrientId}:${index}`}>{index > 0 ? "; " : ""}{t(copy.supplementDose, {
                  product: contribution.productName, dose: item.dose, unit: item.doseUnit, contribution: supplementContribution(contribution),
                })}</span>)}{Boolean(item.localTimes.length) && <> · {formatList(item.localTimes)}</>}</p>) : <p>{t(copy.noSupplements)}</p>}
            <small>{t(copy.scheduleOnly)}</small>
          </section>}
        </li>;
      })}
    </ol>
  );
}

function isStalePlanConflict(err: unknown) {
  if (err instanceof ConnectError && err.code === Code.Aborted) return true;
  const isStaleText = (value: unknown) => typeof value === "string" && /aborted|stale|changed elsewhere|revision/i.test(value);
  if (typeof err !== "object" || err === null) return isStaleText(err);
  return ("message" in err && isStaleText(err.message)) || ("code" in err && isStaleText(err.code));
}

function mergeWeekDraft(base: PlanDraft, mine: PlanDraft, latest: PlanDraft): { draft: PlanDraft; conflicts: string[] } {
  const conflicts: string[] = [];
  const equal = <T,>(a: T | undefined, b: T | undefined) => JSON.stringify(a) === JSON.stringify(b);
  function reconcile<T>(
    original: T[], local: T[], remote: T[], keyOf: (item: T) => string,
    labelOf: (key: string) => string,
  ) {
    const baseMap = new Map(original.map((item) => [keyOf(item), item]));
    const mineMap = new Map(local.map((item) => [keyOf(item), item]));
    const latestMap = new Map(remote.map((item) => [keyOf(item), item]));
    const keys = new Set([...baseMap.keys(), ...mineMap.keys(), ...latestMap.keys()]);
    const values: T[] = [];
    for (const key of keys) {
      const before = baseMap.get(key), localValue = mineMap.get(key), latestValue = latestMap.get(key);
      const localChanged = !equal(before, localValue), remoteChanged = !equal(before, latestValue);
      if (localChanged && remoteChanged && !equal(localValue, latestValue)) {
        conflicts.push(labelOf(key));
        continue;
      }
      const selected = localChanged ? localValue : latestValue;
      if (selected !== undefined) values.push(selected);
    }
    return values;
  }
  const occurrences = reconcile(base.occurrences, mine.occurrences, latest.occurrences,
    (item) => `${item.date}|${item.slotName ?? "meal"}`,
    (key) => {
      const [date = "", slot = "meal"] = key.split("|", 2);
      return `${reviewDate(date)} · ${mealSlotLabel(slot)}`;
    });
  const unresolved = reconcile(base.unresolved, mine.unresolved, latest.unresolved,
    (item) => `${item.date}|${item.code}`,
    (key) => {
      const [date = "", code = ""] = key.split("|", 2);
      return `${reviewDate(date)} · ${code}`;
    });
  return { draft: { ...latest, occurrences, unresolved, checkoutBudget: mine.checkoutBudget }, conflicts };
}

function AppliedMealChanges({ changes, swapDraft }: { changes: WeekChange[]; swapDraft?: PlanDraft }) {
  const { t } = useTranslation();
  return <ul>{changes.map(({ date, slotName, label }, index) => {
    const firstInSlot = changes.findIndex((change) => change.date === date && change.slotName === slotName) === index;
    const meal = firstInSlot && swapDraft?.occurrences.find((item) => item.date === date && (item.slotName ?? "meal") === slotName);
    const prep = meal && swapDraft?.prep?.days.find((day) => day.date === date);
    const tasks = prep ? prep.tasks?.filter((task) => task.slotName === slotName) : undefined;
    const portions = meal && (meal.householdQuantity || meal.quantity);
    const facts = [
      portions && t(portions === "1" ? copy.portionOne : copy.portionOther, { amount: portions }),
      tasks?.length && t(strings.recipe.activeMinutes, { minutes: formatNumber(tasks.reduce((total, task) => total + task.activeMinutes, 0)) }),
    ].filter(Boolean);
    return <li key={`${date}:${label}`}>{label}{facts.length > 0 && <small>{facts.join(" · ")}</small>}</li>;
  })}</ul>;
}

function ChangeList({ changes, empty }: { changes: WeekChange[]; empty: string }) {
  return changes.length ? <ul>{changes.map(({ date, label }) => <li key={`${date}:${label}`}>{label}</li>)}</ul> : <p>{empty}</p>;
}

function WeekReview({ draft, saved }: { draft: PlanDraft; saved?: PlanDraft }) {
  const { t } = useTranslation();
  const changes = describeWeekChanges(saved, draft);
  const unresolved = draft.unresolved;
  return <section aria-label={t(copy.reviewRegion)} data-testid={selectors.weekActions.review} className="rounded-lg border border-app-accent bg-app-surface-muted p-4">
    <h2 className="font-semibold text-app-foreground">{t(copy.reviewHeading)}</h2>
    <p className="mt-1 text-sm text-app-foreground">{t(copy.reviewHelp)}</p>
    <p className="mt-1 text-sm text-app-foreground">{changes.length === 0 ? t(copy.noPlanChanges) : t(changes.length === 1 ? copy.onePlanChange : copy.manyPlanChanges, { countText: formatNumber(changes.length) })} {unresolved.length > 0 && t(unresolved.length === 1 ? copy.oneUnresolvedDate : copy.manyUnresolvedDates, { countText: formatNumber(unresolved.length) })}</p>
    <details className="mt-2 text-sm text-app-foreground"><summary className="cursor-pointer font-medium">{t(copy.fullReview)}</summary>
      <ul className="mt-2 list-disc space-y-1 pl-5">{changes.map(({ date, label }) => <li key={`${date}:${label}`}>{label}</li>)}{unresolved.map((item) => <li key={`${item.date}-${item.slotName ?? ""}-${item.code}`}>{t(copy.warningLine, { subject: item.slotName ? `${reviewDate(item.date)} · ${mealSlotLabel(item.slotName)}` : reviewDate(item.date), message: unresolvedMessage(item) })}</li>)}{changes.length === 0 && unresolved.length === 0 && <li>{t(copy.noChanges)}</li>}</ul>
    </details>
  </section>;
}
