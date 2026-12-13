import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { BookOpenCheck } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { AdaptivePageHeader } from "../components/AdaptivePageHeader";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { DataTable } from "@vrooli/react-component-library/DataTable/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";

import { fetchCalibration, fetchDailyReview, fetchReflection, fetchWeeklyReview, fetchWin, saveReflection, saveWin } from "../api/review";
import { fetchPauseReasons, fetchSessionNotes } from "../api/focus";
import { fetchPlanningProfile } from "../api/workspace";
import { carryForwardAllocation, fetchAllocations, fetchTodayAllocations } from "../api/calendar";
import { selectors } from "../consts/selectors";
import { EvidenceInsight } from "../components/EvidenceInsight";
import { CalibrationCard } from "../components/CalibrationCard";
import { ReviewLearning } from "../components/ReviewLearning";
import { ObservatoryScene } from "../components/ObservatoryScene";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate, formatNumber } from "../i18n/format";
import { scheduleDateLabel, scheduleEndDate } from "../lib/scheduleRange";

const copy = strings.review;

const carryReasons = [
  { value: "interrupted", label: strings.focusGuidance.interrupted },
  { value: "underestimated", label: copy.carry.underestimated },
  { value: "blocked", label: strings.focusGuidance.blocked },
  { value: "deprioritized", label: copy.carry.deprioritized },
  { value: "external", label: copy.carry.external },
] as const;

type CarryAttempt = { sourceDate: string; input: Parameters<typeof carryForwardAllocation>[0] };

