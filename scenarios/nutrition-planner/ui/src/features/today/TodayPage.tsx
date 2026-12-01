import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowRight, CalendarDays, Clock3, ListChecks, ShoppingBasket } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";

import { applyPlan, exploreRecipes, generatePlan, getPlan, previewSwap, type ExploreFitReason, type ExploreRecipe, type PlanDraft, type PlanOccurrence } from "../../api/planning";
import { mealFromSwapChanges, type PreferenceMeal } from "../../api/preferences";
import { MealDeviationFeedback, SwapFeedback } from "../preferences/MealFeedback";
import { setMealIntake } from "../../api/nutrition";
import { CoverageTable, NutritionScopeTabs, SwapNutrition } from "../nutrition/CoverageTable";
import { scopeDescriptions, type NutritionScope } from "../nutrition/nutrients";
import { PlanNutritionReview } from "../nutrition/PlanNutritionReview";
import { useCoverage } from "../nutrition/useCoverage";
import { listCatalogRevisions, type CatalogRevision } from "../../api/catalog";
import { getRecipe } from "../../api/recipes";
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
import { connectionFailed, isOnline, normalizeQuantity, useActualDrafts, type PortionDraft } from "../offline/actualDrafts";
import { recordedPortion, summarizePortionDraft, validatePortionDraft } from "../offline/revalidateActualDrafts";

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
  const [hasSavedPlan, setHasSavedPlan] = useState(false);
  const [staleToday, setStaleToday] = useState(false);
  const [latestToday, setLatestToday] = useState<{ draft: PlanDraft; hasPlan: boolean }>();
  const [staleSwapReplacement, setStaleSwapReplacement] = useState("");
  const [refreshingSwap, setRefreshingSwap] = useState(false);
  const [weekDraft, setWeekDraft] = useState<PlanDraft>();
  const [weekReadState, setWeekReadState] = useState<"loading" | "ready" | "error">("loading");
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [error, setError] = useState("");
  const [workspaceId, setWorkspaceId] = useState("");
  const [action, setAction] = useState<"idle" | "saving" | "saved">("idle");
  const [hasDraft, setHasDraft] = useState(false);
  const [selectedOccurrenceKey, setSelectedOccurrenceKey] = useState("");
  const [intakeBusy, setIntakeBusy] = useState(false);
  const [intakeRefresh, setIntakeRefresh] = useState(0);
  const [nutritionScope, setNutritionScope] = useState<NutritionScope>("planned");
  const [swapCandidates, setSwapCandidates] = useState<ExploreRecipe[]>([]);
  const [swapBlockingReasons, setSwapBlockingReasons] = useState<ExploreFitReason[]>([]);
  const [supplements, setSupplements] = useState<SupplementSchedule[]>([]);
  const [catalog, setCatalog] = useState<CatalogRevision[]>([]);
  const [supplementState, setSupplementState] = useState<"loading" | "ready" | "error">("loading");
  const [swapOpen, setSwapOpen] = useState(false);
  const [replacementId, setReplacementId] = useState("");
  const [swapReason, setSwapReason] = useState("");
  const [swapReasonInsights, setSwapReasonInsights] = useState<Record<string, Awaited<ReturnType<typeof previewSwap>> | "loading" | "unavailable">>({});
  const swapReviewEpoch = useRef(0);
  const latestSwapPreview = useRef(0);
  const [swapFeedback, setSwapFeedback] = useState<PreferenceMeal>();
  const [swapPreview, setSwapPreview] = useState<Awaited<ReturnType<typeof previewSwap>>>();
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
  const coverage = useCoverage(workspaceId, todayLocal, todayLocal, draft, intakeRefresh, state === "ready");
  const daily = coverage.days[0];
  const intake = daily?.mealIntakes.find((item) => item.slotName === (occurrence?.slotName ?? "meal"));
  const intakeDrafts = useActualDrafts(workspaceId, "portion");
  const hasPendingPortion = intakeDrafts.drafts.some((item) => item.date === occurrence?.date && item.slotName === (occurrence.slotName ?? "meal"));
  const canLog = Boolean(draft && draft === savedDraft && hasSavedPlan && occurrence?.recipeId && occurrence.recipeRevision && occurrence.quantity && /^\d+(\.\d+)?$/.test(occurrence.quantity) && Number(occurrence.quantity) > 0 && (!intake || intake.recipeId === occurrence.recipeId && intake.recipeRevision === BigInt(occurrence.recipeRevision)));
  const selectedCoverage = daily?.[nutritionScope];

  const swapReasonTerms: Record<string, string[]> = {
    "Something different (saved-text match)": ["different", "variety", "new", "change"],
  };
  const previewReasons = ["Less effort", "Lower cost", "Missing ingredients"];
  const swapReasonOptions = ["Something different (saved-text match)", ...previewReasons];
  const rankedSwapCandidates = [...swapCandidates].sort((left, right) => {
    const insightScore = (candidate: ExploreRecipe): number | undefined => {
      const insight = swapReasonInsights[candidate.recipeId];
      if (!insight || insight === "loading" || insight === "unavailable") return undefined;
      if (swapReason === "Less effort") {
        const days = insight.preview.prepChanges ?? [];
        if (!days.length || days.some(({ before, after }) => before.unknownMeals > 0 || after.unknownMeals > 0)) return undefined;
        return days.reduce((delta, { before, after }) => delta + after.activeMinutes - before.activeMinutes, 0);
      }
      const lines = insight.preview.shoppingChanges ?? [];
      if (swapReason === "Missing ingredients") {
        const knownShortages = lines.map((change) => change.after?.missing).filter((value): value is string => Boolean(value && /^\s*\d+(?:\.\d+)?\b/.test(value)));
        if (knownShortages.length === 0) return undefined;
        return knownShortages.filter((value) => Number.parseFloat(value) > 0).length;
      }
      if (swapReason === "Lower cost") {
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
      if (!swapReason) return 0;
      const evidence = `${candidate.name} ${candidate.summary} ${candidate.fitReasons.map((reason) => reason.message).join(" ")}`.toLocaleLowerCase();
      return (swapReasonTerms[swapReason] ?? []).reduce((count, term) => count + Number(evidence.includes(term)), 0);
    };
    if (previewReasons.includes(swapReason)) {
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
  const swapNeedsImpactReview = Boolean(swapPreview && (targetImpactNotReported || (swapPreview.preview.nutritionChanges?.length ?? 0) > 0 || occurrence?.locked || (swapPreview.affectedDates?.length ?? 0) > 1 || (swapPreview.preview.shoppingChanges?.length ?? 0) > 0 || (swapPreview.preview.relatedOccurrences?.length ?? 0) > 0 || (swapPreview.preview.preparedBatchImpacts?.length ?? 0) > 0));
  const swapShoppingChanges = swapPreview?.preview.shoppingChanges ?? [];
  const closeSwap = useCallback(() => { swapReviewEpoch.current++; setSwapOpen(false); setSwapPreview(undefined); }, []);

  useDialogFocusTrap(swapOpen, closeSwap, "[role=\"dialog\"]");

  useEffect(() => {
    let mounted = true;
    const today = localDateString();
    void ensureWorkspace().then(async (workspace) => {
      if (mounted) setWorkspaceId(workspace.id);
      void Promise.all([listSupplementSchedules(workspace.id), listCatalogRevisions(workspace.id).catch(() => [])]).then(([items, revisions]) => {
        if (mounted) { setSupplements(items); setCatalog(revisions); setSupplementState("ready"); }
      }).catch(() => { if (mounted) setSupplementState("error"); });
      const [result, week] = await Promise.all([
        getPlan({ workspaceId: workspace.id, fromDate: today, toDate: today }),
        getPlan({ workspaceId: workspace.id, fromDate: today, toDate: addLocalDays(today, 6) }).catch(() => undefined),
      ]);
      if (mounted) {
        setDraft(result.draft);
        setSavedDraft(result.draft);
        setHasSavedPlan(result.hasPlan);
        setSelectedOccurrenceKey(occurrenceKey(focusMeal(result.draft.occurrences)));
        setHasDraft(result.hasPlan);
        if (week) { setWeekDraft(week.draft); setWeekReadState("ready"); } else setWeekReadState("error");
        setState("ready");
      }
    }).catch((err: unknown) => {
      if (mounted) { setError(err instanceof Error ? err.message : "Unable to load today’s plan."); setState("error"); }
    });
    return () => { mounted = false; };
  }, []);

  async function makeTodayDraft(baseDraft = savedDraft) {
    if (!workspaceId) return;
    const today = localDateString();
    try {
      setError("");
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
      setError(err instanceof Error ? err.message : "Unable to draft today’s plan.");
    }
  }

  async function savePlan() {
    if (!draft || !workspaceId) return;
    setAction("saving");
    try { const saved = await applyPlan({ workspaceId, expectedRevision: draft.currentRevision, draft }); const next = { ...draft, inputReferences: saved.inputReferences ?? draft.inputReferences, currentRevision: saved.revision }; setDraft(next); setSavedDraft(next); setHasSavedPlan(true); setHasDraft(true); setAction("saved"); setStaleToday(false); setLatestToday(undefined); }
    catch (err) { setError(err instanceof Error ? err.message : "Unable to save today’s plan."); if (isStalePlanConflict(err)) setStaleToday(true); setAction("idle"); }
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
    if (!workspaceId || !occurrence || !draft || intakeBusy || hasPendingPortion) return;
    if (undo ? !intake : !canLog || !occurrence.recipeId || !occurrence.recipeRevision) return;
    const eaten = normalizeQuantity(quantity);
    const remaining = normalizeQuantity(remainingQuantity);
    if (!eaten || eaten === "0" || !remaining) {
      setError(t(strings.actualDrafts.invalidPortion));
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
    setError("");
    if (!isOnline()) {
      intakeDrafts.save(entry);
      return;
    }
    setIntakeBusy(true);
    try {
      await confirmPortion(entry, false);
    } catch (err) {
      if (connectionFailed(err)) intakeDrafts.save({ ...entry, receiptUnconfirmed: true });
      else setError(err instanceof Error ? err.message : undo ? "Unable to undo the recorded portion." : "Unable to record this portion.");
    }
    finally { setIntakeBusy(false); }
  }

  async function openSwap() {
    if (!workspaceId) return;
    const epoch = ++swapReviewEpoch.current;
    try {
      setError("");
      const available = await exploreRecipes(workspaceId, occurrence?.date, occurrence?.slotName);
      if (epoch !== swapReviewEpoch.current) return;
      setSwapCandidates(available.candidates.filter((recipe) => recipe.recipeId !== occurrence?.recipeId).slice(0, 4));
      setSwapBlockingReasons(available.blockingReasons ?? []);
      setReplacementId(""); setSwapReason(""); setSwapReasonInsights({}); setSwapPreview(undefined); setSwapOpen(true);
    } catch (err) { setError(err instanceof Error ? err.message : "Unable to load replacement meals."); }
  }

  async function makeSwapPreview(recipeId = replacementId) {
    if (!draft || !workspaceId || !occurrence || !recipeId) return;
    const epoch = swapReviewEpoch.current;
    const request = ++latestSwapPreview.current;
    try {
      setError("");
      const preview = await previewSwap({ workspaceId, expectedRevision: draft.currentRevision, date: occurrence.date, slotName: occurrence.slotName ?? "meal", replacementRecipeId: recipeId });
      if (epoch !== swapReviewEpoch.current || request !== latestSwapPreview.current) return;
      setSwapPreview(preview);
      setSwapReasonInsights((current) => ({ ...current, [recipeId]: preview }));
    }
    catch (err) {
      if (epoch === swapReviewEpoch.current && request === latestSwapPreview.current) setError(err instanceof Error ? err.message : "Unable to preview this swap.");
    }
  }

  async function chooseSwapReason(reason: string) {
    const nextReason = swapReason === reason ? "" : reason;
    setSwapReason(nextReason);
    if (!previewReasons.includes(nextReason) || !draft || !workspaceId || !occurrence) return;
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
      const next = { ...swapPreview.preview.draft, inputReferences: applied.inputReferences ?? swapPreview.preview.draft.inputReferences, currentRevision: applied.revision };
      if (occurrence) {
        const original = mealFromSwapChanges(swapPreview.preview.changes, occurrence.date, occurrence.slotName ?? "meal", occurrence);
        if (original?.recipeId && original.recipeId !== replacementId) setSwapFeedback(original);
      }
      setDraft(next); setSavedDraft(next); setHasSavedPlan(true); setSwapOpen(false); setSwapPreview(undefined); setStaleToday(false); setLatestToday(undefined);
    } catch (err) { setError(err instanceof Error ? err.message : "Unable to apply this swap."); if (isStalePlanConflict(err)) { setDraft(swapPreview.preview.draft); setStaleSwapReplacement(replacementId); setStaleToday(true); setSwapOpen(false); setSwapPreview(undefined); } }
  }

  async function reviewLatestToday() {
    if (!workspaceId) return;
    try { const today = localDateString(); setLatestToday(await getPlan({ workspaceId, fromDate: today, toDate: today })); }
    catch (err) { setError(err instanceof Error ? err.message : "Unable to load the latest saved day."); }
  }

  function useLatestToday() {
    if (!latestToday) return;
    setDraft(latestToday.draft); setSavedDraft(latestToday.draft); setHasDraft(latestToday.hasPlan); setHasSavedPlan(latestToday.hasPlan); setStaleToday(false); setLatestToday(undefined); setError("");
  }

  async function refreshStaleSwap() {
    if (!draft || !workspaceId || !occurrence || !staleSwapReplacement) return;
    setRefreshingSwap(true);
    try {
      const preview = await previewSwap({ workspaceId, expectedRevision: draft.currentRevision, date: occurrence.date, slotName: occurrence.slotName ?? "meal", replacementRecipeId: staleSwapReplacement });
      setSwapPreview(preview); setReplacementId(staleSwapReplacement); setSwapOpen(true); setStaleSwapReplacement(""); setError("");
    } catch (err) { setError(err instanceof Error ? err.message : "Unable to refresh the swap review."); }
    finally { setRefreshingSwap(false); }
  }

  async function openRecipe(target = occurrence) {
    if (!workspaceId || !target?.recipeId) return;
    if (target.recipeRevision && target.recipeRevision > 0) {
      navigate(`/recipes/${encodeURIComponent(target.recipeId)}/revisions/${target.recipeRevision}`);
      return;
    }
    try { setError(""); const recipe = await getRecipe(workspaceId, target.recipeId); navigate(`/recipes/${encodeURIComponent(recipe.id)}/revisions/${recipe.revision.toString()}`); }
    catch (err) { setError(err instanceof Error ? err.message : "Unable to load this recipe."); }
  }

  function startCookingForOccurrence(target = occurrence) {
    if (!target?.recipeId) return;
    if (!target.recipeRevision || target.recipeRevision < 1) {
      setError("This planned meal has no pinned recipe revision, so cooking cannot be started safely.");
      return;
    }
    setError("");
    const selectedPrep = draft?.prep?.days.find((day) => day.date === target.date)?.meals.find((meal) => meal.slotName === (target.slotName ?? "meal"));
    const plannedPrep = selectedPrep ?? (target.householdQuantity ? {
      slotName: target.slotName ?? "meal", recipeName: target.recipeName, recipeId: target.recipeId, revision: target.recipeRevision,
      householdPortions: target.householdQuantity,
    } : undefined);
    navigate(plannedPrep ? prepRecipePath(plannedPrep, { date: target.date, slotName: target.slotName ?? "meal" }, "/today")
      : `/recipes/${encodeURIComponent(target.recipeId)}/revisions/${target.recipeRevision}`);
  }

  return (
    <section data-testid={selectors.pages.today} aria-labelledby="today-heading" className="today-page flex flex-col gap-6">
      <header className={state === "ready" && occurrence?.recipeId ? "sr-only" : "today-page-heading"}>
        <p>Today · {formatTodayDate(localDateString())}</p>
        <h1 id="today-heading">Your day</h1>
      </header>
      {state === "loading" && <p role="status" className="rounded border border-app-border bg-app-surface p-5 text-app-muted-foreground">Loading today’s plan…</p>}
      {state === "error" && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-5 text-app-danger">{error}</p>}
      {state === "ready" && error && <p role="alert" className="rounded border border-app-danger bg-app-surface-muted p-4 text-app-danger">{error}</p>}
      <ActualDraftReview title={t(strings.actualDrafts.portionTitle)} {...intakeDrafts} summarize={summarizePortionDraft}
        validate={validatePortionDraft} confirm={confirmPortion} onAlreadyRecorded={() => setIntakeRefresh((current) => current + 1)} />
      {state === "ready" && staleToday && <section className="today-stale-review" aria-label="Stale day review">
        <h2>Today changed while you were reviewing</h2>
        <p>Your local draft remains here. Review the latest saved day before choosing how to continue.</p>
        {!latestToday && <button type="button" className="today-primary-action" onClick={() => void reviewLatestToday()}>Review latest day</button>}
        {latestToday && <>
          <div className="today-stale-diffs"><div><h3>Saved changes</h3><TodayChangeList changes={describeTodayChanges(savedDraft, latestToday.draft)} empty="The saved day’s occurrences are unchanged; only its revision moved." /></div><div><h3>Your draft</h3><TodayChangeList changes={describeTodayChanges(savedDraft, draft)} empty="No local occurrence changes." /></div></div>
          <div className="today-hero-actions"><button type="button" className="today-primary-action" onClick={useLatestToday}>Use latest saved day</button><button type="button" className="today-secondary-action" onClick={() => { setSavedDraft(latestToday.draft); setHasSavedPlan(latestToday.hasPlan); void makeTodayDraft(latestToday.draft); }}>Replan from latest day</button></div>
        </>}
      </section>}
      {state === "ready" && draft && hasSavedPlan && !staleToday && todayChanges.length > 0 && <section className="today-stale-review" aria-label="Review today’s changes"><h2>Review today’s changes</h2><TodayChangeList changes={todayChanges} empty="No changes." /></section>}
      {state === "ready" && staleSwapReplacement && !staleToday && <section className="today-stale-review" aria-label="Swap needs fresh review"><h2>Refresh the swap review</h2><p>The day is based on the latest saved revision. Recheck the replacement and its effects before applying it.</p><button type="button" className="today-primary-action" disabled={refreshingSwap} onClick={() => void refreshStaleSwap()}>{refreshingSwap ? "Refreshing…" : "Refresh swap review"}</button><button type="button" className="today-secondary-action" onClick={() => { setStaleSwapReplacement(""); if (savedDraft) setDraft(savedDraft); }}>Discard local draft</button></section>}
      {state === "ready" && hasDraft && draft && (
        <article className="today-hero" aria-label="Next planned meal">
          <div className="today-hero-copy">
            <p className="today-hero-kicker">{occurrence ? `${formatWeekday(occurrence.date)} · ${occurrence.slotName ?? "meal"}` : "Ready when you are"}</p>
            <h2>{occurrence?.recipeName || (occurrence ? "Open slot" : hasDraft ? "Choose a meal for today" : "Nothing planned for today")}</h2>
            {!isBatchSource && !occurrence?.leftoverSourceDate && <p>{occurrence?.recipeName ? occurrence.reason : occurrence ? "This slot remains user-controlled; no recipe was inferred." : "Your saved meals will appear here. Open space stays yours to fill."}</p>}
            {occurrence?.leftoverSourceDate && <p>Leftovers from {formatTodayDate(occurrence.leftoverSourceDate)} · {occurrence.leftoverSourceSlot}</p>}
            {occurrence?.householdQuantity && !isBatchSource && !occurrence.leftoverSourceDate && <p>{t(strings.household.prepAndPersonal, { amount: occurrence.householdQuantity, personal: occurrence.quantity })}</p>}
            {isBatchSource && prepMeal && <p>Batch prep · Cook {prepMeal.batchYield} {prepMeal.servingUnit || "portions"} for this meal and {prepMeal.laterUses?.length === 1 ? "one later meal" : "later meals"}.</p>}
            {elapsedMinutes > 0 && <p className="today-hero-timing">
              <Clock3 aria-hidden="true" size={16} />
              {t(strings.today.timing, { active: activeMinutes, elapsed: elapsedMinutes })}
            </p>}
            <div className="today-hero-actions">
              {occurrence?.recipeId && (occurrence.leftoverSourceDate
                ? <Link className="today-primary-action" to={leftoverReviewPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" }, "/today")}>Review prepared portion <ArrowRight size={18} aria-hidden="true" /></Link>
                : <button type="button" className="today-primary-action" onClick={() => startCookingForOccurrence()} disabled={!occurrence.recipeRevision || occurrence.recipeRevision < 1}>Start cooking <ArrowRight size={18} aria-hidden="true" /></button>)}
              {occurrence?.recipeId && <button type="button" className="today-secondary-action" onClick={() => void openSwap()}>Swap meal</button>}
              {occurrence?.recipeId && <button type="button" className="today-text-action" onClick={() => void openRecipe()}>See the recipe map</button>}
              {hasSavedPlan && !reviewingDraft && occurrence && occurrence.date === todayLocal && isFlexibleMeal(occurrence) &&
                <Link className="today-text-action today-priority-link" to={mealPrioritiesPath({ date: occurrence.date, slotName: occurrence.slotName ?? "meal" })}>{t(strings.kitchenPreferences.setMealPriorities)}</Link>}
              {reviewingDraft && <button type="button" className="today-secondary-action" onClick={() => void savePlan()} disabled={action === "saving" || staleToday || Boolean(staleSwapReplacement) || requiredNutritionConflict}>{action === "saving" ? "Saving plan…" : "Save/Apply plan"}</button>}
            </div>
            {occurrence?.recipeId && (!occurrence.recipeRevision || occurrence.recipeRevision < 1) && <p className="text-sm text-app-warning">This planned meal has no pinned recipe revision, so cooking cannot be started safely.</p>}
            {action === "saved" && <p role="status" className="today-success">This plan is saved for the workspace.</p>}
            {intake && <p role="status" className="today-success">Recorded as eaten · {intake.quantity} {intake.quantity === "1" ? "portion" : "portions"}{intake.remainingQuantity !== "0" && ` · ${intake.remainingQuantity} still planned`}{intake.recipeId !== occurrence?.recipeId && " · previous meal"}</p>}
            {(intake || canLog) && <div className="today-intake-actions">
              <button type="button" className="today-text-action" onClick={() => void (intake ? savePortion(intake.quantity, intake.remainingQuantity, true) : savePortion(occurrence?.quantity ?? "", "0"))} disabled={intakeBusy || hasPendingPortion || coverage.state !== "ready" && (intakeDrafts.online || Boolean(intake))}>{intakeBusy ? "Updating…" : hasPendingPortion ? t(strings.actualDrafts.portionPending) : intake ? intakeDrafts.online ? "Undo eaten" : t(strings.actualDrafts.draftUndo) : intakeDrafts.online ? "I ate this" : t(strings.actualDrafts.draftEaten)}</button>
              {canLog && <details className="meal-intake-form" key={`${occurrence?.date}:${occurrence?.slotName}:${occurrence?.recipeId}:${intake?.quantity}:${intake?.remainingQuantity}`}>
                <summary>{intake ? "Correct recorded portions" : `Log a different amount from ${occurrence?.quantity} planned`}</summary>
                <form onSubmit={(event) => {
                  event.preventDefault();
                  const form = new FormData(event.currentTarget);
                  void savePortion(String(form.get("quantity")), String(form.get("remaining")));
                }}>
                  <label>Eaten portions<input name="quantity" type="number" min="0.001" step="any" required defaultValue={intake?.quantity ?? occurrence?.quantity} /></label>
                  <label>Still planned<input name="remaining" type="number" min="0" step="any" required defaultValue={intake?.remainingQuantity ?? "0"} /></label>
                  <button type="submit" className="today-secondary-action" disabled={intakeBusy || hasPendingPortion || intakeDrafts.online && coverage.state !== "ready"}>{intakeDrafts.online ? "Save portions" : t(strings.actualDrafts.savePortion)}</button>
                </form>
              </details>}
            </div>}
          </div>
          <MealMediaFrame workspaceId={workspaceId} className="today-hero-scene" preferScene recipeId={occurrence?.recipeId} recipeRevision={occurrence?.recipeRevision} label={occurrence?.recipeName ?? "Planned meal"} fallbackText="Meal photo unavailable" priority />
        </article>
      )}
      {swapFeedback && <SwapFeedback key={`${occurrenceKey(swapFeedback)}:${swapFeedback.recipeId}`} workspaceId={workspaceId} meal={swapFeedback} onDismiss={() => setSwapFeedback(undefined)} />}
      {reviewingDraft && draft?.nutritionFit && <PlanNutritionReview days={draft.nutritionFit} />}
      {reviewingDraft && draft?.evaluation?.evidenceGaps?.map((gap) => <p key={gap} className="text-sm text-app-muted">{gap}</p>)}
      {state === "ready" && !hasDraft && <article className="today-empty-state"><h2>Nothing planned for today</h2><p>Start a draft when you are ready; planning never writes until you save.</p><button type="button" className="today-primary-action" onClick={() => void makeTodayDraft()}>Draft today’s meals</button></article>}
      {state === "ready" && draft && (
        <details className="today-overview">
          <summary className="today-day-summary">
            <CalendarDays size={23} aria-hidden="true" />
            <div><h2 id="today-overview-heading">{t(strings.today.wholeDay)}</h2><p>{t(strings.today.daySubtitle)}</p></div>
            <span>{t(strings.today.viewDay)} <span aria-hidden="true">›</span></span>
          </summary>
          <div className="today-day-content">
            {(isBatchSource || occurrence?.leftoverSourceDate) && occurrence?.reason && <p className="text-sm text-app-muted-foreground">{occurrence.reason}</p>}
            <div className="today-day-utilities">
              {hasSavedPlan && !reviewingDraft && <button type="button" className="today-secondary-action" onClick={() => void makeTodayDraft()}>{t(strings.today.replanDay)}</button>}
              <Link className="today-text-action" to="/nutrition">{t(strings.today.manageGoals)} <span aria-hidden="true">›</span></Link>
            </div>
          {draft.occurrences.filter((item) => item !== occurrence).length === 0 && <p className="today-overview-empty">No other saved meal slots today.</p>}
          <div className="today-slot-list">{draft.occurrences.filter((item) => item !== occurrence).map((item, index) => {
            const itemKey = `${item.date}:${item.slotName ?? "meal"}`;
            return <article key={`${item.date}-${item.slotName ?? index}`} className="today-slot-row">
              <span className="today-slot-name">{item.slotName ?? "meal"}</span>
              <div><h3>{item.recipeName || "Intentionally open"}</h3><p>{item.recipeName ? item.reason : "This slot remains user-controlled; no recipe was inferred."}</p></div>
              <button type="button" aria-pressed={selectedOccurrenceKey === itemKey} onClick={() => { setSelectedOccurrenceKey(itemKey); }}>{selectedOccurrenceKey === itemKey ? "Selected" : `Select ${item.slotName ?? "meal"} actions`}</button>
            </article>;
          })}</div>
          {draft.unresolved.map((item) => <div key={`${item.date}-${item.slotName ?? "meal"}-${item.code}`} className="today-unresolved"><strong>{item.slotName ?? "Meal"} needs review</strong><p>{item.message}</p></div>)}
          <div className="today-nutrition">
            <NutritionScopeTabs scope={nutritionScope} onChange={setNutritionScope} />
            <p className="text-sm text-app-muted-foreground">{t(scopeDescriptions[nutritionScope])}</p>
            {coverage.state === "loading" && <p role="status">Checking nutrient evidence…</p>}
            {coverage.state === "error" && <p role="status">Nutrition coverage is unavailable.</p>}
            {coverage.state === "ready" && selectedCoverage && <CoverageTable coverage={selectedCoverage} />}
          </div>
          </div>
        </details>
      )}
      {state === "ready" && (
        <section className="today-week-section" aria-labelledby="today-week-heading">
          <div className="today-section-heading">
            <h2 id="today-week-heading">Your week</h2>
            <Link to="/week">Open week <span aria-hidden="true">›</span></Link>
          </div>
          {weekReadState === "loading" && <p role="status" className="text-sm text-app-muted-foreground">Loading saved meals…</p>}
          {weekReadState === "error" && <p role="status" className="text-sm text-app-warning">The rest of this week is unavailable right now.</p>}
          {weekReadState === "ready" && <ol className="today-week-strip" aria-label="Your week">
            {Array.from({ length: 7 }, (_, index) => {
              const date = addLocalDays(localDateString(), index);
              const meals = weekDraft?.occurrences.filter((item) => item.date === date && item.recipeId) ?? [];
              const preview = meals.find((item) => item.slotName === "dinner") ?? meals[0];
              return <li key={date}>
                <Link to={`/week?range=day&date=${date}`} aria-label={`${formatWeekday(date)}, ${preview?.recipeName ?? "no saved meal"}`}>
                  <span className="today-week-day">{formatWeekday(date)}</span>
                  {preview ? <MealMediaFrame workspaceId={workspaceId} className="today-week-photo" recipeId={preview.recipeId} recipeRevision={preview.recipeRevision} label={preview.recipeName ?? "Planned meal"} fallbackText="Meal photo unavailable" thumbnailOnly decorative /> : <span className="today-week-photo" aria-hidden="true"><span>＋</span></span>}
                  <strong>{preview?.recipeName ?? "No saved meal"}</strong>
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
        <div className="today-section-heading"><h2 id="today-supplements-heading">Fixed supplements</h2><span>Expected today</span></div>
        <p>Mapped catalog amounts appear in Expected only on confirmed dates. A schedule does not record that a dose was taken; unmapped or incompatible amounts stay unknown.</p>
        {supplementState === "loading" && <p role="status">Checking confirmed schedules…</p>}
        {supplementState === "error" && <p role="status">Schedule status is unavailable; today’s supplement expectations are unknown.</p>}
        {supplementState === "ready" && (() => { const due = supplements.filter((schedule) => scheduleAppliesOnLocalDate(schedule, localDateString())); return due.length === 0 ? <p>No confirmed supplement schedule applies today.</p> : <ul aria-label="Supplements scheduled today">{due.map((schedule) => { const contributions = scheduledSupplementNutrients(schedule, catalog); return <li key={`${schedule.id}:${schedule.revision}`}><strong>{contributions[0]?.productName ?? schedule.productRevisionId}</strong> · {schedule.dose} {schedule.doseUnit} scheduled<ul>{contributions.map((item, index) => <li key={`${schedule.id}:${schedule.revision}:${item.nutrientId}:${index}`}>{item.nutrientId ? `${item.nutrientId}: ` : "Nutrient contribution: "}{item.unresolvedReason || `${item.amount} ${item.unit} expected (${item.evidence || "catalog evidence"})`}</li>)}</ul></li>; })}</ul>; })()}
      </section>}
      {swapOpen && <><div className="today-swap-backdrop" aria-hidden="true" /><div role="dialog" aria-labelledby="today-swap-heading" aria-modal="true" className="today-swap-sheet">
        <header className="today-swap-header">
          <h2 id="today-swap-heading">What sounds better?</h2>
          {!swapPreview && <button type="button" className="today-secondary-action" onClick={closeSwap}>{t(strings.actions.cancel)}</button>}
        </header>
        <p className="today-swap-context">These suggestions use your food rules and saved meal times for {occurrence?.slotName ?? "this meal"}. Choose a recipe to preview the swap.</p>
        {swapCandidates.length === 0 ? <div className="today-swap-empty"><p role="status">No other saved meals are available for this swap.</p>{swapBlockingReasons.length > 0 && <><h3>Why other meals were excluded</h3><ul aria-label="Why other saved meals were excluded">{swapBlockingReasons.map((reason, index) => <li key={`${reason.code}:${reason.rule}:${reason.reference}:${index}`}>{reason.message}{reason.rule ? ` · ${reason.rule}` : ""}</li>)}</ul><p>Review the rules before continuing; no rule was changed.</p><div className="today-swap-actions"><Link className="today-secondary-action" to="/meals">Add or review meals</Link><Link className="today-secondary-action" to="/kitchen?tab=preferences">Review restrictions</Link></div></>}</div> : <ul className="today-swap-candidates" aria-label="Suitable alternatives">{rankedSwapCandidates.map((recipe) => <li key={`${recipe.recipeId}:${recipe.recipeRevision}`}><div><h3>{recipe.name}</h3><p>{recipe.fitReasons[0]?.message ?? "Meets the current saved food rules."}</p><p className="today-swap-evidence">Active time: Time not set <span aria-hidden="true">·</span> Protein: unknown</p></div><button type="button" className="today-secondary-action" data-dialog-initial-focus aria-label={`Review ${recipe.name} swap`} disabled={Boolean(swapPreview && replacementId === recipe.recipeId)} onClick={() => { setReplacementId(recipe.recipeId); setSwapPreview(undefined); void makeSwapPreview(recipe.recipeId); }}>{swapPreview && replacementId === recipe.recipeId ? "Selected" : "Review swap"}</button></li>)}</ul>}
        <div className="today-swap-reasons" role="group" aria-label="Reasons to swap">{swapReasonOptions.map((reason) => <button type="button" key={reason} aria-pressed={swapReason === reason} onClick={() => void chooseSwapReason(reason)}>{reason}</button>)}</div>
        <p className="today-swap-context">Effort, cost, and missing ingredients use estimates from the plan preview when available. Variety matches saved recipe text.</p>
        {Object.values(swapReasonInsights).some((insight) => insight === "loading") && <p role="status" className="today-swap-context">Checking plan preview cost and ingredient evidence…</p>}
        {swapPreview && <><ul className="mt-4 space-y-1 text-sm text-app-foreground">{swapPreview.preview.changes.map((change) => <li key={`${change.date}-${change.slotName}`}>{change.date} · {change.slotName}: {change.beforeName} → {change.afterName}</li>)}</ul><SwapNutrition changes={swapPreview.preview.nutritionChanges} />{swapNeedsImpactReview ? <section aria-label="Swap impact" className="mt-4 rounded border bg-app-surface p-3"><h3 className="font-medium text-app-foreground">Swap impact review</h3>{targetImpactNotReported && <p className="mt-2 text-sm">Nutrition impact is unavailable for this preview.</p>}{occurrence?.locked && <p className="mt-2 text-sm">This slot is locked. Replacing it will change the saved locked meal.</p>}<PrepImpact changes={swapPreview.preview.prepChanges} />{Boolean(swapPreview.preview.leftoverChanges?.length) && <div className="mt-2 text-sm text-app-foreground"><h4 className="font-medium">Leftover plan changes</h4><ul className="mt-1 list-disc pl-5">{swapPreview.preview.leftoverChanges?.map(({ meal, formerSource, freshCooking }) => <li key={meal.date + meal.slotName}>{meal.date} · {meal.slotName} {freshCooking ? "will be cooked fresh" : "will use the replacement meal"}. The link to {formerSource.date} · {formerSource.slotName} will be removed.</li>)}</ul></div>}{(swapPreview.preview.relatedOccurrences?.length ?? 0) > 0 && <div className="mt-2 text-sm text-app-foreground"><h4 className="font-medium">Later uses to review</h4><p>These slots use the original recipe. Review their meal choices before saving.</p><ul className="mt-1 list-disc pl-5">{swapPreview.preview.relatedOccurrences?.map((item) => <li key={`${item.date}-${item.slotName}`}>{item.date} · {item.slotName}: {item.recipeName} · revision {item.recipeRevision}{item.locked ? " · locked" : ""}</li>)}</ul></div>}{(swapPreview.preview.preparedBatchImpacts?.length ?? 0) > 0 && <div className="mt-2 text-sm text-app-foreground"><h4 className="font-medium">Prepared portions to review</h4><p>These portions remain in Kitchen inventory. Confirm whether this swap changes which meal should use them; the preview does not allocate or consume a batch.</p><ul className="mt-1 list-disc pl-5">{swapPreview.preview.preparedBatchImpacts?.map((item, index) => <li key={`${item.recipeId}-${item.recipeRevision}-${index}`}>{item.recipeName} · revision {item.recipeRevision} · batch {item.batchId}: {item.available} {item.unit} available</li>)}</ul></div>}{swapShoppingChanges.length ? <ul className="mt-2 space-y-2 text-sm text-app-foreground">{swapShoppingChanges.map((change) => { const line = change.after ?? change.before; if (!line) return null; return <li key={change.key}><strong>{change.after ? "Added" : "Removed"}:</strong> {line.label} · Need: {line.need} · Stock: {line.stock} · Missing: {line.missing} · Packages: {line.packageCount} · Price: {line.price}</li>; })}</ul> : <p className="mt-1 text-sm text-app-muted-foreground">No ingredient lines changed; dates affected: {(swapPreview.affectedDates ?? []).join(", ")}.</p>}<p className="mt-2 text-xs text-app-muted-foreground">This is a plan-derived review only; it does not reserve stock, mark items purchased, or change inventory.</p></section> : <p className="mt-3 text-sm text-app-muted-foreground">This preview changes one meal slot and no shopping lines.</p>}</> }
        {swapPreview && <OverlayActionBar
          className="today-swap-actions"
          label={t(strings.actions.swapLabel)}
          actions={[
            { id: "apply-swap", label: swapNeedsImpactReview ? t(strings.actions.applyChanges) : t(strings.actions.confirmSwap), onSelect: () => void applySwap(), primary: true },
            { id: "choose-another-meal", label: t(strings.actions.chooseAnother), onSelect: () => { setReplacementId(""); setSwapPreview(undefined); } },
            { id: "cancel-swap", label: t(strings.actions.cancel), onSelect: closeSwap },
          ]}
        />}
      </div></>}
    </section>
  );
}


function addLocalDays(date: string, amount: number) {
  const value = new Date(`${date}T12:00:00`);
  value.setDate(value.getDate() + amount);
  return localDateString(value);
}
function formatTodayDate(date: string) {
  return new Intl.DateTimeFormat(undefined, { month: "long", day: "numeric", year: "numeric" }).format(new Date(`${date}T12:00:00`));
}
function formatWeekday(date: string) {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", timeZone: "UTC" }).format(new Date(`${date}T12:00:00Z`));
}

function isStalePlanConflict(err: unknown) {
  const value = err as { message?: unknown; code?: unknown };
  return /aborted|stale|changed elsewhere|revision/i.test(`${value?.message ?? err ?? ""} ${value?.code ?? ""}`);
}

function describeTodayChanges(before: PlanDraft | undefined, after: PlanDraft | undefined) {
  if (!before || !after) return [];
  const previous = new Map(before.occurrences.map((item) => [`${item.date}|${item.slotName ?? "meal"}`, item]));
  const current = new Map(after.occurrences.map((item) => [`${item.date}|${item.slotName ?? "meal"}`, item]));
  const changes: string[] = [];
  for (const [key, item] of current) {
    const prior = previous.get(key);
    if (!prior) changes.push(`${key.replace("|", " · ")}: added ${item.recipeName || "open slot"}`);
    if (item.recipeId && (item.householdQuantity || prior?.householdQuantity) && (prior?.householdQuantity ?? prior?.quantity) !== (item.householdQuantity ?? item.quantity)) {
      changes.push(i18n.t(strings.household.review, { slot: key.replace("|", " · "), amount: item.householdQuantity ?? item.quantity }));
    }
    if (prior && (prior.recipeId !== item.recipeId || prior.locked !== item.locked || prior.mode !== item.mode || prior.quantity !== item.quantity)) changes.push(`${key.replace("|", " · ")}: ${prior.recipeName || "open slot"} → ${item.recipeName || "open slot"}${prior.locked !== item.locked ? item.locked ? " (locked)" : " (unlocked)" : ""}`);
  }
  for (const [key, item] of previous) if (!current.has(key)) changes.push(`${key.replace("|", " · ")}: removed ${item.recipeName || "open slot"}`);
  return changes;
}

function TodayChangeList({ changes, empty }: { changes: string[]; empty: string }) {
  return changes.length ? <ul>{changes.map((change) => <li key={change}>{change}</li>)}</ul> : <p>{empty}</p>;
}
