import { useQuery } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { getProxyInfo } from "@vrooli/api-base";
import { emitScenarioNavigationIntent } from "@vrooli/iframe-bridge";
import { useTranslation } from "../i18n";
import type { ListTodayAllocationsResponse_CapacityTotals } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";

import { applyAllocationProposal, applyScheduleProposal, createAllocation, createRoutine, fetchAllocations, fetchRoutineOccurrences, fetchRoutines, fetchTodayAllocations, previewAllocation, previewSchedule, rescheduleRoutineOccurrence, skipRoutineOccurrence, undoProposal } from "../api/calendar";
import { fetchCommitments } from "../api/commitments";
import { CommitmentsView } from "../features/commitments/CommitmentsView";
import { fetchForecast, fetchForecastHistory } from "../api/forecasts";
import { fetchWorkItems, updateWorkEstimate } from "../api/work";
import { RangeView } from "../components/RangeView";
import { ScheduleComposer } from "../components/ScheduleComposer";
import { ScheduleJobStatus } from "../components/ScheduleJobStatus";
import { ScheduleRangeRegion, ScheduleRangeRegionSource } from "../components/ScheduleRangeRegion";
import { SchedulePreview } from "../components/SchedulePreview";
import { DatedAllocations } from "../components/DatedAllocations";
import { TimelineDetailClose } from "../components/TimelineDetailClose";
import { AllocationEditor } from "../components/AllocationEditor";
import { ForecastWhatIf } from "../components/ForecastWhatIf";
import { InitiativeOutlook } from "../components/InitiativeOutlook";
import { WorkPrerequisites } from "../components/WorkPrerequisites";
import { WorkSessionPolicyEditor } from "../components/WorkSessionPolicy";
import type { Allocation, PlacementProposal, SchedulePreviewInput, SchedulePreviewJob, ScheduleProposal } from "../api/calendar";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { Link, useSearchParams } from "react-router-dom";
import { rclWorkspaceHandoffPath } from "../components/rclWorkspaceHandoff";
import { parseNutritionCalendarHandoff } from "../lib/nutritionCalendarHandoff";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type FormEvent } from "react";
import { useIsMutating, useMutation, useQueryClient } from "@tanstack/react-query";
import { createPortal } from "react-dom";
import { CalendarDays, CalendarRange, ChartNoAxesCombined, Clock3, Gauge, Handshake, ListTodo, Lock, Repeat2, TimerReset } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { AdaptivePageHeader } from "../components/AdaptivePageHeader";
import { Popover, PopoverParts } from "@vrooli/react-component-library/Popover/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { ObservatoryScene } from "../components/ObservatoryScene";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { PlannerDialog as Dialog } from "../components/PlannerDialog";
import { CalendarMonth } from "../components/CalendarMonth";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { projectDayAllocations } from "../lib/dayAllocations";
import { PortfolioSchedule } from "../features/portfolio/PortfolioSchedule";
import { PortfolioPlanning } from "../features/portfolio/PortfolioPlanning";
import { PortfolioDayDeadlines, PortfolioRangeDeadlines } from "../features/portfolio/PortfolioDeadlineMarker";
import { CommitmentDeadlineList } from "../features/commitments/CommitmentCalendarMarkers";
import { requiresSchedulePreviewJob, scheduleEndDate } from "../lib/scheduleRange";
import { useSchedulePreviewJob } from "../hooks/useSchedulePreviewJob";
import "./source-intents.css";

const planningCopy = strings.schedulePlanning;
const capacityCopy = strings.capacityAccounting;