export function ReviewPage() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const [view, setView] = useState<"day" | "week">("day");
  const [selectedDate, setSelectedDate] = useState("");
  const [carryTargetOverride, setCarryTargetOverride] = useState<string | null>(null);
  const [carryReason, setCarryReason] = useState<(typeof carryReasons)[number]["value"]>("deprioritized");
  const daily = useQuery({
    enabled: view === "day" || selectedDate === "",
    queryKey: ["review", "daily", selectedDate],
    queryFn: () => fetchDailyReview(selectedDate),
  });
  const localDate = selectedDate || scheduleEndDate(daily.data?.localDate ?? "", 1);
  const profile = useQuery({ enabled: view === "week", queryKey: ["planning-profile"], queryFn: fetchPlanningProfile });
  const weekStart = profile.data ? reviewWeekStart(localDate, profile.data.weekStart === "sunday") : "";
  const navigationDate = view === "day" ? localDate : weekStart;
  const carryTargetDate = carryTargetOverride ?? scheduleEndDate(localDate, 2);
  const dayReady = view === "day" && localDate !== "";
  const weekly = useQuery({ enabled: view === "week" && weekStart !== "", queryKey: ["review", "weekly", weekStart], queryFn: () => fetchWeeklyReview(weekStart) });
  const calibration = useQuery({ enabled: dayReady, queryKey: ["review", "calibration", "all_time"], queryFn: () => fetchCalibration("all_time") });
  const sessionNotes = useQuery({ enabled: dayReady, queryKey: ["review", "session-notes", localDate], queryFn: () => fetchSessionNotes(localDate) });
  const pauseReasons = useQuery({ enabled: dayReady, queryKey: ["review", "pause-reasons", localDate], queryFn: () => fetchPauseReasons(localDate) });
  const carryCandidates = useQuery({ enabled: dayReady, queryKey: ["review", "carry-candidates", localDate], queryFn: () => fetchAllocations(localDate, localDate) });
  const carryTarget = useQuery({ enabled: dayReady && Boolean(carryTargetDate), queryKey: ["review", "carry-target", carryTargetDate], queryFn: () => fetchTodayAllocations(carryTargetDate) });
  const [carryFeedback, setCarryFeedback] = useState<{ localDate: string; message: typeof copy.carry.saved | typeof copy.carry.failed } | null>(null);
  const carryMutation = useMutation({
    mutationFn: ({ input }: CarryAttempt) => carryForwardAllocation(input),
    onSuccess: async (_saved, { sourceDate, input }) => {
      setCarryFeedback({ localDate: sourceDate, message: copy.carry.saved });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["review", "daily"] }),
        queryClient.invalidateQueries({ queryKey: ["review", "weekly"] }),
        queryClient.invalidateQueries({ queryKey: ["review", "carry-candidates", sourceDate] }),
        queryClient.invalidateQueries({ queryKey: ["review", "carry-target", input.targetLocalDate] }),
        queryClient.invalidateQueries({ queryKey: ["today-allocations"] }),
        queryClient.invalidateQueries({ queryKey: ["calendar-range"] }),
      ]);
    },
    onError: (_error, { sourceDate }) => setCarryFeedback({
      localDate: sourceDate,
      message: copy.carry.failed,
    }),
  });
  const review = view === "day" || !localDate ? daily : weekly;
  const loadingProfile = view === "week" && profile.isLoading;
  const profileUnavailable = view === "week" && profile.isError;
  const sessionNoteItems = Array.isArray(sessionNotes.data) ? sessionNotes.data : [];
  const pauseReasonItems = Array.isArray(pauseReasons.data) ? pauseReasons.data : [];
  const carryAllocations = carryCandidates.data?.allocations.filter((allocation) => !allocation.workCompleted) ?? [];
  const selectDate = (date: string) => {
    if (!scheduleEndDate(date, 1)) return;
    setSelectedDate(date);
    setCarryTargetOverride(null);
  };
  const shiftDate = (direction: number) => {
    const days = view === "day" ? direction : direction * 7;
    selectDate(scheduleEndDate(localDate, days + 1));
  };
  const dateLabel = view === "day" ? copy.day : copy.weekStarting;
  const previousDate = view === "day" ? copy.previousDay : copy.previousWeek;
  const nextDate = view === "day" ? copy.nextDay : copy.nextWeek;
  const reviewPeriod = view === "day" ? copy.reviewDate : copy.reviewWeek;
  const dateFormatter = new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium", timeZone: "UTC" });
  const date = (value: string) => scheduleDateLabel(value, dateFormatter);
  const minutes = (value: number | bigint) => t(strings.capacityAccounting.minutes, { minutes: formatNumber(value) });
  const daySummary = daily.data;
  const weekSummary = weekly.data;
  const coverage = daySummary?.coverage;
  const coverageText = coverage
    ? [
      t(copy.dailyCoverage),
      coverage.unconfirmedSecondsOnDay > 0n
        ? t(copy.onDayUnconfirmed, { minutes: formatNumber(coverage.unconfirmedSecondsOnDay / 60n) })
        : "",
      coverage.unconfirmedSecondsFromSessionsStartedOnDay > 0n
        && coverage.unconfirmedSecondsFromSessionsStartedOnDay !== coverage.unconfirmedSecondsOnDay
        ? t(copy.sessionsUnconfirmed, { minutes: formatNumber(coverage.unconfirmedSecondsFromSessionsStartedOnDay / 60n) })
        : "",
    ].filter(Boolean).join(" ")
    : daySummary?.coverageNote || t(copy.dailyCoverage);

  return (
    <ObservatoryScene kind="review">
      <section className="planner-surface review-surface" data-testid={selectors.pages.review} aria-labelledby="review-heading">
        <AdaptivePageHeader
          className="planner-page-header"
          headingId="review-heading"
          eyebrow={t(copy.eyebrow)}
          title={t(strings.layout.nav.review)}
          description={t(copy.description)}
          leading={<span className="planner-page-mark" aria-hidden="true"><BookOpenCheck size={21} /></span>}
        />
        <div className="review-view-switcher" role="tablist" aria-label={t(copy.period)}>
          <Button type="button" variant={view === "day" ? "primary" : "secondary"} role="tab" aria-selected={view === "day"} onClick={() => setView("day")}>{t(copy.day)}</Button>
          <Button type="button" variant={view === "week" ? "primary" : "secondary"} role="tab" aria-selected={view === "week"} onClick={() => setView("week")}>{t(copy.week)}</Button>
        </div>
        <div className="review-date-controls" role="group" aria-label={t(reviewPeriod)}>
          <Button type="button" className="quiet-action" variant="secondary" disabled={!navigationDate}
            onClick={() => shiftDate(-1)} aria-label={t(previousDate)}><span aria-hidden="true">←</span></Button>
          <FormField required label={t(dateLabel)} control={<Input required aria-label={t(dateLabel)}
            type="date" value={navigationDate} onChange={(event) => selectDate(event.target.value)} />} />
          <Button type="button" className="quiet-action" variant="secondary" disabled={!navigationDate}
            onClick={() => shiftDate(1)} aria-label={t(nextDate)}><span aria-hidden="true">→</span></Button>
        </div>
        <div className="review-compass">
          <div>
            <span className="card-kicker">{t(view === "day" ? copy.dayKicker : copy.weekKicker)}</span>
            <h2>{t(view === "day" ? copy.dayHeading : copy.weekHeading)}</h2>
            <p>{t(view === "day" ? copy.dayIntro : copy.weekIntro)}</p>
          </div>
          <span className="review-compass-mark" aria-hidden="true">{formatNumber(view === "day" ? 1 : 7, { minimumIntegerDigits: 2 })}</span>
        </div>
        {(review.isLoading || loadingProfile) && <p role="status">{t(copy.loading)}</p>}
        {(review.isError || profileUnavailable) && <p role="alert">{t(copy.unavailable)}</p>}
        {dayReady && daySummary && <>
          <div className="review-summary-grid">
            <article className="review-summary-recorded">
              <span className="card-kicker">{t(copy.recordedTime)}</span>
              <strong>{minutes(daySummary.recordedActiveMinutes)}</strong>
              <p>{t(copy.recordedIntro)}</p>
            </article>
            <article className="review-summary-sessions">
              <span className="card-kicker">{t(copy.focusSessions)}</span>
              <strong>{formatNumber(daySummary.focusSessionCount)}</strong>
              <p>{t(copy.focusIntro)}</p>
            </article>
            <article className="review-summary-goals">
              <span className="card-kicker">{t(copy.activeGoals)}</span>
              <strong>{formatNumber(daySummary.activeGoalCount)}</strong>
              <p>{t(copy.goalsIntro)}</p>
            </article>
          </div>
          <div className="review-honesty-card">
            <div className="review-honesty-heading">
              <span className="card-kicker">{t(copy.coverage)}</span>
              <span className="review-evidence-dot" aria-hidden="true" />
            </div>
            <p>{coverageText}</p>
            <p className="review-unknown">{t(copy.dailyUnknown, { planned: minutes(daySummary.plannedMinutes) })}</p>
          </div>
          <EvidenceInsight planned={daySummary.plannedMinutes} recorded={daySummary.recordedActiveMinutes} />
          <CalibrationCard calibration={calibration.data} isLoading={calibration.isLoading} unavailable={calibration.isError} />
          {sessionNoteItems.length > 0 && (
            <section className="review-session-notes" aria-labelledby="review-session-notes-heading">
              <span className="card-kicker">{t(copy.focusNotes)}</span>
              <h2 id="review-session-notes-heading">{t(copy.focusNotesHeading)}</h2>
              {sessionNoteItems.map((item) => <article key={item.sessionId}><time dateTime={item.localDate}>{date(item.localDate)}</time><p dir="auto">{item.note}</p></article>)}
            </section>
          )}
          {pauseReasonItems.length > 0 && (
            <section className="review-session-notes review-pause-reasons" aria-labelledby="review-pause-heading">
              <span className="card-kicker">{t(copy.pausePatterns)}</span>
              <h2 id="review-pause-heading">{t(copy.pauseHeading)}</h2>
              {pauseReasonItems.map((item) => <article key={item.id}><span>{t(strings.focusGuidance[item.reason])}</span><p>{t(copy.pauseDetail)}</p></article>)}
            </section>
          )}
          <section className="review-carry-card" aria-labelledby="review-carry-heading">
            <div className="review-carry-heading">
              <div>
                <span className="card-kicker">{t(copy.carry.kicker)}</span>
                <h2 id="review-carry-heading">{t(copy.carry.heading)}</h2>
                <p>{t(copy.carry.description)}</p>
              </div>
              <FormField required label={t(copy.carry.target)} control={<Input required aria-label={t(copy.carry.target)}
                type="date" value={carryTargetDate} onChange={(event) => setCarryTargetOverride(event.target.value)} />} />
              <FormField required label={t(copy.carry.reason)} control={<Select aria-label={t(copy.carry.reason)} value={carryReason} onChange={(event) => {
                const option = carryReasons.find(({ value }) => value === event.currentTarget.value);
                if (option) setCarryReason(option.value);
              }} options={carryReasons.map(({ value, label }) => ({ value, label: t(label) }))} />} />
            </div>
            {carryTarget.data && <p className="review-carry-preview">{t(copy.carry.capacity, {
              available: minutes(carryTarget.data.availableMinutes),
              reserve: minutes(carryTarget.data.breathingRoomMinutes),
            })}</p>}
            {carryCandidates.isLoading && <p role="status">{t(copy.carry.loading)}</p>}
            {carryCandidates.isError && <p role="alert">{t(copy.carry.unavailable)}</p>}
            {carryCandidates.isSuccess && carryAllocations.length === 0 && <EmptyState className="planner-empty-state" title={t(copy.carry.empty)} />}
            {carryAllocations.length > 0 && <div className="review-carry-list">{carryAllocations.map((allocation) => (
              <article key={allocation.id}>
                <div>
                  <strong id={`review-carry-title-${allocation.id}`} dir="auto">{allocation.title}</strong>
                  <span><bdi>{allocation.dated ? t(strings.schedulePlanning.withoutStart) : clock(allocation.startMinutes)}</bdi> · {minutes(allocation.durationMinutes)}</span>
                </div>
                {allocation.locked ? <span>{t(strings.schedulePlanning.locked)}</span> : (
                  <Button
                    type="button" className="quiet-action" variant="secondary"
                    aria-describedby={`review-carry-title-${allocation.id}`}
                    onClick={() => carryMutation.mutate({ sourceDate: localDate, input: {
                      allocationId: allocation.id, targetLocalDate: carryTargetDate,
                      startMinutes: allocation.startMinutes, reasonCode: carryReason,
                    } })}
                    disabled={carryMutation.isPending || !carryTargetDate} pending={carryMutation.isPending} pendingLabel={t(copy.carry.moving)}
                  >{t(copy.carry.move)}</Button>
                )}
              </article>
            ))}</div>}
            {carryFeedback?.localDate === localDate && <p role="status" className="review-carry-message">{t(carryFeedback.message)}</p>}
          </section>
        </>}
        {localDate && <ReviewDayNotes key={localDate} localDate={localDate} visible={dayReady && Boolean(daySummary)} />}
        {view === "week" && weekSummary && <>
          <div className="review-summary-grid">
            <article className="review-summary-planned">
              <span className="card-kicker">{t(copy.plannedTime)}</span>
              <strong>{minutes(weekSummary.plannedMinutes)}</strong>
              <p>{t(copy.plannedIntro)}</p>
            </article>
            <article className="review-summary-recorded">
              <span className="card-kicker">{t(copy.recordedTime)}</span>
              <strong>{minutes(weekSummary.recordedActiveMinutes)}</strong>
              <p>{t(copy.recordedIntro)}</p>
            </article>
            <article className="review-summary-sessions">
              <span className="card-kicker">{t(copy.focusSessions)}</span>
              <strong>{formatNumber(weekSummary.focusSessionCount)}</strong>
              <p>{t(copy.focusIntro)}</p>
            </article>
          </div>
          {!isMobile && <LibraryStringsProvider translate={(key, fallback) =>
            key === "data-display.data-table.data-table-content" ? t(copy.tableContent) : fallback
          }>
            <DataTable
              className="review-week-table"
              rows={weekSummary.days}
              columns={[
                { id: "day", header: t(copy.day), accessor: (day) => date(day.localDate), sortValue: (day) => day.localDate },
                { id: "planned", header: t(copy.planned), accessor: (day) => minutes(day.plannedMinutes), sortValue: (day) => Number(day.plannedMinutes) },
                { id: "recorded", header: t(copy.recorded), accessor: (day) => minutes(day.recordedActiveMinutes), sortValue: (day) => Number(day.recordedActiveMinutes) },
                { id: "sessions", header: t(copy.sessions), accessor: (day) => formatNumber(day.focusSessionCount), sortValue: (day) => Number(day.focusSessionCount) },
              ]}
              getRowKey={(day) => day.localDate}
              caption={t(copy.activityByDay)}
              sortLabel={(column) => t(copy.sortBy, { column })}
              emptyMessage={t(copy.emptyWeek)}
              emptyDetail=""
              hideQueryControls
              hideDensityControl
              density="compact"
              tableTestId="review-week-table"
            />
          </LibraryStringsProvider>}
          {isMobile && <div className="review-week-cards" role="group" aria-label={t(copy.activityByDay)}>
            {weekSummary.days.map((day) => {
              const delta = day.recordedActiveMinutes - day.plannedMinutes;
              const formattedDelta = formatNumber(delta, { signDisplay: "always" });
              return (
                <article key={day.localDate}>
                  <div><strong>{date(day.localDate)}</strong><span>{t(copy.sessionCount, { count: formatNumber(day.focusSessionCount) })}</span></div>
                  <dl>
                    <div><dt>{t(copy.planned)}</dt><dd>{minutes(day.plannedMinutes)}</dd></div>
                    <div><dt>{t(copy.recorded)}</dt><dd>{minutes(day.recordedActiveMinutes)}</dd></div>
                    <div><dt>{t(copy.delta)}</dt><dd className={delta >= 0n ? "variance-positive" : "variance-unknown"}>
                      {t(strings.capacityAccounting.minutes, { minutes: formattedDelta })}
                    </dd></div>
                  </dl>
                </article>
              );
            })}
            {weekSummary.days.length === 0 && <p>{t(copy.emptyWeek)}</p>}
          </div>}
          <div className="review-honesty-card">
            <span className="card-kicker">{t(copy.coverage)}</span>
            <p>{t(copy.weeklyCoverage)}</p>
            <p className="review-unknown">{t(copy.weeklyUnknown, { goals: formatNumber(weekSummary.activeGoalCount) })}</p>
          </div>
          <EvidenceInsight planned={weekSummary.plannedMinutes} recorded={weekSummary.recordedActiveMinutes} />
        </>}
        <ReviewLearning />
      </section>
    </ObservatoryScene>
  );
}

