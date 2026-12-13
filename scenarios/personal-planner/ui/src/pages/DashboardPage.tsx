import { startTransition, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { WorkItemStatus, type WorkReadiness } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { selectors } from "../consts/selectors";
import { fetchRoutineOccurrences, fetchTodayAllocations } from "../api/calendar";
import { fetchCurrentFocus, pauseFocus, resumeFocus, startFocus } from "../api/focus";
import { refreshPortfolioSchedule } from "../api/portfolioRead";
import { fetchReminders, fetchTodaySignals } from "../api/review";
import { completeWorkItem, createWorkItem, fetchWorkItems, newWorkItemIdempotencyKey, snoozeWorkItem } from "../api/work";
import { useTheme } from "../theme/ThemeProvider";
import { OBSERVATORY_SCENERY_EVENT, readSceneryPreferences, useObservatoryAutoAppearance, useSampledSceneColors } from "../theme/observatoryAppearance";
import { useChromeContribution } from "@vrooli/react-component-library/ChromeTheme/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { TodayAppearanceControl, TodayCaptureForm, TodayCaptureLink, TodayTaskActions, TodayTimelineBlock, TodayTimelineViewToggle, type TodayTimelineItem } from "../components/TodayControls";
import { PlannerDialog as Dialog } from "../components/PlannerDialog";
import { useWorkspaceSession } from "../features/access/workspaceSession";
import { isPendingWorkCapture, readCaptureStorage, writeCaptureStorage, type PendingWorkCapture } from "../lib/captureStorage";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { placeTimelineLanes, projectDayAllocations } from "../lib/dayAllocations";
import { scheduleDateLabel, scheduleEndDate } from "../lib/scheduleRange";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { ProceduralSky } from "../components/ProceduralSky";
import { DatedAllocations } from "../components/DatedAllocations";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

type TimelineItem = TodayTimelineItem;
const planningCopy = strings.schedulePlanning;
const capacityCopy = strings.capacityAccounting;
const holdCopy = strings.dayHolds;

function canStartWork(readiness: WorkReadiness | undefined, now: Date): boolean {
  return !readiness?.blocked && (!readiness?.readyAfter || Date.parse(readiness.readyAfter) <= now.getTime());
}

/** The Observatory Today surface: a calm, honest read of the live work plan. */
export function DashboardPage() {
  const { t } = useTranslation();
  const { choice, setTheme } = useTheme();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const workspace = useWorkspaceSession()?.workspace;
  const captureRecoveryKey = workspace ? `personal-planner.today-capture.v1:${workspace}` : null;
  const tv = document.documentElement.hasAttribute("data-planner-tv");
  const [sceneryReady, setSceneryReady] = useState(!tv);
  const [now, setNow] = useState(() => new Date());
  const [draftOpen, setDraftOpen] = useState(false);
  const [captureOpen, setCaptureOpen] = useState(false);
  const [captureRequest, setCaptureRequest] = useState(() => {
    const stored = readCaptureStorage(captureRecoveryKey);
    return isPendingWorkCapture(stored) ? stored : null;
  });
  const [captureTitle, setCaptureTitle] = useState(captureRequest?.title ?? "");
  const [captureDescription, setCaptureDescription] = useState(captureRequest?.description ?? "");
  const [captureMinutes, setCaptureMinutes] = useState(captureRequest?.remainingMinutes ? String(captureRequest.remainingMinutes) : "");
  const [captureSource, setCaptureSource] = useState(captureRequest?.sourceLabel ?? "");
  const captureTitleInput = useRef<HTMLInputElement>(null);
  const captureSubmitting = useRef(false);
  const [timelineView, setTimelineView] = useState<"day" | "focus">("day");
  const [selectedTimelineItem, setSelectedTimelineItem] = useState<TimelineItem | null>(null);
  const [sceneryPreferences, setSceneryPreferences] = useState(() => readSceneryPreferences());
  const { data: workItems, isLoading: workLoading, isError: workError } = useQuery({ queryKey: ["work-items"], queryFn: fetchWorkItems });
  const { data: todayPlan, isLoading: planLoading, isError: planError } = useQuery({ queryKey: ["today-allocations"], queryFn: () => fetchTodayAllocations(), refetchInterval: 60_000 });
  useEffect(() => {
    if (sceneryReady || workLoading || planLoading) return;
    let idle: number | undefined;
    let timeout: number | undefined;
    const show = () => startTransition(() => setSceneryReady(true));
    const frame = window.requestAnimationFrame(() => {
      // Give the TV its first useful Today frame before loading the decorative
      // panoramas, adding SVG nodes, and sampling the panorama colors.
      if (typeof window.requestIdleCallback === "function") idle = window.requestIdleCallback(show, { timeout: 1500 });
      else timeout = window.setTimeout(show, 150);
    });
    return () => {
      window.cancelAnimationFrame(frame);
      if (idle !== undefined) window.cancelIdleCallback(idle);
      if (timeout !== undefined) window.clearTimeout(timeout);
    };
  }, [sceneryReady, workLoading, planLoading]);
  const planDate = todayPlan?.localDate;
  const previousPlanDate = useRef<string>();
  useEffect(() => {
    if (!planDate) return;
    const previous = previousPlanDate.current;
    previousPlanDate.current = planDate;
    if (previous && previous !== planDate) {
      void queryClient.invalidateQueries({ queryKey: ["work-items"], exact: true });
    }
  }, [planDate, queryClient]);
  const todayLocalDate = planDate || localDate(now);
  const hasPlanDate = Boolean(planDate);
  const todaySignals = useQuery({ queryKey: ["today-signals", todayLocalDate], queryFn: () => fetchTodaySignals(todayLocalDate), enabled: hasPlanDate });
  // Keep local reminders available even if the optional Portfolio read stalls.
  const portfolio = useQuery({ queryKey: ["portfolio-schedule"], queryFn: refreshPortfolioSchedule, enabled: hasPlanDate, retry: false, refetchInterval: 60_000 });
  useEffect(() => {
    if (hasPlanDate && portfolio.dataUpdatedAt) {
      void queryClient.invalidateQueries({ queryKey: ["reminders", todayLocalDate], exact: true });
    }
  }, [hasPlanDate, portfolio.dataUpdatedAt, queryClient, todayLocalDate]);
  const reminders = useQuery({ queryKey: ["reminders", todayLocalDate], queryFn: () => fetchReminders(todayLocalDate), enabled: hasPlanDate, refetchInterval: 60_000 });
  const { data: routineOccurrences } = useQuery({ queryKey: ["routine-occurrences", todayLocalDate], queryFn: () => fetchRoutineOccurrences(todayLocalDate, todayLocalDate), enabled: hasPlanDate });
  const focus = useQuery({ queryKey: ["focus-current"], queryFn: fetchCurrentFocus, refetchInterval: 30_000 });
  const focusMutation = useMutation({
    mutationFn: async () => {
      if (focus.data?.state === "running") return pauseFocus(focus.data);
      if (focus.data?.state === "paused") return resumeFocus(focus.data);
      return startFocus({ workItemId: nextWorkId, title: nextWorkId ? taskTitle : "Spontaneous focus", mode: "open" });
    },
    onSuccess: async (session) => {
      queryClient.setQueryData(["focus-current"], session);
      await queryClient.invalidateQueries({ queryKey: ["focus-current"] });
    },
  });
  const clearCaptureRequest = (request: PendingWorkCapture) => {
    const stored = readCaptureStorage(captureRecoveryKey);
    if (isPendingWorkCapture(stored) && stored.idempotencyKey === request.idempotencyKey) {
      writeCaptureStorage(captureRecoveryKey, null);
    }
    setCaptureRequest((current) => current?.idempotencyKey === request.idempotencyKey ? null : current);
  };
  const captureMutation = useMutation({
    mutationFn: (request: PendingWorkCapture) => createWorkItem(request),
    onSuccess: async (_item, request) => {
      clearCaptureRequest(request);
      setCaptureOpen(false);
      setCaptureTitle("");
      setCaptureDescription("");
      setCaptureMinutes("");
      setCaptureSource("");
      await queryClient.invalidateQueries({ queryKey: ["work-items"] });
    },
    onError: (error, request) => {
      if (error instanceof ConnectError && error.code === Code.InvalidArgument) {
        clearCaptureRequest(request);
      }
    },
    onSettled: () => { captureSubmitting.current = false; },
  });
  const captureUncertain = captureRequest !== null && !captureMutation.isPending;
  const openCapture = () => setCaptureOpen(true);
  const captureRetryLabel = t(planningCopy.retryTask);
  const submitCapture = () => {
    if (!captureTitle.trim() || captureSubmitting.current) return;
    const request = captureRequest ?? {
      title: captureTitle,
      description: captureDescription,
      remainingMinutes: captureMinutes ? Number(captureMinutes) : 0,
      sourceLabel: captureSource,
      idempotencyKey: newWorkItemIdempotencyKey(),
    };
    captureSubmitting.current = true;
    writeCaptureStorage(captureRecoveryKey, request);
    setCaptureRequest(request);
    captureMutation.mutate(request);
  };
  const snoozeMutation = useMutation({
    mutationFn: snoozeWorkItem,
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["work-items"] }); await queryClient.invalidateQueries({ queryKey: ["today-allocations"] }); },
  });
  const completeMutation = useMutation({
    mutationFn: () => nextWorkId ? completeWorkItem(nextWorkId) : Promise.resolve(),
    onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["work-items"] }); await queryClient.invalidateQueries({ queryKey: ["today-allocations"] }); await queryClient.invalidateQueries({ queryKey: ["today-signals", todayLocalDate] }); },
  });
  const today = scheduleDateLabel(todayLocalDate, new Intl.DateTimeFormat(undefined, { weekday: "long", month: "long", day: "numeric", timeZone: "UTC" }));
  const day = useMemo(() => projectDayAllocations(todayPlan?.allocations), [todayPlan?.allocations]);
  const currentMinute = minuteInZone(now, todayPlan?.timezone);
  const workById = useMemo(() => new Map(workItems?.map((item) => [item.id, item])), [workItems]);
  const allocatedWorkReadiness = todayPlan?.workReadiness;
  const canRecommendWork = (id: string) => {
    const work = workById.get(id);
    return work?.status !== WorkItemStatus.BLOCKED &&
      canStartWork(work?.readiness, now) &&
      canStartWork(allocatedWorkReadiness?.[id], now);
  };
  const unfinishedTimed = day.timed.filter(({ entry }) => !entry.workCompleted && canRecommendWork(entry.workItemId));
  const nextScheduled = unfinishedTimed.find(({ end }) => !todayPlan?.timezone || end > currentMinute)?.entry
    ?? day.dated.find((entry) => !entry.workCompleted && canRecommendWork(entry.workItemId));
  const placedWorkIds = new Set(todayPlan?.allocations.map((allocation) => allocation.workItemId));
  const unplaced = nextScheduled ? undefined : workItems?.find((item) => !placedWorkIds.has(item.id) && canRecommendWork(item.id));
  const earlierSlot = !nextScheduled && !unplaced ? unfinishedTimed.at(-1)?.entry : undefined;
  const nextAllocation = nextScheduled ?? earlierSlot;
  const nextWork = nextAllocation ? workById.get(nextAllocation.workItemId) : unplaced;
  const nextWorkId = nextAllocation?.workItemId ?? nextWork?.id;
  const focusStarted = focus.data?.state === "running";
  const structuredFocus = focus.data?.mode === "timed" || focus.data?.mode === "pomodoro";
  const onFocus = () => {
    if (structuredFocus) void navigate("/focus");
    else focusMutation.mutate();
  };
  const focusLabel = structuredFocus ? t(strings.focusGuidance.openFocus) : focusStarted ? "Pause focus" : focus.data?.state === "paused" ? "Resume focus" : "Start focus";
  const autoAppearance = useObservatoryAutoAppearance();
  const sceneColors = useSampledSceneColors(sceneryReady);
  const taskTitle = nextAllocation?.title ?? nextWork?.title ?? "Capture your next useful action";
  const hasWork = Boolean(workItems?.length || todayPlan?.allocations.some((allocation) => !allocation.workCompleted));
  const taskDescription = nextAllocation
    ? (nextAllocation.dated ? t(planningCopy.acceptedDated, { minutes: nextAllocation.durationMinutes }) : `Accepted for ${formatClock(nextAllocation.startMinutes)} · ${nextAllocation.durationMinutes} minutes`)
    : nextWork?.description || (workLoading ? "Loading your work…" : workError ? "Work data is unavailable right now." : !nextWork && hasWork ? t(planningCopy.noReadyWork) : "Nothing is scheduled yet.");
  const taskSource = nextAllocation?.sourceLabel || nextWork?.sourceLabel || "Personal Planner";
  const taskMinutes = nextAllocation?.durationMinutes ?? nextWork?.remainingMinutes ?? 0;
  const visibleFocus = focus.data;
  const cardTitle = visibleFocus?.title ?? taskTitle;
  const cardDescription = visibleFocus ? t(strings.focusGuidance.todaySessionDetail) : taskDescription;
  const cardSource = visibleFocus ? t(strings.focusGuidance.session) : taskSource;
  const cardStatus = visibleFocus ? t(focusStarted ? strings.focusGuidance.runningKicker : strings.focusGuidance.pausedKicker)
    : earlierSlot ? t(planningCopy.scheduledEarlier)
    : nextAllocation ? "UP NEXT · ACCEPTED" : nextWork ? "UP NEXT · READY TO PLACE" : "YOUR NEXT STEP";
  const visibleWorkActions = Boolean(nextWorkId) && !visibleFocus;
  const taskActions = (
    <TodayTaskActions
      focusLabel={focusLabel}
      pending={focusMutation.isPending || focus.isLoading || snoozeMutation.isPending}
      hasWork={visibleWorkActions}
      onFocus={onFocus}
      onOpenDraft={() => setDraftOpen(true)}
      onCapture={openCapture}
      captureTestId={isMobile ? selectors.todayCapture.trigger : undefined}
      onDefer={visibleWorkActions && nextWork && !nextAllocation && hasPlanDate ? () => {
        snoozeMutation.mutate({ id: nextWork.id, until: scheduleEndDate(todayLocalDate, 2), reason: "not_now" });
      } : undefined}
    />
  );

  const accepted = useMemo(() => day.timed.map(({ entry, start, end }, index) => ({
    id: entry.id,
    label: entry.title,
    detail: `${entry.durationMinutes} min`,
    setup: entry.setupMinutes ? t(holdCopy.setup, { minutes: entry.setupMinutes }) : undefined,
    owner: entry.sourceLabel,
    startLabel: formatClock(entry.startMinutes),
    start: start / 60,
    width: (end - start) / 60,
    tone: index === 0 ? "amber" : "lavender",
    end: end / 60,
  })), [day.timed, t]);
  const { allDayHolds, timeline } = useMemo(() => {
    const allDayHolds: { id: string; label: string }[] = [];
    const timedHolds: Omit<TimelineItem, "lane">[] = [];
    for (const hold of todayPlan?.holds ?? []) {
      const kindLabel = t(hold.kind === "protected" ? holdCopy.protected : hold.kind === "imported" ? holdCopy.imported : hold.kind === "routine" ? holdCopy.routine : holdCopy.fixed);
      const id = `${hold.id}:${hold.startMinutes}:${hold.endMinutes}`;
      const label = hold.title || kindLabel;
      if (hold.allDay) {
        allDayHolds.push({ id, label });
      } else {
        timedHolds.push({
          id, label, detail: `${hold.endMinutes - hold.startMinutes} min`, owner: hold.title ? kindLabel : "",
          startLabel: formatClock(hold.startMinutes), start: hold.startMinutes / 60, end: hold.endMinutes / 60,
          width: (hold.endMinutes - hold.startMinutes) / 60, tone: hold.kind === "protected" ? "protected" : "fixed",
        });
      }
    }
    return { allDayHolds, timeline: placeTimelineLanes([...accepted, ...timedHolds]) };
  }, [accepted, todayPlan?.holds, t]);
  const dayStartHour = timeline.reduce((hour, item) => Math.min(hour, Math.floor(item.start)), day.startHour);
  const dayEndHour = timeline.reduce((hour, item) => Math.max(hour, Math.ceil(item.end)), day.endHour);
  const focusStartHour = Math.max(dayStartHour, Math.min(dayEndHour - 4, Math.floor(((accepted[0] ?? timeline[0])?.start ?? 10) - 1)));
  const timelineStartHour = timelineView === "focus" ? focusStartHour : dayStartHour;
  const timelineEndHour = timelineView === "focus" ? focusStartHour + 4 : dayEndHour;
  const visibleTimeline = timeline.filter((item) => item.start < timelineEndHour && item.end > timelineStartHour);
  const timelineLanes = visibleTimeline.reduce((lanes, item) => Math.max(lanes, item.lane + 1), 1);
  const timelineSpan = timelineEndHour - timelineStartHour;
  const timeSinceWindowStart = currentMinute / 60 - timelineStartHour;
  const nowIsVisible = timeSinceWindowStart >= 0 && timeSinceWindowStart <= timelineSpan;
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);
  const capacity = todayPlan?.remainingToday ?? todayPlan?.wholeDay;
  const capacityScope = t(todayPlan?.remainingToday ? capacityCopy.remainingToday : capacityCopy.today);
  const plannedHours = todayPlan ? formatCapacity(capacity?.plannedOccupancyMinutes ?? todayPlan.plannedMinutes) : "—";
  const budgetHours = todayPlan ? formatCapacity(capacity?.allocatableBudgetMinutes ?? todayPlan.availableMinutes) : "—";
  const spareHours = todayPlan ? formatCapacity(capacity?.safeSpareMinutes ?? todayPlan.breathingRoomMinutes) : "—";
  const routineMinutes = routineOccurrences?.reduce((total, occurrence) => total + occurrence.durationMinutes, 0) ?? 0;
  useEffect(() => {
    const refresh = () => setSceneryPreferences(readSceneryPreferences());
    window.addEventListener(OBSERVATORY_SCENERY_EVENT, refresh);
    window.addEventListener("storage", refresh);
    return () => {
      window.removeEventListener(OBSERVATORY_SCENERY_EVENT, refresh);
      window.removeEventListener("storage", refresh);
    };
  }, []);
  const appearanceChoice = choice;
  const appearance = appearanceChoice === "auto" ? autoAppearance : appearanceChoice;
  const chromeColor = typeof document !== "undefined"
    ? getComputedStyle(document.documentElement).getPropertyValue(appearance === "night" ? "--color-background" : "--color-surface-muted").trim() || (appearance === "night" ? "rgb(23 22 52)" : "rgb(235 229 216)")
    : appearance === "night" ? "rgb(23 22 52)" : "rgb(235 229 216)";
  useChromeContribution(
    { statusColor: chromeColor, fillColor: chromeColor },
    { key: "personal-planner-observatory", priority: 10 },
  );
  const sceneryClass = [sceneryPreferences.artFree && "art-free", sceneryPreferences.reducedScenery && "reduced-scenery", sceneryPreferences.subduedNight && "subdued-night"].filter(Boolean).join(" ");
  const sceneStyle: CSSProperties & {
    "--scene-sky-seam-day"?: string;
    "--scene-sky-seam-night"?: string;
    "--scene-band-aspect"?: string;
  } = {
    ...(sceneColors.day ? { "--scene-sky-seam-day": sceneColors.day } : {}),
    ...(sceneColors.night ? { "--scene-sky-seam-night": sceneColors.night } : {}),
    ...(sceneColors.aspect ? { "--scene-band-aspect": String(sceneColors.aspect) } : {}),
  };
  const timelineStyle: CSSProperties & { "--plan-timeline-step": string } = {
    minHeight: `${Math.max(9.5, 2 + timelineLanes * 6.2)}rem`,
    "--plan-timeline-step": `${100 / timelineSpan}%`,
  };
  const openTimelineItem = (item: TimelineItem) => setSelectedTimelineItem(item);
  const signalPrimary = todaySignals.data?.overdueCount
    ? `${todaySignals.data.overdueCount} overdue · ${todaySignals.data.overdueMinutes} min`
    : todaySignals.data?.label;
  const signalSecondary = todaySignals.data?.momentumDays
    ? `${todaySignals.data.momentumDays}-day momentum`
    : "Build a calm run by recording one useful step.";

  return (
    <div className={`observatory scene-today appearance-${appearance} appearance-choice-${appearanceChoice} ${sceneryClass}`} data-testid={selectors.pages.today} style={sceneStyle}>
      <div className="observatory-sky" aria-hidden="true">
        {sceneryReady && <>
          <span className="observatory-sky-layer observatory-sky-day" />
          <span className="observatory-sky-layer observatory-sky-night" />
          <ProceduralSky />
        </>}
      </div>
      <div className="observatory-content">
        {isMobile ? <header className="observatory-header observatory-header-mobile"><div><h1>Today</h1><p className="date-line">{today}</p></div><div className="appearance-wrap"><TodayAppearanceControl choice={appearanceChoice} onChange={setTheme} /></div></header> : <header className="observatory-header observatory-header-desktop"><div><h1>Today</h1><p className="date-line">{today}</p></div><div className="appearance-wrap"><TodayAppearanceControl choice={appearanceChoice} onChange={setTheme} /><TodayCaptureLink onClick={openCapture} label={captureUncertain ? captureRetryLabel : undefined} /></div></header>}
        {isMobile && captureUncertain && <div><TodayCaptureLink onClick={openCapture} label={captureRetryLabel} /></div>}
        <section className="today-grid" aria-label="Current plan"><article className="next-card"><div className="card-kicker">{cardStatus}{!visibleFocus && <span>{taskMinutes ? `${taskMinutes} MIN` : "NO TIME SET"}</span>}</div><h2>{cardTitle}</h2><p className="task-source"><span className="source-dot violet" />{cardSource}</p><p className="task-description">{cardDescription}</p>{!isMobile && taskActions}{focusMutation.isError && <p role="alert" className="task-error">That focus transition did not save. Nothing was assumed.</p>}{nextWorkId && <Dialog open={draftOpen} title="Work item details" onClose={() => setDraftOpen(false)} closeLabel="Close draft" contentClassName="today-dialog-copy"><p>{taskDescription}</p><small>{taskMinutes || "No"} minutes remaining · {taskSource}</small></Dialog>}</article><div className="capacity-card"><p className="card-kicker">{capacityScope}</p><div className="capacity-stats"><div><strong>{planLoading ? "…" : plannedHours}</strong><span>{t(capacityCopy.occupied)}</span></div><div><strong>{planLoading ? "…" : budgetHours}</strong><span>{t(capacityCopy.budget)}</span></div><div><strong>{planLoading ? "…" : spareHours}</strong><span>{t(capacityCopy.safeSpare)}</span></div></div>{capacity && <p className="today-capacity-detail">{t(capacityCopy.reserveSummary, { reserve: formatCapacity(capacity.reserveMinutes), unallocated: formatCapacity(capacity.unallocatedRoomMinutes) })} · <Link to="/plan?view=capacity">{t(capacityCopy.details)}</Link></p>}{(todayPlan?.externalEventCount ?? 0) > 0 && <p className="external-event-note" aria-label={t(capacityCopy.providerLabel, { count: todayPlan?.externalEventCount, minutes: todayPlan?.externalBusyMinutes })}>{Number(todayPlan?.externalEventCount)} calendar holds · {Number(todayPlan?.externalBusyMinutes)} min reserved</p>}{routineMinutes > 0 && <p className="external-event-note routine-demand-note" aria-label={`${routineOccurrences?.length ?? 0} routine commitments occupy ${routineMinutes} minutes.`}>{routineOccurrences?.length ?? 0} routine commitments · {routineMinutes} min reserved</p>}<div className="commitment"><p className="card-kicker">PLAN STATUS</p><div><span>{planError ? "Plan data unavailable" : todayPlan?.allocations.length ? `${todayPlan.allocations.length} work items placed` : "No accepted work placed yet"}</span><b aria-hidden="true">→</b><Link to="/plan">{t(planningCopy.openPlan)} <span aria-hidden="true">→</span></Link></div></div></div></section>
        <Dialog
          open={captureOpen}
          initialFocusRef={captureUncertain ? undefined : captureTitleInput}
          avoidKeyboard
          title="Capture task"
          description="Capture a useful next step without changing the accepted schedule."
          onClose={() => setCaptureOpen(false)}
          closeLabel="Close capture"
          className="task-capture-dialog"
          contentClassName="capture-dialog-body"
          actions={overlayActions({
            id: "save-task",
            label: captureMutation.isPending
              ? t(strings.overlay.saving)
              : captureUncertain ? captureRetryLabel : t(strings.overlay.saveTask),
            onSelect: submitForm("today-capture-form"),
            primary: true,
            disabled: captureMutation.isPending || !captureTitle.trim(),
            testId: selectors.todayCapture.submit,
          })}
        >
          <TodayCaptureForm
            titleRef={captureTitleInput}
            title={captureTitle}
            description={captureDescription}
            minutes={captureMinutes}
            source={captureSource}
            locked={captureMutation.isPending || captureUncertain}
            error={captureUncertain
              ? t(planningCopy.taskUnconfirmed)
              : captureMutation.isError ? t(planningCopy.taskRejected) : null}
            onTitleChange={setCaptureTitle}
            onDescriptionChange={setCaptureDescription}
            onMinutesChange={setCaptureMinutes}
            onSourceChange={setCaptureSource}
            onSubmit={(event) => { event.preventDefault(); submitCapture(); }}
          />
        </Dialog>
        {isMobile && <section className="mobile-next-step-bar" aria-label="Next step"><div><span className="card-kicker">{cardStatus}</span><strong>{cardTitle}</strong><small>{visibleFocus ? cardSource : taskMinutes ? `${taskMinutes} min · ${taskSource}` : "Capture a useful next step"}</small></div>{taskActions}</section>}
        {isMobile && <p className="mobile-capacity-summary">{planLoading ? t(planningCopy.capacityLoading) : planError ? t(planningCopy.capacityUnavailable) : todayPlan ? <>{t(capacityCopy.mobileSummary, { spare: spareHours, scope: capacityScope })} · <Link to="/plan?view=capacity">{t(capacityCopy.details)}</Link></> : t(planningCopy.capacityUnavailable)}</p>}
        {todayPlan?.externalFreshness === "stale" && <p className="external-event-note" role="status">{t(planningCopy.calendarStale)}</p>}
        {snoozeMutation.isError && snoozeMutation.variables.id === nextWorkId && <p role="alert" className="task-error">{t(planningCopy.deferTaskFailed)}</p>}
        {visibleWorkActions && <Button type="button" className="quiet-action complete-next-step" variant="ghost" onClick={() => completeMutation.mutate()} disabled={completeMutation.isPending}>{completeMutation.isPending ? "Completing…" : "Mark complete"}</Button>}
        <aside className="today-signals" aria-label="Today signals">{todaySignals.data && <><span className="card-kicker">SIGNALS</span><strong>{signalPrimary}</strong>{signalSecondary !== signalPrimary && <span>{signalSecondary}</span>}</>}</aside>
        {reminders.data && reminders.data.length > 0 && <aside className="today-reminders" aria-label="Reminders"><span className="card-kicker">NUDGES</span>{reminders.data.map((reminder) => <div className={`today-reminder reminder-${reminder.kind}`} key={reminder.id}><strong>{reminder.title}</strong><span>{reminder.body}</span></div>)}</aside>}
        <section className="day-plan" aria-labelledby="day-plan-heading"><div className="day-plan-heading"><div><h2 id="day-plan-heading">Your day</h2><span>{`${formatClock(timelineStartHour * 60)}–${formatClock(timelineEndHour * 60)}`}</span></div><TodayTimelineViewToggle view={timelineView} onChange={setTimelineView} /></div>
          {allDayHolds.length > 0 && <ul className="day-all-day-holds" aria-label={t(holdCopy.allDay)}>{allDayHolds.map((hold) => <li key={hold.id}><strong>{t(holdCopy.allDay)}</strong> {hold.label}</li>)}</ul>}
          <div className="time-ruler" aria-hidden="true">
          {Array.from({ length: timelineSpan + 1 }, (_, index) => (
            <span key={index} style={{ left: `${100 * index / timelineSpan}%` }}
              className={nowIsVisible && index === Math.round(timeSinceWindowStart) ? "now-label" : ""}>
              {`${timelineStartHour + index}:00`}
            </span>
          ))}
        </div><div className="timeline" role="list" aria-label={`Timeline from ${formatClock(timelineStartHour * 60)} to ${formatClock(timelineEndHour * 60)}`} style={timelineStyle}>{nowIsVisible && <div className="now-line" aria-hidden="true" style={{ left: `${timeSinceWindowStart / timelineSpan * 100}%` }}><span /></div>}{visibleTimeline.map((item) => <div key={item.id} role="listitem"><TodayTimelineBlock item={item} startHour={timelineStartHour} span={timelineSpan} open={selectedTimelineItem?.id === item.id} onOpen={() => openTimelineItem(item)} onClose={() => setSelectedTimelineItem(null)} /></div>)}</div>{!planLoading && !planError && timeline.length === 0 && allDayHolds.length === 0 && <EmptyState
          className="timeline-empty-state"
          density="compact"
          title={day.dated.length ? t(planningCopy.noTimedWork) : t(planningCopy.emptyDayPlan)}
          description={day.dated.length ? t(planningCopy.noTimedWorkDescription) : t(planningCopy.emptyDayPlanDescription)}
          action={<Button type="button" variant="secondary" onClick={() => navigate("/plan")}>{t(planningCopy.openPlan)}</Button>}
        />}</section>
        <DatedAllocations allocations={day.dated} />
      </div>
    </div>
  );
}

function formatCapacity(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  const remainingMinutes = minutes % 60;
  return remainingMinutes ? `${hours} h ${remainingMinutes} min` : `${hours} h`;
}

function formatClock(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

function localDate(now: Date): string {
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

function minuteInZone(now: Date, timeZone?: string): number {
  if (!timeZone) return now.getHours() * 60 + now.getMinutes();
  const parts = new Intl.DateTimeFormat("en-US", { timeZone, hourCycle: "h23", hour: "numeric", minute: "numeric" }).formatToParts(now);
  return Number(parts.find((part) => part.type === "hour")?.value) * 60 + Number(parts.find((part) => part.type === "minute")?.value);
}