function clock(minutes: number) { return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`; }
const mobilePlanViews = [
  { view: "agenda", label: "Agenda", Icon: ListTodo },
  { view: "month", label: "Month", Icon: CalendarRange },
  { view: "timeline", label: "Timeline", Icon: Clock3 },
  { view: "capacity", label: "Capacity", Icon: Gauge },
  { view: "commitments", label: "Commitments", Icon: Handshake },
  { view: "forecast", label: "Outlook", Icon: ChartNoAxesCombined },
] as const;
function weekRange(date: string) {
  const weekday = new Date(`${date}T00:00:00Z`).getUTCDay();
  const start = scheduleEndDate(date, 1 - (weekday + 6) % 7);
  return { start, end: scheduleEndDate(start, 7) };
}
function isDeepWorkCandidate(item: { title: string; description?: string }) {
  return /write|draft|design|research|code|analy[sz]e|strategy|plan|build|review/i.test(`${item.title} ${item.description ?? ""}`);
}
type ApplyState = "ready" | "stale" | "uncertain";

function applyStateAfterError(error: unknown): ApplyState {
  // An Aborted response is an explicit revision conflict from the owner. A
  // transport failure may have happened after commit, so keep the same key
  // available for a safe retry instead of creating a second proposal.
  return error instanceof ConnectError && error.code === Code.Aborted ? "stale" : "uncertain";
}

function ScheduleRangeRclHandoff() {
  const [error, setError] = useState<string | null>(null);
  const hostProxyPath = getProxyInfo()?.primary?.path;
  if (!hostProxyPath) return null;

  return (
    <>
      <Button
        type="button"
        className="source-intent-link"
        variant="secondary"
        data-testid="schedule-range-rcl-handoff"
        onClick={() => {
          const sent = emitScenarioNavigationIntent({
            scenarioId: "react-component-library",
            path: rclWorkspaceHandoffPath(ScheduleRangeRegionSource),
          });
          setError(sent ? null : "Open Planner through App Monitor to edit this RCL layout.");
        }}
      >
        Edit schedule layout in RCL
      </Button>
      {error && <span role="alert">{error}</span>}
    </>
  );
}

export function PlanPage() {
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const isShortLandscape = useMediaQuery("(max-width: 60rem) and (max-height: 42rem)");
  const compactViewControls = isMobile || isShortLandscape;
  const plan = useQuery({ queryKey: ["today-allocations"], queryFn: () => fetchTodayAllocations(), refetchInterval: 60_000 });
  const workspaceDate = scheduleEndDate(plan.data?.localDate ?? "", 1);
  const workspaceTimezone = plan.data?.timezone ?? "";
  const workspaceDayReady = Boolean(workspaceDate && workspaceTimezone) && !plan.isError;
  const capacity = plan.data?.remainingToday ?? plan.data?.wholeDay;
  const budgetMinutes = capacity?.allocatableBudgetMinutes ?? plan.data?.availableMinutes ?? 0;
  const spareMinutes = capacity?.safeSpareMinutes ?? plan.data?.breathingRoomMinutes ?? 0;
  const legacyOccupancy = (plan.data?.timedOccupancyMinutes ?? 0) + (plan.data?.datedDemandMinutes ?? 0);
  const occupiedMinutes = capacity?.plannedOccupancyMinutes ?? (legacyOccupancy || plan.data?.plannedMinutes || 0);
  const occupiedPercent = budgetMinutes > 0 ? Math.round(100 * occupiedMinutes / budgetMinutes) : occupiedMinutes > 0 ? 100 : 0;
  const capacityLabel = t(capacityCopy.occupancyLabel, { occupied: occupiedMinutes, budget: budgetMinutes });
  const capacityScope = t(plan.data?.remainingToday ? capacityCopy.remainingToday : capacityCopy.wholeDay);
  const work = useQuery({ queryKey: ["work-items"], queryFn: fetchWorkItems });
  const range = weekRange(workspaceDate);
  const rangeQuery = useQuery({ queryKey: ["calendar-range", range.start, range.end], queryFn: () => fetchAllocations(range.start, range.end), enabled: workspaceDayReady });
  const requestedView = searchParams.get("view");
  const selectedCommitment = searchParams.get("commitment");
  const selectedCalendarEvent = searchParams.get("event");
  const linkedCalendarDate = scheduleEndDate(searchParams.get("date") ?? "", 1);
  const search = searchParams.toString();
  const nutritionHandoffResult = useMemo(() => parseNutritionCalendarHandoff(new URLSearchParams(search)), [search]);
  const nutritionHandoff = selectedCalendarEvent ? null : nutritionHandoffResult.handoff;
  const nutritionHandoffError = selectedCalendarEvent ? "" : nutritionHandoffResult.error;
  const calendarInitialDate = linkedCalendarDate || nutritionHandoff?.localDate || "";
  const viewFromURL = requestedView === "day" || requestedView === "week" || requestedView === "agenda" || requestedView === "timeline" || requestedView === "month" || requestedView === "capacity" || requestedView === "commitments" || requestedView === "forecast" ? requestedView : "month";
  const [view, setView] = useState<"day" | "week" | "agenda" | "month" | "timeline" | "capacity" | "commitments" | "forecast">(
    viewFromURL,
  );
  useEffect(() => setView(viewFromURL), [viewFromURL, selectedCommitment, selectedCalendarEvent]);
  const commitments = useQuery({ queryKey: ["commitments"], queryFn: fetchCommitments });
  const forecast = useQuery({
    queryKey: ["forecast", workspaceDate, workspaceTimezone],
    queryFn: ({ signal }) => fetchForecast({ localDate: workspaceDate, timezone: workspaceTimezone, horizonDays: 28 }, signal),
    enabled: view === "forecast" && workspaceDayReady,
  });
  const forecastHistory = useQuery({
    queryKey: ["forecast-history", forecast.data?.snapshotId],
    queryFn: () => fetchForecastHistory(8),
    enabled: view === "forecast" && forecast.isSuccess,
  });
  const routines = useQuery({ queryKey: ["routines"], queryFn: fetchRoutines });
  const routineOccurrences = useQuery({ queryKey: ["routine-occurrences", range.start, range.end], queryFn: () => fetchRoutineOccurrences(range.start, range.end), enabled: workspaceDayReady });
  const refreshPlan = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ["today-allocations"] }),
    queryClient.invalidateQueries({ queryKey: ["calendar-range"] }),
    queryClient.invalidateQueries({ queryKey: ["forecast"] }),
  ]);
  const [mobilePlacementOpen, setMobilePlacementOpen] = useState(false);
  const [scheduleComposerOpen, setScheduleComposerOpen] = useState(false);
  const [scheduleFeedback, setScheduleFeedback] = useState("");
  const scheduleBackground = useSchedulePreviewJob(plan.isSuccess);
  const [mobileMoreOpen, setMobileMoreOpen] = useState(false);
  const [mobileEstimateOpen, setMobileEstimateOpen] = useState(false);
  const [mobileRoutinesOpen, setMobileRoutinesOpen] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [message, setMessage] = useState("");
  const [selectedWorkItem, setSelectedWorkItem] = useState("");
  const [startTime, setStartTime] = useState("09:00");
  const [assignWithoutStart, setAssignWithoutStart] = useState(false);
  const [datedSaveUncertain, setDatedSaveUncertain] = useState(false);
  const [datedError, setDatedError] = useState("");
  const datedRequest = useRef<Parameters<typeof createAllocation>[0] | null>(null);
  const [durationOverride, setDurationOverride] = useState<string | null>(null);
  const [estimateMinutes, setEstimateMinutes] = useState("");
  const [estimateReason, setEstimateReason] = useState("new_information");
  const [proposal, setProposal] = useState<(PlacementProposal & {
    requestedStartMinutes: number;
    requestedDate: string;
    requestedTimezone: string;
  }) | null>(null);
  const [scheduleResult, setScheduleResult] = useState<{ proposal: Awaited<ReturnType<typeof previewSchedule>>; input: SchedulePreviewInput; jobId?: string } | null>(null);
  const scheduleProposal = scheduleResult?.proposal;
  const [selectedBacklogItems, setSelectedBacklogItems] = useState<string[]>([]);
  const [lastAppliedProposal, setLastAppliedProposal] = useState<string | null>(null);
  const [reversePreview, setReversePreview] = useState<Awaited<ReturnType<typeof undoProposal>>["reversePreview"]>([]);
  const [savedProposalApplyState, setProposalApplyState] = useState<ApplyState>("ready");
  const proposalDayChanged = proposal && (proposal.requestedDate !== workspaceDate || proposal.requestedTimezone !== workspaceTimezone);
  const proposalApplyState = savedProposalApplyState === "ready" && proposalDayChanged ? "stale" : savedProposalApplyState;
  const [scheduleApplyState, setScheduleApplyState] = useState<ApplyState>("ready");
  const schedulePreviewRef = useRef<HTMLElement>(null);
  const schedulePreviewTrigger = useRef<Element | null>(null);
  const scheduleComposerTrigger = useRef<HTMLButtonElement>(null);
  const restoreScheduleFocus = useRef(false);
  useEffect(() => {
    if (!scheduleResult && !scheduleBackground.busy && restoreScheduleFocus.current) {
      restoreScheduleFocus.current = false;
      if (document.activeElement === document.body) scheduleComposerTrigger.current?.focus();
    }
    const trigger = schedulePreviewTrigger.current;
    if (!trigger || !scheduleResult || placing) return;
    schedulePreviewTrigger.current = null;
    if (document.activeElement === document.body || document.activeElement === trigger) {
      schedulePreviewRef.current?.focus();
    }
  }, [scheduleResult, placing, scheduleBackground.busy]);
  const [routineTitle, setRoutineTitle] = useState("");
  const [routineKind, setRoutineKind] = useState<"fixed" | "flexible">("fixed");
  const [routineWeekdays, setRoutineWeekdays] = useState<number[]>([1]);
  const [routineStart, setRoutineStart] = useState("09:00");
  const [routineDuration, setRoutineDuration] = useState("30");
  const [routineMessage, setRoutineMessage] = useState("");
  const [selectedAllocation, setSelectedAllocation] = useState<{ id: string; title: string; start: string; duration: number; source: string } | null>(null);
  const [editingAllocation, setEditingAllocation] = useState<Allocation | null>(null);
  const placementRef = useRef<HTMLDivElement>(null);
  const [placementFocusRequested, setPlacementFocusRequested] = useState(false);
  const previewButtonRef = useRef<HTMLButtonElement>(null);
  const acceptButtonRef = useRef<HTMLButtonElement>(null);
  const moveFocusAfterPreview = useRef(false);
  useEffect(() => {
    if (!proposal || !moveFocusAfterPreview.current || placing) return;
    moveFocusAfterPreview.current = false;
    const active = document.activeElement;
    if (proposal.state === "feasible" && (active === document.body || active === previewButtonRef.current)) {
      acceptButtonRef.current?.focus();
    }
  }, [placing, proposal]);
  const skipMutation = useMutation({ mutationFn: skipRoutineOccurrence, onSuccess: async () => { setRoutineMessage("Occurrence skipped; the series remains unchanged."); await queryClient.invalidateQueries({ queryKey: ["routine-occurrences"] }); await queryClient.invalidateQueries({ queryKey: ["routines"] }); await refreshPlan(); }, onError: () => setRoutineMessage("That occurrence could not be skipped. Reload the routine and try again.") });
  const rescheduleMutation = useMutation({ mutationFn: rescheduleRoutineOccurrence, onSuccess: async () => { setRoutineMessage("Occurrence moved 30 minutes later; the series remains unchanged."); await queryClient.invalidateQueries({ queryKey: ["routine-occurrences"] }); await queryClient.invalidateQueries({ queryKey: ["routines"] }); await refreshPlan(); }, onError: () => setRoutineMessage("That occurrence could not be moved. Reload the routine and try again.") });
  const routineMutation = useMutation({ mutationFn: createRoutine, onSuccess: async () => { setRoutineMessage("Routine saved; future occurrences are now visible in the accepted planning horizon."); setRoutineTitle(""); await queryClient.invalidateQueries({ queryKey: ["routines"] }); await queryClient.invalidateQueries({ queryKey: ["routine-occurrences"] }); await refreshPlan(); }, onError: () => setRoutineMessage("Routine could not be saved. Check its time and eligible weekdays.") });
  const routineCreationDisabled = !workspaceDayReady || routineMutation.isPending || !routineTitle || routineWeekdays.length === 0;
  const addRoutine = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (routineCreationDisabled) return;
    const [hours = 9, minutes = 0] = routineStart.split(":").map(Number);
    routineMutation.mutate({
      title: routineTitle, kind: routineKind, timezone: workspaceTimezone, startDate: workspaceDate,
      endDate: "", weekdays: routineWeekdays, startMinute: hours * 60 + minutes, durationMinutes: Number(routineDuration),
      frequencyPerWeek: routineKind === "fixed" ? routineWeekdays.length : Math.min(2, routineWeekdays.length),
    });
  };
  const firstWorkItem = work.data?.[0];
  const selectedPlacementItem = work.data?.find((item) => item.id === (selectedWorkItem || firstWorkItem?.id));
  const remainingMinutes = selectedPlacementItem?.remainingMinutes ?? 0;
  const duration = durationOverride ?? (remainingMinutes > 0 ? String(Math.min(remainingMinutes, 45)) : "");
  const savingSessionPolicy = useIsMutating({ mutationKey: ["work-session-policy"] }) > 0;
  const placementDraftLocked = placing || savingSessionPolicy || datedSaveUncertain || proposalApplyState === "uncertain";
  const requestedHour = Number(startTime.split(":")[0] ?? 9);
  const energyHint = selectedPlacementItem && isDeepWorkCandidate(selectedPlacementItem) && requestedHour >= 12;
  useEffect(() => { if (firstWorkItem && !estimateMinutes) setEstimateMinutes(String(firstWorkItem.remainingMinutes)); }, [firstWorkItem]);
  const estimateMutation = useMutation({
    mutationFn: updateWorkEstimate,
    onSuccess: async () => {
      setProposal(null);
      setScheduleResult(null);
      setScheduleFeedback("");
      setProposalApplyState("ready");
      setScheduleApplyState("ready");
      setMessage(t(planningCopy.estimateSaved));
      setMobileEstimateOpen(false);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["work-items"] }),
        queryClient.invalidateQueries({ queryKey: ["forecast"] }),
      ]);
    },
    onError: () => setMessage(t(planningCopy.estimateRejected)),
  });
  const durationMinutes = Number(duration);
  const canUseDurationEstimate = remainingMinutes === 0 && Number.isInteger(durationMinutes)
    && durationMinutes > 0 && durationMinutes <= 720;
  const day = useMemo(() => projectDayAllocations(plan.data?.allocations), [plan.data?.allocations]);
  const timelineMinutes = (day.endHour - day.startHour) * 60;
  const timelineStyle: CSSProperties & { "--plan-timeline-step": string } = {
    minHeight: `${Math.max(15, 3 + day.laneCount * 7)}rem`,
    "--plan-timeline-step": `${6000 / timelineMinutes}%`,
  };
  const undoMutation = useMutation({
    mutationFn: (proposalId: string) => undoProposal({ proposalId, idempotencyKey: `${proposalId}:ui-undo` }),
    onSuccess: async ({ reversePreview: changes }) => {
      setLastAppliedProposal(null);
      setReversePreview(changes);
      setMessage(changes.length ? t(planningCopy.undoChanged) : t(planningCopy.undoSaved));
      if (!changes.length) await refreshPlan();
    },
  });
  const assignToDay = async () => {
    if (!selectedPlacementItem || !duration || placing || savingSessionPolicy || (!datedRequest.current && !workspaceDayReady)) return;
    datedRequest.current ??= {
      workItemId: selectedPlacementItem.id,
      localDate: workspaceDate,
      startMinutes: 0,
      durationMinutes: Number(duration),
      dated: true,
      idempotencyKey: `dated:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`,
    };
    setPlacing(true);
    setDatedError("");
    setMessage("");
    try {
      await createAllocation(datedRequest.current);
    } catch (error) {
      const rejected = error instanceof ConnectError
        && [Code.InvalidArgument, Code.NotFound, Code.FailedPrecondition, Code.Aborted, Code.AlreadyExists].includes(error.code);
      if (rejected) datedRequest.current = null;
      setDatedSaveUncertain(!rejected);
      setDatedError(rejected
        ? error.rawMessage
        : t(planningCopy.datedUnconfirmed));
      setPlacing(false);
      return;
    }
    datedRequest.current = null;
    setDatedSaveUncertain(false);
    setMobilePlacementOpen(false);
    setMessage(t(planningCopy.datedSaved));
    setPlacing(false);
    await refreshPlan();
  };
  const requestedPlacement = () => {
    if (!workspaceDayReady || !selectedPlacementItem || !duration || !startTime) return null;
    const [hours = 9, minutes = 0] = startTime.split(":").map(Number);
    return { workItemId: selectedPlacementItem.id, localDate: workspaceDate, startMinutes: hours * 60 + minutes, durationMinutes: Number(duration) };
  };
  const previewNext = async () => {
    const input = requestedPlacement();
    if (!input || savingSessionPolicy) return;
    moveFocusAfterPreview.current = document.documentElement.hasAttribute("data-planner-tv")
      && document.activeElement === previewButtonRef.current;
    setPlacing(true); setMessage("");
    try {
      const next = await previewAllocation(input);
      setProposal({ ...next, requestedStartMinutes: input.startMinutes, requestedDate: input.localDate, requestedTimezone: workspaceTimezone });
      setProposalApplyState("ready");
      setMessage(next.state === "feasible" ? `Preview ready: ${clock(Number(next.startMinutes))} for ${Number(next.durationMinutes)} minutes.` : next.reason);
    } catch {
      moveFocusAfterPreview.current = false;
      setMessage("That placement could not be previewed. Reload the plan and try again.");
    } finally { setPlacing(false); }
  };
  const placeNext = async () => {
    if (!proposal || proposal.state !== "feasible" || undoMutation.isPending || savingSessionPolicy || proposalApplyState === "stale"
      || (!workspaceDayReady && proposalApplyState !== "uncertain")) return;
    setPlacing(true); setMessage("");
    try {
      await applyAllocationProposal({ proposalId: proposal.id, expectedRevision: proposal.baseRevision, idempotencyKey: `${proposal.id}:apply` });
    } catch (error) {
      const state = applyStateAfterError(error);
      setProposalApplyState(state);
      setMessage(state === "stale"
        ? t(strings.pages.plan.applyRecovery.applyStale)
        : t(strings.pages.plan.applyRecovery.applyUncertain));
      setPlacing(false);
      return;
    }
    setLastAppliedProposal(proposal.id);
    setReversePreview([]);
    undoMutation.reset();
    setProposal(null); setProposalApplyState("ready"); setMobilePlacementOpen(false); setMessage("Placed on today’s accepted schedule; the server rechecked the current schedule.");
    setPlacing(false);
    await refreshPlan();
  };
  const canUseSchedulePreview = !placing && !savingSessionPolicy && !datedSaveUncertain && scheduleApplyState !== "uncertain" && proposalApplyState !== "uncertain" && !scheduleBackground.busy;
  const receiveSchedulePreview = (preview: ScheduleProposal, input: SchedulePreviewInput, refreshing: boolean, trigger: Element | null, jobId?: string) => {
    const previewStart = preview.localDate || input.localDate;
    const previewEnd = preview.horizonEnd || previewStart;
    if (input.horizonDays && (previewStart !== input.localDate || previewEnd !== scheduleEndDate(input.localDate, input.horizonDays))) {
      setScheduleFeedback(t(strings.scheduleRange.unsupported));
      return;
    }
    schedulePreviewTrigger.current = trigger;
    setScheduleResult({ proposal: preview, input, jobId });
    setMobilePlacementOpen(false);
    setScheduleComposerOpen(false);
    setSelectedBacklogItems([...new Set(preview.placements.filter((placement) => placement.state === "feasible"
      && (!refreshing || selectedBacklogItems.includes(placement.workItemId))).map((placement) => placement.workItemId))]);
    setScheduleApplyState("ready");
  };
  const reviewScheduleJob = ({ id, input, proposal: preview }: SchedulePreviewJob) => {
    if (!canUseSchedulePreview || !input || !preview) return;
    const previous = scheduleResult?.input;
    const refreshing = scheduleApplyState === "stale" && previous !== undefined && previous.localDate === input.localDate
      && previous.startMinutes === input.startMinutes && previous.horizonDays === input.horizonDays
      && previous.workItemIds.length === input.workItemIds.length && previous.workItemIds.every((id, index) => id === input.workItemIds[index]);
    setScheduleFeedback("");
    receiveSchedulePreview(preview, input, refreshing, document.activeElement, id);
  };
  const discardScheduleJob = () => {
    const jobId = scheduleResult?.jobId;
    if (!jobId || !canUseSchedulePreview) return;
    setScheduleFeedback("");
    scheduleBackground.discard(jobId, () => {
      restoreScheduleFocus.current = Boolean(schedulePreviewRef.current?.contains(document.activeElement));
      setScheduleResult((result) => result?.jobId === jobId ? null : result);
      setScheduleApplyState("ready");
    });
  };
  const runSchedulePreview = async (input: SchedulePreviewInput, refreshing = false) => {
    if (!canUseSchedulePreview) return;
    const trigger = document.activeElement;
    setMessage("");
    setScheduleFeedback("");
    if (requiresSchedulePreviewJob(input)) {
      scheduleBackground.start(input);
      setScheduleComposerOpen(false);
      return;
    }
    setPlacing(true);
    try {
      receiveSchedulePreview(await previewSchedule(input), input, refreshing, trigger);
    } catch {
      if (input.horizonDays !== undefined) setScheduleFeedback(t(strings.scheduleRange.previewError));
      else setMessage("The selected backlog could not be previewed. Reload the plan and try again.");
    } finally {
      setPlacing(false);
    }
  };
  const refreshSchedulePreview = () => {
    if (scheduleResult) void runSchedulePreview(scheduleResult.input, true);
  };
  const previewDueWork = (workItemIds: string[]) => {
    if (!workspaceDayReady || workItemIds.length === 0) return;
    const [hours = 9, minutes = 0] = (startTime || "09:00").split(":").map(Number);
    const horizonDays = view === "month" || view === "timeline" ? 28 : 7;
    void runSchedulePreview({ localDate: workspaceDate, startMinutes: hours * 60 + minutes, horizonDays, workItemIds });
  };
  const previewBacklog = () => {
    if (scheduleApplyState === "stale" && scheduleResult && scheduleResult.input.horizonDays === undefined) {
      refreshSchedulePreview();
      return;
    }
    const ids = (work.data ?? []).filter((item) => Number(item.remainingMinutes) > 0).slice(0, 3).map((item) => item.id);
    if (!workspaceDayReady || ids.length < 2) return;
    const [hours = 9, minutes = 0] = (startTime || "09:00").split(":").map(Number);
    void runSchedulePreview({ localDate: workspaceDate, startMinutes: hours * 60 + minutes, workItemIds: ids });
  };
  const applyBacklog = async () => {
    if (!scheduleProposal || !selectedBacklogItems.length || undoMutation.isPending || placing || savingSessionPolicy
      || datedSaveUncertain || proposalApplyState === "uncertain" || scheduleApplyState === "stale" || scheduleBackground.busy) return;
    setPlacing(true); setMessage("");
    setScheduleFeedback("");
    let allocations: Awaited<ReturnType<typeof applyScheduleProposal>>;
    try {
      const feasibleCount = new Set(scheduleProposal.placements.filter((placement) => placement.state === "feasible").map((placement) => placement.workItemId)).size;
      allocations = await applyScheduleProposal({
        proposalId: scheduleProposal.id,
        expectedRevision: scheduleProposal.baseRevision,
        idempotencyKey: `${scheduleProposal.id}:apply`,
        ...(selectedBacklogItems.length < feasibleCount ? { selectedWorkItemIds: selectedBacklogItems } : {}),
      });
    } catch (error) {
      const code = error instanceof ConnectError ? error.code : undefined;
      const rejected = code === Code.InvalidArgument || code === Code.FailedPrecondition;
      const state = rejected ? "ready" : code === Code.NotFound ? "stale" : applyStateAfterError(error);
      setScheduleApplyState(state);
      const feedback = state === "ready" && error instanceof ConnectError ? error.rawMessage
        : state === "stale" ? t(strings.pages.plan.applyRecovery.backlogApplyStale)
        : t(strings.pages.plan.applyRecovery.backlogApplyUncertain);
      setScheduleFeedback(feedback);
      setPlacing(false);
      return;
    }
    setLastAppliedProposal(scheduleProposal.id);
    setReversePreview([]);
    undoMutation.reset();
    scheduleBackground.clearAccepted(scheduleProposal.id);
    setScheduleResult(null);
    setScheduleApplyState("ready");
    setMessage(`Accepted ${allocations.length} ${allocations.length === 1 ? "session" : "sessions"} after a server recheck.`);
    setPlacing(false);
    await refreshPlan();
  };
  const revealPlacement = () => {
    if (isMobile) {
      setMobilePlacementOpen(true);
      return;
    }
    setPlacementFocusRequested(true);
    if (!canComposeSchedule) setView("day");
  };
  const finishAllocationEdit = (feedback?: string) => {
    setEditingAllocation(null);
    if (feedback) setMessage(feedback);
    void refreshPlan();
    void queryClient.invalidateQueries({ queryKey: ["review", "carry-candidates"] });
    void queryClient.invalidateQueries({ queryKey: ["review", "carry-target"] });
  };
  const selectMobileView = (nextView: typeof view) => {
    setView(nextView);
    setMobileMoreOpen(false);
  };
  const discardPlacementPreview = () => {
    setProposal(null);
    setProposalApplyState("ready");
    setMessage("");
    setDatedError("");
  };
  const discardWorkPreviews = () => {
    discardPlacementPreview();
    setScheduleResult(null);
    setScheduleFeedback("");
    setScheduleApplyState("ready");
  };
  const selectPlacementItem = (id: string) => {
    setSelectedWorkItem(id);
    setDurationOverride(null);
    discardPlacementPreview();
  };
  const changePlacementStart = (time: string) => {
    setStartTime(time);
    discardPlacementPreview();
  };
  const changePlacementDuration = (minutes: string) => {
    setDurationOverride(minutes);
    discardPlacementPreview();
  };
  const datedActionLabel = datedSaveUncertain ? t(planningCopy.retryDated) : t(planningCopy.addToday);
  const dateAssignmentDisabled = (!workspaceDayReady && !datedSaveUncertain) || placing || savingSessionPolicy || !selectedPlacementItem || !(Number(duration) > 0) || scheduleApplyState === "uncertain";
  const placementPreviewDisabled = !workspaceDayReady || placing || savingSessionPolicy || work.isLoading || !duration || !startTime || proposalApplyState === "uncertain" || scheduleApplyState === "uncertain";
  const placementApplyDisabled = placing || savingSessionPolicy || (proposalApplyState !== "uncertain" && (!workspaceDayReady || scheduleApplyState === "uncertain"));
  const canComposeSchedule = view === "day" || view === "week" || view === "month";
  const showsRangeView = view === "week" || view === "agenda" || view === "timeline";
  useEffect(() => {
    if (!placementFocusRequested || !canComposeSchedule) return;
    const workItemControl = placementRef.current?.querySelector<HTMLElement>("[data-rcl-select-trigger]");
    if (!workItemControl) return;
    workItemControl.focus();
    setPlacementFocusRequested(false);
  }, [placementFocusRequested, canComposeSchedule]);
  const firstScheduleDate = view === "month" && linkedCalendarDate && linkedCalendarDate >= workspaceDate
    ? linkedCalendarDate : workspaceDate;
  const schedulePreviewLocked = !canUseSchedulePreview;
  const legacyBacklogStale = scheduleApplyState === "stale" && scheduleResult?.input.horizonDays === undefined;
  const backlogPreviewDisabled = schedulePreviewLocked || (!workspaceDayReady && !legacyBacklogStale);
  const placementSummary = proposal?.state === "feasible"
    ? `${clock(proposal.startMinutes)} · ${proposal.durationMinutes} min${proposal.setupMinutes > 0 ? t(strings.scheduleWorkPolicy.setupDuration, { minutes: proposal.setupMinutes }) : ""}`
    : "Placement blocked";
  const placementForm = (mobile = false) => <div ref={mobile ? undefined : placementRef} className={`plan-placement${mobile ? " plan-placement-sheet" : ""}`}>
    <FormField required label="Work item" control={<Select required id={mobile ? "plan-work-item-mobile" : "plan-work-item"} aria-label="Work item" disabled={placementDraftLocked} value={selectedWorkItem || firstWorkItem?.id} onChange={(event) => selectPlacementItem(event.target.value)} options={(work.data ?? []).map((item) => ({ value: item.id, label: item.title }))} />} />
    {selectedPlacementItem && workspaceTimezone && <WorkPrerequisites
      workItem={selectedPlacementItem}
      workItems={work.data ?? []}
      timezone={workspaceTimezone}
      disabled={!workspaceDayReady || placementDraftLocked || scheduleApplyState === "uncertain"}
      onSaved={discardWorkPreviews}
    />}
    {selectedPlacementItem && <WorkSessionPolicyEditor
      workItem={selectedPlacementItem}
      disabled={placementDraftLocked || scheduleApplyState === "uncertain"}
      onSaved={discardWorkPreviews}
    />}
    {!assignWithoutStart && <FormField required label="Start" control={<Input required data-testid={selectors.planPage.startTime} id={mobile ? "plan-start-time-mobile" : "plan-start-time"} aria-label="Start" type="time" disabled={placementDraftLocked} value={startTime} onChange={(event) => changePlacementStart(event.target.value)} />} />}
    <FormField required label="Minutes" control={<Input required id={mobile ? "plan-duration-mobile" : "plan-duration"} aria-label="Minutes" type="number" min="1" max="720" step="1" disabled={placementDraftLocked} value={duration} onChange={(event) => changePlacementDuration(event.target.value)} />} />
    {selectedPlacementItem && canUseDurationEstimate && (
      <div className="plan-estimate-from-duration">
        <p>{t(planningCopy.useDurationEstimateHelp)}</p>
        <Button type="button" variant="secondary" disabled={placementDraftLocked || estimateMutation.isPending || scheduleApplyState === "uncertain"}
          onClick={() => estimateMutation.mutate({ id: selectedPlacementItem.id, remainingMinutes: durationMinutes, reason: "new_information" })}>
          {t(planningCopy.useDurationAsEstimate, { minutes: durationMinutes })}
        </Button>
        {estimateMutation.isError && <p role="alert">{t(planningCopy.estimateRejected)}</p>}
      </div>
    )}
    {energyHint && !assignWithoutStart && <div className="energy-suggestion" aria-label="Morning energy suggestion"><div><span className="card-kicker">MORNING WINDOW</span><strong>This looks like deep work.</strong><p>The planner heuristic protects higher-focus work earlier in the day, when the morning window is still open.</p></div><Button type="button" variant="secondary" size="sm" disabled={placementDraftLocked} onClick={() => changePlacementStart("09:00")}>Use 09:00</Button></div>}
    {!mobile && !assignWithoutStart && <Button ref={previewButtonRef} data-testid={selectors.planPage.previewPlacement} type="button" className="secondary-action" variant="secondary" onClick={() => void previewNext()} disabled={placementPreviewDisabled} pending={placing} pendingLabel="Checking…">{proposalApplyState === "stale" ? t(strings.pages.plan.applyRecovery.refreshProposal) : t(strings.pages.plan.applyRecovery.previewPlacement)}</Button>}
    {!mobile && assignWithoutStart && <Button type="button" className="primary-action" onClick={() => void assignToDay()} disabled={dateAssignmentDisabled}>{datedActionLabel}</Button>}
    <div className="plan-placement-timing">
      <Checkbox id={mobile ? "plan-date-only-mobile" : "plan-date-only"} checked={assignWithoutStart} disabled={placementDraftLocked} onCheckedChange={(checked) => { setAssignWithoutStart(checked === true); discardPlacementPreview(); }} />
      <label htmlFor={mobile ? "plan-date-only-mobile" : "plan-date-only"}>{t(planningCopy.withoutStart)}</label>
    </div>
    {datedError && <p role="alert" className="plan-placement-timing">{datedError}</p>}
    {!mobile && proposal?.state === "feasible" && proposalApplyState !== "stale" && <Button ref={acceptButtonRef} data-testid={selectors.planPage.placementApply} type="button" className="primary-action" onClick={() => void placeNext()} disabled={placementApplyDisabled} pending={placing} pendingLabel="Placing…">{proposalApplyState === "uncertain" ? t(strings.pages.plan.applyRecovery.retrySameApply) : `Accept ${clock(proposal.startMinutes)}`}</Button>}
    {!mobile && (work.data?.filter((item) => Number(item.remainingMinutes) > 0).length ?? 0) >= 2 && <Button data-testid={selectors.planPage.backlogPreview} type="button" className="secondary-action" variant="secondary" onClick={previewBacklog} disabled={backlogPreviewDisabled} pending={placing} pendingLabel="Checking…">{legacyBacklogStale ? t(strings.pages.plan.applyRecovery.refreshBacklogProposal) : "Preview next 3"}</Button>}
    {mobile && proposal && <div data-testid={selectors.planPage.placementProposal} className={`placement-proposal ${proposal.state}`} role="status"><span className="card-kicker">{proposal.state === "feasible" ? "PROPOSED · NOT ACCEPTED" : "NO FEASIBLE SLOT"}</span><strong>{placementSummary}</strong>{proposal.state === "feasible" && <p className="placement-diff"><span>Requested {clock(proposal.requestedStartMinutes)}</span><span aria-hidden="true">→</span><span>Proposed {clock(proposal.startMinutes)}</span></p>}<p>{proposal.reason}</p>{proposalApplyState === "stale" && <p>{t(strings.pages.plan.applyRecovery.staleDetails)}</p>}{proposalApplyState === "uncertain" && <p>{t(strings.pages.plan.applyRecovery.uncertainDetails)}</p>}<small>{t(strings.pages.plan.applyRecovery.confirmationBoundary)}</small></div>}
  </div>;
  const estimateEditor = (mobile = false) => <form id={mobile ? "plan-estimate-form" : "plan-estimate-inline-form"} className={`plan-estimate-editor${mobile ? " plan-estimate-sheet" : ""}`} onSubmit={(event) => {
    event.preventDefault();
    if (selectedPlacementItem && !placementDraftLocked && scheduleApplyState !== "uncertain" && !estimateMutation.isPending) {
      estimateMutation.mutate({ id: selectedPlacementItem.id, remainingMinutes: Number(estimateMinutes), reason: estimateReason });
    }
  }}>
    <div><span className="card-kicker">LEARNING SIGNAL</span><h2>Keep the estimate honest</h2><p>When the shape of work changes, record the new remaining effort and why. The original estimate stays intact for calibration.</p></div>
    <FormField label="Work item" control={<Select aria-label="Estimate work item" disabled={placementDraftLocked} value={selectedWorkItem || firstWorkItem?.id} onChange={(event) => { const id = event.target.value; selectPlacementItem(id); setEstimateMinutes(String(work.data?.find((item) => item.id === id)?.remainingMinutes ?? 0)); }} options={(work.data ?? []).map((item) => ({ value: item.id, label: item.title }))} />} />
    <FormField required label="Remaining minutes" control={<Input required aria-label="Remaining minutes" type="number" min="0" max="10080" step="1" value={estimateMinutes} onChange={(event) => setEstimateMinutes(event.target.value)} />} />
    <FormField label="Why did it change?" control={<Select aria-label="Estimate change reason" value={estimateReason} onChange={(event) => setEstimateReason(event.target.value)} options={[{ value: "new_information", label: "New information" }, { value: "scope_changed", label: "Scope changed" }, { value: "blocked", label: "Blocked" }, { value: "better_understood", label: "Better understood" }]} />} />
    <button type="submit" hidden aria-hidden="true" />
    {!mobile && <Button type="button" className="primary-action" onClick={submitForm("plan-estimate-inline-form")}
      pending={estimateMutation.isPending} pendingLabel={t(strings.overlay.remembering)}
      disabled={placementDraftLocked || scheduleApplyState === "uncertain" || estimateMutation.isPending || estimateMinutes === ""}>
      {t(strings.overlay.saveEstimate)}
    </Button>}
  </form>;
  const routinePanel = (mobile = false) => {
    const headingId = mobile ? "plan-routines-mobile-heading" : "plan-routines-heading";
    return <section className={`plan-routines${mobile ? " plan-routines-sheet" : ""}`} aria-labelledby={headingId}>
      <div><span className="card-kicker">RHYTHM</span><h2 id={headingId}>Routines that leave room</h2><p>Fixed appointments and flexible frequency are kept distinct. Occurrences are generated in local time; they do not silently become accepted work blocks.</p></div>
      {routines.data?.length ? <div className="routine-list">{routines.data.map((routine) => <article key={routine.id}><strong>{routine.title}</strong><span>{routine.kind} · {Number(routine.durationMinutes)} min · {routine.timezone}</span></article>)}</div> : <EmptyState className="planner-empty-state" title="No routines yet. Add a small rhythm only when it helps the week." />}
      {routineOccurrences.data?.length ? <div className="routine-occurrences" aria-label="Upcoming routine occurrences">
        {routineOccurrences.data.slice(0, 5).map((occurrence) => {
          const routine = routines.data?.find((candidate) => candidate.id === occurrence.routineId);
          const temporalNote = occurrence.temporalAdjustment === "shifted_forward"
            ? "Moved forward for daylight saving"
            : occurrence.temporalAdjustment === "earlier_fold" ? "First occurrence of a repeated time" : "";
          return <div key={`${occurrence.routineId}-${occurrence.localDate}`}>
            <span>{occurrence.localDate} · {clock(Number(occurrence.startMinute))} · {Number(occurrence.durationMinutes)} min · {occurrence.title}{temporalNote && ` · ${temporalNote}`}</span>
            <span className="routine-occurrence-actions">
              <Button type="button" variant="secondary" size="sm" shape="square" onClick={() => routine && rescheduleMutation.mutate({ routineId: occurrence.routineId, localDate: occurrence.localDate, startMinute: Math.min(1439, Number(occurrence.startMinute) + 30), expectedRevision: routine.revision })} disabled={rescheduleMutation.isPending || skipMutation.isPending || !routine}>Move +30m</Button>
              <Button type="button" variant="secondary" size="sm" shape="square" onClick={() => routine && skipMutation.mutate({ routineId: occurrence.routineId, localDate: occurrence.localDate, expectedRevision: routine.revision })} disabled={rescheduleMutation.isPending || skipMutation.isPending || !routine}>Skip once</Button>
            </span>
          </div>;
        })}
      </div> : null}
      <form id={mobile ? "plan-routine-form" : undefined} className="routine-form" onSubmit={addRoutine}><FormField label="Routine title" required control={<Input aria-label="Routine title" value={routineTitle} onChange={(event) => setRoutineTitle(event.target.value)} />} /><FormField label="Type" control={<Select aria-label="Routine type" value={routineKind} onChange={(event) => {
        const kind = event.currentTarget.value;
        if (kind === "fixed" || kind === "flexible") setRoutineKind(kind);
      }} options={[{ value: "fixed", label: "Fixed recurrence" }, { value: "flexible", label: "Flexible frequency" }]} />} /><FormField label="Routine start" control={<Input aria-label="Routine start" type="time" value={routineStart} onChange={(event) => setRoutineStart(event.target.value)} />} /><FormField label="Routine minutes" control={<Input aria-label="Routine minutes" type="number" min="1" max="480" value={routineDuration} onChange={(event) => setRoutineDuration(event.target.value)} />} /><fieldset className="routine-days" aria-label="Eligible weekdays"><legend>Eligible weekdays</legend>{[1,2,3,4,5,6,7].map((day) => <div className="routine-day" key={day}><Checkbox aria-label={`${["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"][day - 1]} eligible`} checked={routineWeekdays.includes(day)} onCheckedChange={(checked) => setRoutineWeekdays((days) => checked ? [...days, day].sort() : days.filter((candidate) => candidate !== day))} /><span aria-hidden="true">{["M","T","W","T","F","S","S"][day - 1]}</span></div>)}</fieldset>{mobile ? <button type="submit" hidden aria-hidden="true" /> : <Button className="primary-action" type="submit" disabled={routineCreationDisabled} pending={routineMutation.isPending} pendingLabel="Saving…">Add routine</Button>}</form>
      {routineMessage && <p role="status" className="plan-message">{routineMessage}</p>}
    </section>;
  };
  const hasBacklog = (work.data?.filter((item) => Number(item.remainingMinutes) > 0).length ?? 0) >= 2;
  const mobilePlacementActions = assignWithoutStart
    ? overlayActions({ id: "assign-dated", label: datedActionLabel, onSelect: () => void assignToDay(), disabled: dateAssignmentDisabled, primary: true })
    : proposal?.state === "feasible" && proposalApplyState !== "stale"
    ? overlayActions(
      { id: "accept-placement", label: placing ? t(strings.overlay.placing) : proposalApplyState === "uncertain" ? t(strings.overlay.retryApply) : t(strings.overlay.accept, { time: clock(proposal.startMinutes) }), onSelect: () => void placeNext(), disabled: placementApplyDisabled, primary: true, testId: selectors.planPage.placementApply },
      { id: "preview-placement", label: placing ? t(strings.overlay.checking) : t(strings.overlay.preview), onSelect: () => void previewNext(), disabled: placementPreviewDisabled },
      ...(hasBacklog ? [{ id: "preview-backlog", label: placing ? t(strings.overlay.checking) : legacyBacklogStale ? t(strings.overlay.refreshBacklog) : t(strings.overlay.previewBacklog), onSelect: previewBacklog, disabled: backlogPreviewDisabled, testId: selectors.planPage.backlogPreview }] as const : [] as const),
    )
    : overlayActions(
      { id: "preview-placement", label: placing ? t(strings.overlay.checking) : proposalApplyState === "stale" ? t(strings.overlay.refresh) : t(strings.overlay.preview), onSelect: () => void previewNext(), disabled: placementPreviewDisabled, primary: true, testId: selectors.planPage.previewPlacement },
      ...(hasBacklog ? [{ id: "preview-backlog", label: placing ? t(strings.overlay.checking) : legacyBacklogStale ? t(strings.overlay.refreshBacklog) : t(strings.overlay.previewBacklog), onSelect: previewBacklog, disabled: backlogPreviewDisabled, testId: selectors.planPage.backlogPreview }] as const : [] as const),
    );
  const mobileEstimateActions = overlayActions({ id: "save-estimate", label: estimateMutation.isPending ? t(strings.overlay.remembering) : t(strings.overlay.saveEstimate), onSelect: submitForm("plan-estimate-form"), disabled: estimateMutation.isPending || estimateMinutes === "", primary: true, testId: "plan-save-estimate" });
  const mobileRoutineActions = overlayActions({ id: "add-routine", label: routineMutation.isPending ? t(strings.overlay.saving) : t(strings.overlay.addRoutine), onSelect: submitForm("plan-routine-form"), disabled: routineCreationDisabled, primary: true, testId: "plan-add-routine" });

  return <ObservatoryScene kind="plan"><section className="planner-surface plan-surface" data-testid={selectors.pages.plan} aria-labelledby="plan-heading">
    <AdaptivePageHeader className="planner-page-header" headingId="plan-heading" eyebrow="A day you can keep" title="Plan" description="Place focused work on the schedule. Capacity reflects accepted allocations." leading={<span className="planner-page-mark" aria-hidden="true"><CalendarDays size={21} /></span>} />
    <div className="source-intent-entry source-intent-actions">
      <Link className="source-intent-link" to="/plan/source-intents?source=agent-manager">{t(strings.sourceIntake.agentManager)}</Link>
      <Link className="source-intent-link" to="/plan/source-intents?source=nutrition-planner">{t(strings.sourceIntake.nooch)}</Link>
      <Link className="source-intent-link" to="/plan/source-intents?source=content-desk">{t(strings.sourceIntake.contentDesk)}</Link>
      <Link className="source-intent-link" to="/plan/source-intents?source=agent-work">{t(strings.sourceIntake.fixture)}</Link>
      <ScheduleRangeRclHandoff />
    </div>
    {plan.isLoading && <p role="status">Calculating today’s plan…</p>}
    {(plan.isError || (plan.isSuccess && !workspaceDayReady)) && <p role="alert">Today’s plan is unavailable right now.</p>}
    {plan.data && <>
      <div className="plan-view-controls">
        <div className={`plan-view-switcher ${isMobile ? "plan-view-switcher-mobile" : ""}`} role="tablist" aria-label="Planning view">
          <Button type="button" variant={view === "day" ? "primary" : "secondary"} role="tab" aria-selected={view === "day"} onClick={() => setView("day")}>Day</Button>
          <Button type="button" variant={view === "week" ? "primary" : "secondary"} role="tab" aria-selected={view === "week"} onClick={() => setView("week")}>Week</Button>
          {!compactViewControls && <>
            <Button type="button" variant={view === "agenda" ? "primary" : "secondary"} role="tab" aria-selected={view === "agenda"} onClick={() => setView("agenda")}>Agenda</Button>
            <Button type="button" variant={view === "month" ? "primary" : "secondary"} role="tab" aria-selected={view === "month"} data-testid="calendar-month-view" onClick={() => setView("month")}>Month</Button>
            <Button type="button" variant={view === "timeline" ? "primary" : "secondary"} role="tab" aria-selected={view === "timeline"} onClick={() => setView("timeline")}>Timeline</Button>
            <Button type="button" variant={view === "capacity" ? "primary" : "secondary"} role="tab" aria-selected={view === "capacity"} onClick={() => setView("capacity")}>Capacity</Button>
            <Button type="button" variant={view === "commitments" ? "primary" : "secondary"} role="tab" aria-selected={view === "commitments"} onClick={() => setView("commitments")}>Commitments</Button>
            <Button type="button" variant={view === "forecast" ? "primary" : "secondary"} role="tab" aria-selected={view === "forecast"} onClick={() => setView("forecast")}>Outlook</Button>
          </>}
          {compactViewControls && <Button type="button" variant="secondary" role="tab" aria-haspopup="dialog" aria-expanded={mobileMoreOpen} data-testid="calendar-month-mobile-more" onClick={() => setMobileMoreOpen(true)}>More</Button>}
        </div>
        {!isMobile && work.data && firstWorkItem && <Button type="button" className="plan-desktop-place-action primary-action" onClick={revealPlacement}>+ Place work</Button>}
      </div>
      {/* rcl-region:v1 scenario=personal-planner page=plan id=schedule-range */}
      <ScheduleRangeRegion
        visible={Boolean(canComposeSchedule || scheduleResult || scheduleFeedback || scheduleBackground.job || scheduleBackground.busy || scheduleBackground.commandError)}
        slots={{
          composer: canComposeSchedule && <>
            <Button ref={scheduleComposerTrigger} type="button" variant="secondary" aria-expanded={scheduleComposerOpen} aria-controls={scheduleComposerOpen ? "schedule-composer" : undefined}
              disabled={schedulePreviewLocked || !workspaceDayReady} onClick={() => {
                setScheduleComposerOpen(!scheduleComposerOpen);
                setScheduleFeedback("");
              }}>
              {t(scheduleComposerOpen ? strings.scheduleRange.close : strings.scheduleRange.heading)}
            </Button>
            {scheduleComposerOpen && <ScheduleComposer today={workspaceDate} initialDate={firstScheduleDate}
              initialDays={view === "month" ? 28 : view === "week" ? 7 : 1}
              initialTime={startTime || "09:00"} disabled={schedulePreviewLocked || !workspaceDayReady} pending={placing}
              onPreview={(input) => workspaceDayReady && void runSchedulePreview(input)} />}
          </>,
          "job-status": <ScheduleJobStatus background={scheduleBackground} reviewDisabled={schedulePreviewLocked}
            reviewed={Boolean(scheduleProposal && scheduleBackground.job?.proposal?.id === scheduleProposal.id)} onReview={reviewScheduleJob} />,
          feedback: scheduleFeedback && <p role="alert" className="plan-message">{scheduleFeedback}</p>,
          proposal: scheduleResult && <SchedulePreview proposal={scheduleResult.proposal} start={scheduleResult.input.localDate}
            expanded={scheduleResult.input.horizonDays !== undefined} selected={selectedBacklogItems}
            pending={placing} disabled={savingSessionPolicy || datedSaveUncertain || proposalApplyState === "uncertain" || undoMutation.isPending || scheduleBackground.busy
              || (canComposeSchedule && scheduleComposerOpen)} state={scheduleApplyState} focusRef={schedulePreviewRef}
            onSelect={(id, include) => setSelectedBacklogItems((items) => include ? [...items, id] : items.filter((item) => item !== id))}
            onSelectAll={setSelectedBacklogItems}
            onApply={() => void applyBacklog()} onRefresh={refreshSchedulePreview}
            onDiscard={scheduleResult.jobId ? discardScheduleJob : undefined} discarding={scheduleBackground.canceling} />,
        }}
      />
      {view === "day" && (isMobile ? (
        <div className="plan-mobile-capacity" aria-label={capacityLabel}>
          <div><span className="card-kicker">{capacityScope}</span><strong>{t(capacityCopy.minutes, { minutes: spareMinutes })} <small>{t(capacityCopy.safeSpare)}</small></strong></div>
          <span className="plan-mobile-capacity-ring" aria-hidden="true" style={{ background: `conic-gradient(var(--color-accent) ${Math.min(100, occupiedPercent)}%, color-mix(in srgb, var(--color-muted-foreground) 18%, transparent) 0)` }}><span>{occupiedPercent}%</span></span>
        </div>
      ) : (
        <div className="plan-capacity-strip" aria-label={capacityScope}>
          <div><span className="card-kicker">{t(capacityCopy.occupied)}</span><strong>{t(capacityCopy.minutes, { minutes: occupiedMinutes })}</strong></div>
          <div><span className="card-kicker">{t(capacityCopy.budget)}</span><strong>{t(capacityCopy.minutes, { minutes: budgetMinutes })}</strong></div>
          <div><span className="card-kicker">{t(capacityCopy.safeSpare)}</span><strong>{t(capacityCopy.minutes, { minutes: spareMinutes })}</strong></div>
        </div>
      ))}
      {view === "day" && workspaceDate && <PortfolioDayDeadlines workspaceDate={workspaceDate} timezone={workspaceTimezone} />}
      {isMobile && view === "day" && work.data && firstWorkItem && typeof document !== "undefined" && createPortal(<div className="plan-mobile-action-bar" aria-label="Plan actions"><Button data-testid={selectors.planPage.openPlacement} type="button" className="primary-action" onClick={revealPlacement}>+ Place work</Button><Button type="button" variant="secondary" aria-label="More planning views" onClick={() => setMobileMoreOpen(true)}>⋯</Button></div>, document.body)}
      {isMobile && firstWorkItem && <Dialog open={mobilePlacementOpen} title="Plot work on today’s chart" description="Preview the route first. Nothing is accepted until you confirm the proposed time." onClose={() => setMobilePlacementOpen(false)} closeLabel="Close placement" contentClassName="plan-placement-dialog" actions={mobilePlacementActions}>{placementForm(true)}</Dialog>}
      {compactViewControls && <Dialog open={mobileMoreOpen} title="More planning views" description="Open one supporting view without crowding the day plan." onClose={() => setMobileMoreOpen(false)} closeLabel="Close planning views" contentClassName="plan-more-dialog"><div className="plan-more-grid">{mobilePlanViews.map(({ view: nextView, label, Icon }) => <Button key={nextView} type="button" variant={view === nextView ? "primary" : "secondary"} data-testid={nextView === "month" ? "calendar-month-view" : undefined} icon={<Icon size={18} aria-hidden="true" />} onClick={() => selectMobileView(nextView)}>{label}</Button>)}{isMobile && <><Button type="button" variant="secondary" icon={<Repeat2 size={18} aria-hidden="true" />} onClick={() => { setMobileMoreOpen(false); setMobileRoutinesOpen(true); }}>Routines</Button><Button type="button" variant="secondary" icon={<TimerReset size={18} aria-hidden="true" />} onClick={() => { setMobileMoreOpen(false); setMobileEstimateOpen(true); }}>Update estimate</Button></>}</div></Dialog>}
      {isMobile && firstWorkItem && <Dialog open={mobileEstimateOpen} title="Update the estimate" description="Record what changed without rewriting the original prediction." onClose={() => setMobileEstimateOpen(false)} closeLabel="Close estimate editor" contentClassName="plan-estimate-dialog" actions={mobileEstimateActions}>{estimateEditor(true)}</Dialog>}
      {isMobile && <Dialog open={mobileRoutinesOpen} title="Routines" description="Shape recurring rhythms without crowding today’s chart." onClose={() => setMobileRoutinesOpen(false)} closeLabel="Close routines" contentClassName="plan-routines-dialog" actions={mobileRoutineActions}>{routinePanel(true)}</Dialog>}
      {view === "capacity" && <section className="plan-capacity-view" aria-labelledby="plan-capacity-heading">
        <div className="plan-capacity-intro"><h2 id="plan-capacity-heading">{t(capacityCopy.heading)}</h2></div>
        <div className="plan-capacity-meter" aria-label={capacityLabel}>
          <div className="plan-capacity-meter-track"><span style={{ width: `${Math.min(100, occupiedPercent)}%` }} /></div>
          <div><span>{t(capacityCopy.occupied)} · {t(capacityCopy.minutes, { minutes: occupiedMinutes })}</span><span>{t(capacityCopy.safeSpare)} · {t(capacityCopy.minutes, { minutes: spareMinutes })}</span></div>
        </div>
        <div className="plan-capacity-grid">
          {plan.data.wholeDay ? <CapacityBreakdown label={t(capacityCopy.wholeDay)} capacity={plan.data.wholeDay} /> : <article>
            <h3 className="card-kicker">{t(capacityCopy.effort)}</h3><strong>{t(capacityCopy.minutes, { minutes: plan.data.plannedMinutes })}</strong>
          </article>}
          {plan.data.remainingToday && <CapacityBreakdown label={t(capacityCopy.remainingToday)} capacity={plan.data.remainingToday} />}
        </div>
        {(plan.data.externalEventCount > 0 || plan.data.externalFreshness) && <p className="plan-capacity-freshness">
          {plan.data.externalEventCount > 0 && <>
            {t(capacityCopy.provider)} · {t(capacityCopy.minutes, { minutes: plan.data.externalBusyMinutes })} · <span>{t(capacityCopy.providerHolds, { count: plan.data.externalEventCount })}</span>
          </>}
          {plan.data.externalEventCount > 0 && plan.data.externalFreshness && " · "}
          {plan.data.externalFreshness && <span>{t(capacityCopy.providerFreshness, { freshness: plan.data.externalFreshness })}</span>}
        </p>}
        <div className="plan-capacity-list">
          <div><span className="card-kicker">ACCEPTED ALLOCATIONS</span><strong>{plan.data.allocations.length ? "What is already spoken for" : "A clear day"}</strong></div>
          {plan.data.allocations.length ? <ul>{plan.data.allocations.slice().sort((left, right) => Number(left.startMinutes) - Number(right.startMinutes)).map((entry) => <li key={entry.id}><span>{entry.dated ? t(planningCopy.withoutStart) : clock(Number(entry.startMinutes))} · {entry.title}</span><small>{Number(entry.durationMinutes)} min · {entry.sourceLabel || "Personal Planner"}{entry.locked && ` · ${t(planningCopy.locked)}`}</small></li>)}</ul> : <p>No accepted work is taking space yet. Return to Day when you are ready to place the next step.</p>}
        </div>
      </section>}
      {view === "forecast" && <section className="plan-capacity-view plan-forecast-view" aria-labelledby="plan-forecast-heading"><div className="plan-capacity-intro"><span className="card-kicker">OUTLOOK, NOT PROMISE</span><h2 id="plan-forecast-heading">See what the shared resource can carry.</h2><p>These are deterministic central and cautious scenarios over known remaining work. They are not probabilities, and they never rewrite an accepted schedule or commitment.</p></div>{forecast.isFetching && <p role="status">{forecast.data ? "Updating outlook. Showing the previous result." : "Calculating outlook…"}</p>}{forecast.isError && <p role="alert">{forecast.data ? "Could not refresh the outlook. Showing the previous result." : "The outlook is unavailable right now."}</p>}{forecast.data && <><div className="plan-forecast-summary"><article><span className="card-kicker">CENTRAL SCENARIO</span><strong>{forecast.data.centralFinish || (forecast.data.resultState === "blocked_unknown_release" ? t(strings.workPrerequisites.blockedFinish) : "Not enough known effort")}</strong><p>{forecast.data.resultState === "blocked_unknown_release" ? t(strings.workPrerequisites.blockedFinish) : forecast.data.resultState.replace(/_/g, " ")}</p></article><article><span className="card-kicker">CAUTIOUS SCENARIO</span><strong>{forecast.data.cautiousFinish || "Not available"}</strong><p>{forecast.data.riskState.replace(/_/g, " ")}</p></article></div><div className="plan-forecast-explanation"><span className="card-kicker">WHY THIS OUTLOOK</span><p>{forecast.data.explanation}</p>{forecast.data.blockedWorkCount > 0n && <p>{t(strings.workPrerequisites.blockedCount, { count: Number(forecast.data.blockedWorkCount) })}</p>}<small>Horizon {forecast.data.horizonStart} → {forecast.data.horizonEnd} · {Number(forecast.data.knownWorkMinutes)} min known work · {Number(forecast.data.reserveMinutes)} min protected reserve · Provider freshness: {forecast.data.freshness}</small></div><InitiativeOutlook forecast={forecast.data} />{forecast.data.changeExplanation && <div className="plan-forecast-change" role="status"><span className="card-kicker">WHAT CHANGED</span><p>{forecast.data.changeExplanation}</p></div>}{forecast.data.commitmentOutlooks.length > 0 && <div className="plan-forecast-commitments"><span className="card-kicker">PROMISE CHECK</span><strong>Promise and outlook, side by side</strong><ul>{forecast.data.commitmentOutlooks.map((commitment) => <li key={commitment.id}><div><b>{commitment.result}</b><small>Promised {commitment.promisedBoundary} · forecast {commitment.forecastFinish || "unknown"}</small></div><span data-risk={commitment.riskState}>{commitment.riskState.replace(/_/g, " ")}</span><p>{commitment.explanation}</p></li>)}</ul></div>}{forecastHistory.isLoading && <p role="status">Loading recent outlooks…</p>}{forecastHistory.isError && <p role="alert">Recent outlook history is unavailable.</p>}{!forecastHistory.isLoading && !forecastHistory.isError && <div className="plan-forecast-history"><span className="card-kicker">RECENT OUTLOOKS</span>{forecastHistory.data?.length ? <ul>{forecastHistory.data.map((snapshot) => <li key={snapshot.id}><div><b>{snapshot.generatedAt ? new Date(snapshot.generatedAt).toLocaleString() : "Snapshot"}</b><small>{snapshot.horizonStart} → {snapshot.horizonEnd} · {snapshot.resultState.replace(/_/g, " ")}</small></div><span data-risk={snapshot.riskState}>{snapshot.riskState.replace(/_/g, " ")}</span><p>Central {snapshot.centralFinish || "not available"} · cautious {snapshot.cautiousFinish || "not available"}</p>{snapshot.changeExplanation && <small>{snapshot.changeExplanation}</small>}</li>)}</ul> : <p>No forecast snapshots yet. Generate an outlook to start the history.</p>}</div>}</>}</section>}
      {view === "commitments" && <><CommitmentsView commitments={commitments} selectedId={selectedCommitment} timezone={workspaceDayReady ? workspaceTimezone : ""} /><PortfolioPlanning /></>}
      {view !== "month" && view !== "capacity" && view !== "commitments" && view !== "forecast" && plan.data.allocations.length === 0 && <EmptyState className="planner-empty-state" title="No accepted allocations yet. Place the next work item when you are ready." />}
      {!isMobile && view !== "capacity" && view !== "commitments" && view !== "forecast" && work.data && firstWorkItem && placementForm()}
      {!isMobile && view === "day" && work.data && firstWorkItem && estimateEditor()}
      {!isMobile && proposal && <div data-testid={selectors.planPage.placementProposal} className={`placement-proposal ${proposal.state}`} role="status"><span className="card-kicker">{proposal.state === "feasible" ? "PROPOSED · NOT ACCEPTED" : "NO FEASIBLE SLOT"}</span><strong>{placementSummary}</strong>{proposal.state === "feasible" && <p className="placement-diff"><span>Requested {clock(proposal.requestedStartMinutes)}</span><span aria-hidden="true">→</span><span>Proposed {clock(proposal.startMinutes)}</span></p>}<p>{proposal.reason}</p>{proposalApplyState === "stale" && <p>{t(strings.pages.plan.applyRecovery.staleDetails)}</p>}{proposalApplyState === "uncertain" && <p>{t(strings.pages.plan.applyRecovery.uncertainDetails)}</p>}<small>{t(strings.pages.plan.applyRecovery.confirmationBoundary)}</small></div>}
      {view === "day" && day.timed.length > 0 && <div className="plan-timeline" aria-label="Today’s accepted schedule" style={timelineStyle}><div className="plan-timeline-scale" aria-hidden="true" style={{ gridTemplateColumns: `repeat(${day.endHour - day.startHour + 1}, minmax(0, 1fr))` }}>{Array.from({ length: day.endHour - day.startHour + 1 }, (_, index) => <span key={index}>{clock((day.startHour + index) * 60)}</span>)}</div>{day.timed.map(({ entry, lane, start, end }) => {
        const detail = { id: entry.id, title: entry.title, start: clock(Number(entry.startMinutes)), duration: Number(entry.durationMinutes), source: entry.sourceLabel || "Personal Planner" };
        const occupied = end - start;
        const compact = occupied < 60 && !isMobile;
        const setup = entry.setupMinutes > 0 ? t(strings.scheduleWorkPolicy.setupDuration, { minutes: entry.setupMinutes }) : "";
        const durationLabel = `${detail.duration} min${setup}`;
        const lockLabel = entry.locked ? t(planningCopy.locked) : "";
        const blockLabel = [entry.title, detail.start, `${detail.duration} minutes${setup}`, lockLabel].filter(Boolean).join(", ");
        const open = selectedAllocation?.id === entry.id;
        return <Popover key={entry.id} open={open} onOpenChange={(next) => setSelectedAllocation(next ? detail : null)} placement="bottom-start" responsive="auto">
          <PopoverParts.Trigger asChild aria-label={blockLabel}>
            <button type="button" className={`plan-block${compact ? " plan-block-compact" : ""}`} title={entry.title} data-full-title={lockLabel ? `${entry.title} · ${lockLabel}` : entry.title} style={{ left: `${(start - day.startHour * 60) / timelineMinutes * 100}%`, width: `${Math.max(.5, occupied / timelineMinutes * 100)}%`, top: `${2.35 + lane * 7}rem` }}>
              <span>{detail.start} · {durationLabel}</span>
              <strong className="plan-block-title">{entry.locked && <Lock className="plan-block-lock" size={14} aria-hidden="true" />}{compact ? `${detail.duration}m` : entry.title}</strong>
              <small>{detail.source}</small>
            </button>
          </PopoverParts.Trigger>
          <PopoverParts.Content className="timeline-detail plan-detail" aria-label="Accepted allocation details" initialFocus="none">
            <div><strong>{detail.title}</strong><TimelineDetailClose active={open} label="Close allocation details" onClose={() => setSelectedAllocation(null)} /></div>
            <p>{detail.start} · {durationLabel}</p>
            <small>{detail.source}{lockLabel && ` · ${lockLabel}`}</small>
            <Button type="button" variant="secondary" size="sm" onClick={() => { setSelectedAllocation(null); setEditingAllocation(entry); }}>{t(planningCopy.adjustPlacement)}</Button>
          </PopoverParts.Content>
        </Popover>;
      })}</div>}
      {view === "day" && <DatedAllocations allocations={day.dated} onEdit={setEditingAllocation} />}
      {view === "forecast" && workspaceDayReady && (
        <ForecastWhatIf
          localDate={workspaceDate}
          timezone={workspaceTimezone}
          horizonDays={28}
          workItems={work.data}
          commitments={commitments.data}
          currentForecast={forecast.data}
        />
      )}
      {editingAllocation && <AllocationEditor key={editingAllocation.id} allocation={editingAllocation} onClose={() => setEditingAllocation(null)} onSaved={finishAllocationEdit} onRefresh={finishAllocationEdit} />}
      {view === "month" && workspaceDate && <CalendarMonth key={JSON.stringify([selectedCalendarEvent, calendarInitialDate, nutritionHandoff?.origin.workspace_id, nutritionHandoff?.origin.source_event_id, nutritionHandoffError])}
        workspaceDate={workspaceDate} timezone={workspaceDayReady ? workspaceTimezone : ""} initialDate={calendarInitialDate} eventId={selectedCalendarEvent} nutritionHandoff={nutritionHandoff} nutritionHandoffError={nutritionHandoffError} onEditAllocation={setEditingAllocation} commitments={commitments.data ?? []} commitmentsLoading={commitments.isLoading} commitmentsUnavailable={commitments.isError} onPreviewWork={previewDueWork} previewDisabled={!canUseSchedulePreview || !workspaceDayReady} />}
      {view === "month" && <PortfolioSchedule />}
      {view === "day" && workspaceDate && <CommitmentDeadlineList commitments={commitments.data ?? []} workspaceDate={workspaceDate} calendarTimezone={workspaceTimezone} loading={commitments.isLoading} unavailable={commitments.isError} onPreviewWork={previewDueWork} previewDisabled={!canUseSchedulePreview || !workspaceDayReady} />}
      {showsRangeView && <CommitmentDeadlineList commitments={commitments.data ?? []} workspaceDate={workspaceDate} calendarTimezone={workspaceTimezone} startDate={range.start} endDateExclusive={range.end} loading={commitments.isLoading} unavailable={commitments.isError} onPreviewWork={previewDueWork} previewDisabled={!canUseSchedulePreview || !workspaceDayReady} />}
      {showsRangeView && <PortfolioRangeDeadlines workspaceDate={workspaceDate} timezone={workspaceTimezone} startDate={range.start} endDateExclusive={range.end} />}
      {showsRangeView && <RangeView view={view} query={rangeQuery.data?.allocations ?? []} loading={rangeQuery.isLoading} error={rangeQuery.isError || !workspaceDayReady} />}
      {!isMobile && routinePanel()}
      {message && <p role="status" className="plan-message">{message}</p>}
      {lastAppliedProposal && (
        <Button type="button" variant="secondary" onClick={() => undoMutation.mutate(lastAppliedProposal)} disabled={placing || undoMutation.isPending}>
          {undoMutation.isError ? t(planningCopy.retryUndo) : t(planningCopy.undo)}
        </Button>
      )}
      {undoMutation.isError && <p role="alert">{t(planningCopy.undoUnconfirmed)}</p>}
      {reversePreview.length > 0 && (
        <section className="plan-capacity-list" aria-label={t(planningCopy.reverseRegion)}>
          <ul>
            {reversePreview.map((entry) => (
              <li key={entry.id}>
                <span>{entry.title}</span>
                <small>{entry.localDate} · {entry.dated ? t(planningCopy.withoutStart) : clock(entry.startMinutes)} · {entry.durationMinutes} min</small>
              </li>
            ))}
          </ul>
        </section>
      )}
      <p className="plan-boundary">Accepted placement is durable schedule state. Completing focus does not silently mark an allocation or work item complete.</p>
    </>}
  </section></ObservatoryScene>;
}


function CapacityBreakdown({ label, capacity }: { label: string; capacity: ListTodayAllocationsResponse_CapacityTotals }) {
  const { t } = useTranslation();
  const totals = [
    [capacityCopy.potential, capacity.potentialCapacityMinutes],
    [capacityCopy.reserve, capacity.reserveMinutes],
    [capacityCopy.budget, capacity.allocatableBudgetMinutes],
    [capacityCopy.occupied, capacity.plannedOccupancyMinutes],
    [capacityCopy.safeSpare, capacity.safeSpareMinutes],
    [capacityCopy.unallocated, capacity.unallocatedRoomMinutes],
  ] as const;
  const deductions = [
    [capacityCopy.windows, capacity.availabilityMinutes],
    [capacityCopy.protected, capacity.protectedMinutes],
    [capacityCopy.fixed, capacity.fixedBusyMinutes],
    [capacityCopy.cap, capacity.dailyCapMinutes],
    [capacityCopy.earlier, capacity.elapsedOccupancyMinutes],
    [capacityCopy.timed, capacity.timedOccupancyMinutes],
    [capacityCopy.dated, capacity.datedDemandMinutes],
  ] as const;
  return <article aria-label={label}>
    <h3 className="card-kicker">{label}</h3>
    <dl className="plan-capacity-totals">{totals.map(([term, minutes]) => <div key={term}><dt>{t(term)}</dt><dd>{t(capacityCopy.minutes, { minutes })}</dd></div>)}</dl>
    <details className="plan-capacity-deductions">
      <summary>{t(capacityCopy.breakdown)}</summary>
      <dl className="plan-capacity-totals">{deductions.map(([term, minutes]) => <div key={term}><dt>{t(term)}</dt><dd>{t(capacityCopy.minutes, { minutes })}</dd></div>)}</dl>
    </details>
  </article>;
}