type ReviewNoteInput = { localDate: string; text: string };

function useReviewNote<Note extends { text: string }>(
  kind: "reflection" | "win",
  localDate: string,
  enabled: boolean,
  fetchNote: (date: string) => Promise<Note>,
  saveNote: (input: ReviewNoteInput) => Promise<Note>,
) {
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<string | null>(null);
  const queryKey = ["review", kind, localDate];
  const note = useQuery({ enabled, queryKey, queryFn: () => fetchNote(localDate) });
  const mutation = useMutation({
    mutationFn: saveNote,
    onSuccess: async (saved, submitted) => {
      const submittedKey = ["review", kind, submitted.localDate];
      await queryClient.cancelQueries({ queryKey: submittedKey, exact: true });
      queryClient.setQueryData(submittedKey, saved);
      setDraft((current) => current === submitted.text ? null : current);
    },
  });
  const text = draft ?? note.data?.text ?? "";
  return {
    text,
    setDraft,
    save: () => mutation.mutate({ localDate, text }),
    pending: mutation.isPending,
    saved: mutation.isSuccess && draft === null,
    failed: mutation.isError,
  };
}

function ReviewDayNotes({ localDate, visible }: { localDate: string; visible: boolean }) {
  const { t, i18n } = useTranslation();
  const reflection = useReviewNote("reflection", localDate, visible, fetchReflection, saveReflection);
  const win = useReviewNote("win", localDate, visible, fetchWin, saveWin);
  if (!visible) return null;

  const date = scheduleDateLabel(localDate, new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium", timeZone: "UTC" }));
  const reflectionLimit = 4000;
  const winLimit = 500;
  return <>
    <section className="review-reflection-card" aria-labelledby="review-reflection-heading">
      <div>
        <span className="card-kicker">{t(copy.reflection.kicker)}</span>
        <h2 id="review-reflection-heading">{t(copy.reflection.heading)}</h2>
        <p>{t(copy.reflection.description, { date })}</p>
      </div>
      <div className="reflection-prompts" role="group" aria-label={t(copy.reflection.prompts)}>
        <span>{t(copy.reflection.easier)}</span>
        <span>{t(copy.reflection.tooMuch)}</span>
        <span>{t(copy.reflection.protect)}</span>
      </div>
      <Textarea dir="auto" aria-label={t(copy.reflection.label)} value={reflection.text}
        onChange={(event) => reflection.setDraft(event.target.value)} maxLength={reflectionLimit} placeholder={t(copy.reflection.placeholder)} />
      <div className="review-reflection-footer">
        <span>{t(copy.noteLength, { length: formatNumber(reflection.text.length), limit: formatNumber(reflectionLimit, { useGrouping: false }) })}</span>
        <Button type="button" onClick={reflection.save} disabled={reflection.pending || reflection.text.trim() === ""}
          pending={reflection.pending} pendingLabel={t(copy.saving)}>{t(copy.reflection.save)}</Button>
      </div>
      {reflection.saved && <p role="status">{t(copy.reflection.saved)}</p>}
      {reflection.failed && <p role="alert">{t(copy.reflection.failed)}</p>}
    </section>
    <section className="review-win-card" aria-labelledby="review-win-heading">
      <div>
        <span className="card-kicker">{t(copy.win.kicker)}</span>
        <h2 id="review-win-heading">{t(copy.win.heading)}</h2>
        <p>{t(copy.win.description)}</p>
      </div>
      <Input dir="auto" aria-label={t(copy.win.label)} value={win.text} onChange={(event) => win.setDraft(event.target.value)}
        maxLength={winLimit} placeholder={t(copy.win.placeholder)} />
      <div className="review-reflection-footer">
        <span>{t(copy.noteLength, { length: formatNumber(win.text.length), limit: formatNumber(winLimit) })}</span>
        <Button type="button" onClick={win.save} disabled={win.pending || win.text.trim() === ""}
          pending={win.pending} pendingLabel={t(copy.saving)}>{t(copy.win.save)}</Button>
      </div>
      {win.saved && <p role="status">{t(copy.win.saved)}</p>}
      {win.failed && <p role="alert">{t(copy.win.failed)}</p>}
    </section>
  </>;
}

function clock(minutes: number): string {
  return formatDate(minutes * 60_000, { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: "UTC" });
}

function reviewWeekStart(localDate: string, startsSunday: boolean): string {
  if (!localDate) return "";
  const day = new Date(`${localDate}T00:00:00Z`).getUTCDay();
  const daysSinceStart = startsSunday ? day : (day + 6) % 7;
  return scheduleEndDate(localDate, 1 - daysSinceStart);
}
