import { useEffect, useRef, useState } from "react";
import { Timer } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { FocusActualOverlapSchema, type FocusOverlapCandidate } from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { AdaptivePageHeader } from "../components/AdaptivePageHeader";
import { Select } from "@vrooli/react-component-library/Select/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { ObservatoryScene } from "../components/ObservatoryScene";
import { PlannerDialog as Dialog } from "../components/PlannerDialog";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { FocusActualReview } from "../components/FocusActualReview";
import { FocusStartGuidance, type FocusTimerMode } from "../components/FocusStartGuidance";
import { readFocusTiming } from "../lib/focusTiming";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

import { correctActual, endFocus, fetchActualCorrections, fetchFocusLedger, fetchCurrentFocus, pauseFocus, recordManualActual, resumeFocus, saveSessionNote, startBreak, startFocus, type Actual, type FocusSession, type PauseEvent } from "../api/focus";
import { fetchWorkItems, fetchWorkItemsForLinking } from "../api/work";
import { selectors } from "../consts/selectors";
import { useWorkspaceSession } from "../features/access/workspaceSession";

function formatDuration(seconds: number): string {
  const minutes = Math.floor(Math.max(0, seconds) / 60);
  const remainder = Math.max(0, seconds) % 60;
  return `${String(minutes).padStart(2, "0")}:${String(remainder).padStart(2, "0")}`;
}

const focusModes = ["countdown", "pomodoro", "open", "untimed"] as const;
const focusCopy = strings.focusGuidance;
const actualCopy = strings.focusActualReview;
type ActualRequest = Parameters<typeof recordManualActual>[0];
type ActualResolution = NonNullable<ActualRequest["overlapResolution"]>;
const pauseReasons = ["interrupted", "blocked", "distracted", "rest", "other"] as const;

declare global {
  interface Window {
    webkitAudioContext?: typeof AudioContext;
  }
}

function minuteOptions(values: number[], current: number, label: (minutes: number) => string) {
  return [...new Set([...values, current])].sort((a, b) => a - b).map((minutes) => ({
    value: String(minutes),
    label: label(minutes),
  }));
}

type FocusAction = "start" | "pause" | "resume" | "end" | "break";
type FocusCommand = { action: FocusAction; run: () => Promise<FocusSession> };

export function FocusPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const [, updateClock] = useState(0);
  const now = Math.floor(Date.now() / 1000);
  const current = useQuery({ queryKey: ["focus-current"], queryFn: fetchCurrentFocus, refetchInterval: 30_000 });
  const workspace = useWorkspaceSession()?.workspace;
  const targetPrefix = workspace ? `personal-planner.focus-target:${workspace}:` : "personal-planner.focus-target:";
  const work = useQuery({ queryKey: ["work-items"], queryFn: fetchWorkItems });
  const [actualDate, setActualDate] = useState(todayLocalDate);
  const [actualsOpen, setActualsOpen] = useState(false);
  const linkableWork = useQuery({ queryKey: ["work-items", "linking"], queryFn: fetchWorkItemsForLinking, enabled: actualsOpen });
  const actuals = useQuery({ queryKey: ["focus-actuals", actualDate], queryFn: () => fetchFocusLedger(actualDate), enabled: actualsOpen });
  const corrections = useQuery({ queryKey: ["focus-corrections", actualDate], queryFn: () => fetchActualCorrections({ localDate: actualDate }), enabled: actualsOpen });
  const [selectedWorkId, setSelectedWorkId] = useState<string | null>(null);
  const [actualTitle, setActualTitle] = useState("");
  const [actualWorkId, setActualWorkId] = useState("");
  const [actualMinutes, setActualMinutes] = useState("");
  const [actualNote, setActualNote] = useState("");
  const [intervalStart, setIntervalStart] = useState("");
  const [intervalEnd, setIntervalEnd] = useState("");
  const [invalidInterval, setInvalidInterval] = useState(false);
  const [overlap, setOverlap] = useState<FocusOverlapCandidate[] | null>(null);
  const pendingActual = useRef<ActualRequest>();
  const submittingActual = useRef(false);
  const [editingActual, setEditingActual] = useState<Actual | null>(null);
  const [correctionMinutes, setCorrectionMinutes] = useState("");
  const [correctionNote, setCorrectionNote] = useState("");
  const [endedSession, setEndedSession] = useState<FocusSession | null>(null);
  const [sessionNote, setSessionNote] = useState("");
  const [timerMode, setTimerMode] = useState<FocusTimerMode>("countdown");
  const [plannedMinutes, setPlannedMinutes] = useState(45);
  const [pomodoroCycles, setPomodoroCycles] = useState(4);
  const [pomodoroMinutes, setPomodoroMinutes] = useState(25);
  const [breakMinutes, setBreakMinutes] = useState(5);
  const pendingCommand = useRef<FocusCommand | null>(null);
  const sendingCommand = useRef(false);
  const [pauseReason, setPauseReason] = useState<PauseEvent["reason"]>("interrupted");
  const [refreshingAfterConflict, setRefreshingAfterConflict] = useState(false);
  const announcedTarget = useRef(false);
  const selected = selectedWorkId === null ? work.data?.[0] : work.data?.find((item) => item.id === selectedWorkId);
  const session = current.data;

  useEffect(() => {
    if (session?.state !== "running" || session.mode === "untimed") return;
    const timer = window.setInterval(() => updateClock((tick) => tick + 1), 1000);
    return () => window.clearInterval(timer);
  }, [session]);
  useEffect(() => {
    if (selected?.remainingMinutes && !session) setPlannedMinutes(Math.min(480, Math.max(1, selected.remainingMinutes)));
  }, [selected?.id, selected?.remainingMinutes, session]);

  const mutation = useMutation({
    mutationFn: (command: FocusCommand) => command.run(),
    onSuccess: async (result, command) => {
      pendingCommand.current = null;
      if (command.action === "end") {
        setEndedSession(result);
        queryClient.setQueryData(["focus-current"], null);
      } else {
        queryClient.setQueryData(["focus-current"], result);
      }
      await queryClient.invalidateQueries({ queryKey: ["focus-current"] });
      if (command.action === "end") await queryClient.invalidateQueries({ queryKey: ["focus-actuals"] });
    },
    onError: async (error) => {
      if (error instanceof ConnectError && [Code.Aborted, Code.FailedPrecondition, Code.InvalidArgument, Code.NotFound, Code.AlreadyExists].includes(error.code)) {
        pendingCommand.current = null;
        if (error.code === Code.Aborted) {
          setRefreshingAfterConflict(true);
          try {
            await queryClient.invalidateQueries({ queryKey: ["focus-current"] });
          } finally {
            setRefreshingAfterConflict(false);
          }
        } else {
          void queryClient.invalidateQueries({ queryKey: ["focus-current"] });
        }
      }
    },
    onSettled: () => { sendingCommand.current = false; },
  });
  const unconfirmed = mutation.isError && pendingCommand.current !== null;
  const requestFocus = (action: FocusAction) => {
    if (sendingCommand.current) return;
    if (!pendingCommand.current) {
      const key = `focus:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`;
      if (action === "start") {
        const mode = timerMode === "countdown" ? "timed" : timerMode;
        const input = {
          workItemId: selected?.id,
          title: selected?.title ?? t(focusCopy.spontaneous),
          mode,
          workSeconds: mode === "timed" ? plannedMinutes * 60 : mode === "pomodoro" ? pomodoroMinutes * 60 : 0,
          breakSeconds: mode === "pomodoro" ? breakMinutes * 60 : 0,
          cycleCount: mode === "pomodoro" ? pomodoroCycles : 0,
          idempotencyKey: key,
        };
        pendingCommand.current = { action, run: () => startFocus(input) };
      } else if (session) {
        const transitions = {
          pause: () => pauseFocus(session, { idempotencyKey: key, pauseReason }),
          resume: () => resumeFocus(session, key),
          break: () => startBreak(session, key),
          end: () => endFocus(session, key),
        };
        pendingCommand.current = { action, run: transitions[action] };
      }
    }
    if (!pendingCommand.current) return;
    sendingCommand.current = true;
    mutation.mutate(pendingCommand.current);
  };
  const noteMutation = useMutation({ mutationFn: () => { if (!endedSession) throw new Error("No ended session"); return saveSessionNote({ sessionId: endedSession.id, note: sessionNote }); }, onSuccess: () => setSessionNote("") });
  const actualMutation = useMutation({
    mutationFn: recordManualActual,
    onSuccess: async () => {
      pendingActual.current = undefined;
      setActualTitle("");
      setActualWorkId("");
      setActualMinutes("");
      setActualNote("");
      setIntervalStart("");
      setIntervalEnd("");
      setOverlap(null);
      await queryClient.invalidateQueries({ queryKey: ["focus-actuals", actualDate] });
      await queryClient.invalidateQueries({ queryKey: ["focus-corrections", actualDate] });
    },
    onError: (error) => {
      const failure = ConnectError.from(error);
      const detail = failure.findDetails(FocusActualOverlapSchema)[0];
      setOverlap(detail?.sessions ?? null);
      if ([Code.Aborted, Code.AlreadyExists, Code.FailedPrecondition, Code.InvalidArgument, Code.NotFound].includes(failure.code)) {
        pendingActual.current = undefined;
      }
    },
    onSettled: () => { submittingActual.current = false; },
  });
  const actualUnconfirmed = actualMutation.isError && Boolean(pendingActual.current);
  const actualLocked = actualMutation.isPending || actualUnconfirmed;
  const updateActualField = (write: (value: string) => void, value: string) => {
    write(value);
    setInvalidInterval(false);
    setOverlap(null);
    actualMutation.reset();
  };
  const submitActual = (resolution?: ActualResolution) => {
    if (submittingActual.current) return;
    const reportedMinutes = Number(actualMinutes);
    if (!Number.isSafeInteger(reportedMinutes) || reportedMinutes < 1 || !actualTitle.trim()) return;
    const interval = intervalStart || intervalEnd ? actualInterval(actualDate, intervalStart, intervalEnd) : undefined;
    if ((intervalStart || intervalEnd) && (!interval || BigInt(reportedMinutes) * 60n > interval.end - interval.start)) {
      setInvalidInterval(true);
      return;
    }

    const candidate = resolution === "replace_session" && overlap?.length === 1 ? overlap[0] : undefined;
    pendingActual.current ??= {
      title: actualTitle,
      localDate: actualDate,
      reportedMinutes,
      workItemId: candidate ? undefined : actualWorkId || undefined,
      note: actualNote,
      overlapResolution: resolution,
      interval,
      session: candidate && { id: candidate.sessionId, revision: candidate.revision },
      idempotencyKey: `focus-actual:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`,
    };
    submittingActual.current = true;
    actualMutation.mutate(pendingActual.current);
  };
  const correctionMutation = useMutation({
    mutationFn: () => {
      if (!editingActual) throw new Error("No actual selected");
      return correctActual(editingActual, { reportedMinutes: Number(correctionMinutes), note: correctionNote });
    },
    onSuccess: async () => { setEditingActual(null); setCorrectionMinutes(""); setCorrectionNote(""); await queryClient.invalidateQueries({ queryKey: ["focus-actuals", actualDate] }); await queryClient.invalidateQueries({ queryKey: ["focus-corrections", actualDate] }); },
  });

  const legacyTarget = session && !session.workSeconds && ["countdown", "timed", "pomodoro"].includes(session.mode)
    ? Number(window.localStorage.getItem(`${targetPrefix}${session.workItemId || "open"}`) ?? 0)
    : 0;
  const timing = session ? readFocusTiming(session, now, current.dataUpdatedAt, legacyTarget) : null;
  const targetReached = Boolean(timing && !timing.breakRemaining && !timing.awaitingResume && (timing.target || legacyTarget) && timing.workRemaining === 0);
  const focusLocked = mutation.isPending || unconfirmed || refreshingAfterConflict || current.isError;
  const breakActive = Boolean(timing?.breakRemaining);
  const paused = session?.state === "paused";
  const untimed = session?.mode === "untimed";
  const hasTarget = Boolean(timing?.target || legacyTarget);
  const phaseLabel = timing?.awaitingResume ? focusCopy.breakComplete
    : breakActive ? focusCopy.onBreak
    : targetReached ? focusCopy.windowComplete
    : paused ? focusCopy.paused
    : focusCopy.inFocus;
  const retryFocus = pendingCommand.current?.action;
  const failedAction = mutation.variables?.action;
  const failedActionLabel = failedAction === "start" ? t(focusCopy.start)
    : failedAction === "pause" ? t(focusCopy.pause)
    : failedAction === "resume" ? t(focusCopy.resume)
    : failedAction === "end" ? t(focusCopy.end)
    : failedAction === "break" ? t(focusCopy.startBreak, { minutes: breakMinutes })
    : t(focusCopy.end);
  const recoveredConcurrentStart = mutation.variables?.action === "start"
    && mutation.error instanceof ConnectError && mutation.error.code === Code.AlreadyExists
    && current.isSuccess && Boolean(session);
  const commandError = refreshingAfterConflict
    ? <div role="status"><p>{t(focusCopy.conflictRefreshing)}</p></div>
    : mutation.isError && !recoveredConcurrentStart && (
      <div role="alert">
        <p>{t(unconfirmed ? focusCopy.commandUnconfirmed : focusCopy.commandRejected, { action: failedActionLabel })}</p>
        {unconfirmed && retryFocus && <Button type="button" onClick={() => requestFocus(retryFocus)}>{t(focusCopy.retry)}</Button>}
      </div>
    );
  const recordActualAction = { id: "record-actual", label: actualMutation.isPending ? t(strings.overlay.saving) : actualUnconfirmed ? t(actualCopy.retry) : t(strings.overlay.recordActual), onSelect: submitForm("focus-actual-form"), disabled: actualMutation.isPending || overlap !== null, primary: false as const, testId: "focus-record-actual" };
  const actualsDialogActions = editingActual
    ? overlayActions(
      { id: "save-correction", label: correctionMutation.isPending ? t(strings.overlay.saving) : t(strings.overlay.saveCorrection), onSelect: submitForm("focus-actual-correction-form"), disabled: correctionMutation.isPending, primary: true, testId: "focus-save-correction" },
      { id: "cancel-correction", label: t(strings.overlay.cancelCorrection), onSelect: () => setEditingActual(null), testId: "focus-cancel-correction" },
      recordActualAction,
    )
    : overlayActions({ ...recordActualAction, primary: true });

  useEffect(() => {
    if (!targetReached) {
      announcedTarget.current = false;
      return;
    }
    if (announcedTarget.current || typeof window === "undefined") return;
    announcedTarget.current = true;
    const AudioContextCtor = window.AudioContext ?? window.webkitAudioContext;
    if (!AudioContextCtor) return;
    try {
      const audio = new AudioContextCtor();
      const oscillator = audio.createOscillator();
      const gain = audio.createGain();
      oscillator.frequency.value = 660;
      gain.gain.setValueAtTime(0.0001, audio.currentTime);
      gain.gain.exponentialRampToValueAtTime(0.08, audio.currentTime + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, audio.currentTime + 0.22);
      oscillator.connect(gain).connect(audio.destination);
      oscillator.start();
      oscillator.stop(audio.currentTime + 0.24);
      oscillator.addEventListener("ended", () => void audio.close(), { once: true });
    } catch {
      // The visual work interval state remains authoritative on locked-down
      // browsers and environments without an audio output.
    }
  }, [targetReached]);

  return (
    <ObservatoryScene kind="focus" className={session ? "focus-active" : "focus-standby"}><section className="focus-surface" data-testid={selectors.pages.focus} aria-labelledby="focus-heading">
      <AdaptivePageHeader className="planner-page-header" headingId="focus-heading" eyebrow={t(focusCopy.eyebrow)} title={t(focusCopy.title)} description={t(focusCopy.description)} leading={<span className="planner-page-mark" aria-hidden="true"><Timer size={21} /></span>} />
      {current.isLoading && <p role="status">{t(focusCopy.checking)}</p>}
      {current.isError && <div role="alert"><p>{t(focusCopy.unavailable)}</p><Button type="button" variant="secondary" onClick={() => void current.refetch()}>{t(focusCopy.retry)}</Button></div>}
      {!current.isLoading && !current.isError && !session && (
        <div className="focus-start-card">
          <span className="card-kicker">{t(focusCopy.ready)}</span>
          <h2>{selected?.title ?? t(focusCopy.spontaneous)}</h2>
          <p>{selected ? t(focusCopy.remaining, { minutes: selected.remainingMinutes }) : t(focusCopy.unassigned)}</p>
          <FocusStartGuidance mobile={isMobile} mode={timerMode} />
          <div className="focus-mode-row" role="group" aria-label={t(focusCopy.timerMode)}>
            {focusModes.map((mode) => (
              <Button key={mode} type="button" aria-pressed={timerMode === mode} variant={timerMode === mode ? "primary" : "secondary"} onClick={() => setTimerMode(mode)} disabled={focusLocked}>
                {t(focusCopy[mode])}
              </Button>
            ))}
            {timerMode === "countdown" && (
              <Select aria-label={t(focusCopy.plannedDuration)} value={String(plannedMinutes)} onChange={(event) => setPlannedMinutes(Number(event.target.value))} disabled={focusLocked}
                options={minuteOptions([15, 25, 45, 60, 90], plannedMinutes, (minutes) => t(focusCopy.workMinutes, { minutes }))} />
            )}
            {timerMode === "pomodoro" && (
              <>
                <Select aria-label={t(focusCopy.workInterval)} value={String(pomodoroMinutes)} onChange={(event) => setPomodoroMinutes(Number(event.target.value))} disabled={focusLocked}
                  options={minuteOptions([15, 25, 45, 60], pomodoroMinutes, (minutes) => t(focusCopy.workMinutes, { minutes }))} />
                <Select aria-label={t(focusCopy.breakDuration)} value={String(breakMinutes)} onChange={(event) => setBreakMinutes(Number(event.target.value))} disabled={focusLocked}
                  options={minuteOptions([3, 5, 10, 15], breakMinutes, (minutes) => t(focusCopy.breakMinutes, { minutes }))} />
                <Select aria-label={t(focusCopy.cycles)} value={String(pomodoroCycles)} onChange={(event) => setPomodoroCycles(Number(event.target.value))} disabled={focusLocked}
                  options={[2, 3, 4, 5, 6].map((cycles) => ({ value: String(cycles), label: t(focusCopy.cycleCount, { cycles }) }))} />
              </>
            )}
          </div>
          {work.data && work.data.length > 0 && (
            <FormField label={t(focusCopy.workItem)} control={
              <Select aria-label={t(focusCopy.workItem)} value={selected?.id ?? ""} onChange={(event) => setSelectedWorkId(event.target.value)} disabled={focusLocked}
                options={[{ value: "", label: t(focusCopy.withoutWork) }, ...work.data.map((item) => ({ value: item.id, label: item.title }))]} />
            } />
          )}
          <Button className="primary-action" type="button" onClick={() => requestFocus("start")} disabled={focusLocked} pending={mutation.isPending} pendingLabel={t(focusCopy.saving)}>
            {t(focusCopy.start)}
          </Button>
          {commandError}
        </div>
      )}
      {session && timing && (
        <div className="focus-session-card">
          <div className="focus-session-heading">
            <span className="card-kicker" role="status">{t(phaseLabel)}</span>
            {session.mode === "pomodoro" && session.cycleCount > 0 && <span className="focus-session-live">{t(focusCopy.cyclePosition, { cycle: session.cycleIndex, cycles: session.cycleCount })}</span>}
          </div>
          <h2>{session.title}</h2>
          {!untimed && !timing.awaitingResume && (
            <div className={`focus-timer${targetReached ? " is-complete" : ""}`} role="timer">
              {formatDuration(breakActive ? timing.breakRemaining : hasTarget ? timing.workRemaining : timing.active)}
            </div>
          )}
          <p className="focus-evidence">
            {untimed ? t(focusCopy.untimedDetail)
              : timing.awaitingResume ? t(focusCopy.resumeWhenReady)
              : breakActive ? t(focusCopy.breakDetail)
              : targetReached ? t(focusCopy.windowDetail)
              : hasTarget ? t(focusCopy.countdownRunning)
              : t(focusCopy.openDetail)}
          </p>
          {!untimed && <p className="focus-evidence">{t(focusCopy.recordedWork, { duration: formatDuration(timing.active) })}</p>}
          {session.needsActualReview && <p role="status">{t(strings.focusActualReview.activeReview)}</p>}
          <div className="focus-actions">
            {!paused && !breakActive && !timing.awaitingResume && !targetReached && (
              <>
                <Select aria-label={t(focusCopy.pauseReason)} value={pauseReason} onChange={(event) => {
                  const reason = pauseReasons.find((value) => value === event.currentTarget.value);
                  if (reason) setPauseReason(reason);
                }} disabled={focusLocked} options={pauseReasons.map((value) => ({ value, label: t(focusCopy[value]) }))} />
                <Button className="primary-action" type="button" onClick={() => requestFocus("pause")} disabled={focusLocked}>{t(focusCopy.pause)}</Button>
              </>
            )}
            {timing.readyForBreak && (
              <Button className="primary-action" type="button" onClick={() => requestFocus("break")} disabled={focusLocked}>
                {t(focusCopy.startBreak, { minutes: Number(session.breakSeconds) / 60 })}
              </Button>
            )}
            {(timing.awaitingResume || (paused && !targetReached)) && (
              <Button className="primary-action" type="button" onClick={() => requestFocus("resume")} disabled={focusLocked}>
                {t(timing.awaitingResume ? focusCopy.resumeCycle : focusCopy.resume)}
              </Button>
            )}
            <Button className="quiet-action" variant={targetReached && !timing.readyForBreak ? "primary" : "secondary"} type="button" onClick={() => requestFocus("end")} disabled={focusLocked}>
              {t(focusCopy.end)}
            </Button>
          </div>
          {mutation.isPending && <p role="status">{t(focusCopy.saving)}</p>}
          {commandError}
        </div>
      )}
      {endedSession && !session && (
        <section className="focus-note-card" aria-labelledby="focus-note-heading">
          <span className="card-kicker">{t(focusCopy.closeLoop)}</span>
          <h2 id="focus-note-heading">{t(focusCopy.reviewPrompt)}</h2>
          <p>{t(focusCopy.reviewDescription)}</p>
          <form onSubmit={(event) => { event.preventDefault(); if (sessionNote.trim()) noteMutation.mutate(); }}>
            <FormField label={t(focusCopy.sessionNote)} required control={<Input aria-label={t(focusCopy.sessionNote)} value={sessionNote} onChange={(event) => setSessionNote(event.target.value)} placeholder={t(focusCopy.sessionNotePlaceholder)} />} />
            <Button type="submit" disabled={noteMutation.isPending || sessionNote.trim() === ""} pending={noteMutation.isPending} pendingLabel={t(focusCopy.saving)}>
              {t(focusCopy.saveNote)}
            </Button>
          </form>
          {noteMutation.isSuccess && <p role="status">{t(focusCopy.noteSaved)}</p>}
          {noteMutation.isError && <p role="alert">{t(focusCopy.noteFailed)}</p>}
        </section>
      )}
      {!session && (
        <section className="actuals-launch" aria-labelledby="actuals-launch-heading">
          <div>
            <span className="card-kicker">{t(focusCopy.catchUp)}</span>
            <h2 id="actuals-launch-heading">{t(focusCopy.ledgerPrompt)}</h2>
            <p>{t(focusCopy.ledgerIntro)}</p>
          </div>
          <Button type="button" variant="secondary" onClick={() => setActualsOpen(true)}>{t(focusCopy.openLedger)}</Button>
        </section>
      )}
      <Dialog open={actualsOpen} title={t(focusCopy.ledgerTitle)} description={t(focusCopy.ledgerDescription)}
        onClose={() => { setActualsOpen(false); setEditingActual(null); }} closeLabel={t(focusCopy.closeLedger)}
        contentClassName="actuals-dialog" actions={actualsDialogActions}>
        <section className="actuals-card" aria-label={t(focusCopy.ledgerEntries)}>
          <div className="actuals-heading">
            <div><span className="card-kicker">{t(focusCopy.catchUp)}</span><h2 id="actuals-heading">{t(focusCopy.ledgerRecord)}</h2></div>
            <FormField label={t(strings.focusActualReview.date)} control={
              <Input type="date" value={actualDate} max={todayLocalDate()} aria-label={t(actualCopy.date)} disabled={actualLocked}
                onChange={(event) => {
                  if (!event.target.value) return;
                  updateActualField(setActualDate, event.target.value);
                  setEditingActual(null);
                }} />
            } />
          </div>
          <form id="focus-actual-form" className="actual-form" onSubmit={(event) => { event.preventDefault(); submitActual(); }}>
            <FormField label={t(focusCopy.titleField)} required control={<Input aria-label={t(focusCopy.titleField)} value={actualTitle} disabled={actualLocked} onChange={(event) => updateActualField(setActualTitle, event.target.value)} placeholder={t(focusCopy.titlePlaceholder)} />} />
            <FormField label={t(focusCopy.minutes)} required control={<Input aria-label={t(focusCopy.minutes)} type="number" min="1" step="1" value={actualMinutes} disabled={actualLocked} onChange={(event) => updateActualField(setActualMinutes, event.target.value)} />} />
            <FormField className="actual-note-field" label={t(focusCopy.actualContext)} control={<Input aria-label={t(focusCopy.actualContext)} value={actualNote} disabled={actualLocked} onChange={(event) => updateActualField(setActualNote, event.target.value)} placeholder={t(focusCopy.contextPlaceholder)} />} />
            {linkableWork.data && linkableWork.data.length > 0 && (
              <FormField label={t(actualCopy.actualWorkLink)} control={
                <Select aria-label={t(actualCopy.actualWorkLink)} value={actualWorkId} disabled={actualLocked}
                  onChange={(event) => updateActualField(setActualWorkId, event.target.value)}
                  options={[{ value: "", label: t(actualCopy.actualWorkUnlinked) }, ...linkableWork.data.map((item) => ({ value: item.id, label: item.title }))]} />
              } />
            )}
            <details className="actual-time-range">
              <summary>{t(actualCopy.addInterval)}</summary>
              <p>{t(actualCopy.intervalHelp)}</p>
              <FormField label={t(actualCopy.intervalStart)} control={<Input aria-label={t(actualCopy.intervalStart)} type="time"
                value={intervalStart} disabled={actualLocked} onChange={(event) => updateActualField(setIntervalStart, event.target.value)} />} />
              <FormField label={t(actualCopy.intervalEnd)} control={<Input aria-label={t(actualCopy.intervalEnd)} type="time"
                value={intervalEnd} disabled={actualLocked} onChange={(event) => updateActualField(setIntervalEnd, event.target.value)} />} />
            </details>
            <button type="submit" hidden aria-hidden="true" />
          </form>
          {invalidInterval && <p className="actual-error" role="alert">{t(actualCopy.invalidInterval)}</p>}
          {overlap && <div className="focus-actual-review-actions">
            <p role="alert">{t(actualCopy.overlap)}</p>
            <Button type="button" variant="secondary" onClick={() => submitActual("duplicate")}>{t(actualCopy.duplicate)}</Button>
            <Button type="button" variant="secondary" onClick={() => submitActual("nonexclusive")}>{t(actualCopy.context)}</Button>
            {overlap.length === 1 && <Button type="button" variant="secondary" onClick={() => submitActual("replace_session")}>{t(actualCopy.replace)}</Button>}
          </div>}
          {actualMutation.isError && !overlap && <p className="actual-error" role="alert">{t(actualUnconfirmed ? actualCopy.unconfirmedChange : focusCopy.actualFailed)}</p>}
          {actuals.isError && <p className="actual-error" role="alert">{t(focusCopy.actualUnavailable)}</p>}
          {corrections.isError && <p className="actual-error" role="alert">{t(focusCopy.correctionUnavailable)}</p>}
          {actuals.data && actuals.data.unconfirmedSessions.length > 0 && (
            <section className="actual-list" aria-label={t(strings.focusActualReview.title)}>
              <h3>{t(strings.focusActualReview.title)}</h3>
              {actuals.data.unconfirmedSessions.map((unconfirmedSession) => (
                <FocusActualReview key={unconfirmedSession.id} session={unconfirmedSession} localDate={actualDate} onSaved={async () => {
                  await queryClient.invalidateQueries({ queryKey: ["focus-actuals", actualDate] });
                  await queryClient.invalidateQueries({ queryKey: ["focus-corrections", actualDate] });
                }} />
              ))}
            </section>
          )}
          {actuals.data && actuals.data.actuals.length > 0 && <div className="actual-list" aria-label={t(focusCopy.records)}>
            {actuals.data.actuals.map((actual) => {
              const history = corrections.data?.filter((correction) => correction.actualId === actual.id) ?? [];
              return <article className="actual-row" key={actual.id}>
                <div>
                  <strong>{actual.title}</strong>
                  <span>{t(focusCopy.recordedMinutes, {
                    minutes: Number(actual.reportedMinutes),
                    certainty: t(actual.certainty === "timed_observed" ? focusCopy.observed : focusCopy.approximate),
                  })}</span>
                  {actual.overlapResolution === "duplicate" && <small>{t(actualCopy.duplicateLabel)}</small>}
                  {actual.overlapResolution === "nonexclusive" && <small>{t(actualCopy.contextLabel)}</small>}
                  {actual.overlapResolution === "replace_session" && <small>{t(actualCopy.replacementLabel)}</small>}
                  {actual.note && <small>{actual.note}</small>}
                  {history.length > 0 && <details>
                    <summary>{t(history.length === 1 ? focusCopy.corrections_one : focusCopy.corrections_other, { count: history.length })}</summary>
                    <ul>{history.map((correction) => (
                      <li key={correction.id}>{t(focusCopy.correctionChange, { previous: Number(correction.previousMinutes), next: Number(correction.newMinutes) })}{correction.reason && <span> · {correction.reason}</span>}</li>
                    ))}</ul>
                  </details>}
                </div>
                <Button type="button" className="quiet-action" variant="secondary" onClick={() => {
                  setEditingActual(actual);
                  setCorrectionMinutes(String(actual.reportedMinutes));
                  setCorrectionNote(actual.note);
                }}>{t(focusCopy.correct)}</Button>
              </article>;
            })}
          </div>}
          {editingActual && (
            <form id="focus-actual-correction-form" className="actual-correction" onSubmit={(event) => { event.preventDefault(); correctionMutation.mutate(); }}>
              <strong>{t(focusCopy.correctTitle, { title: editingActual.title })}</strong>
              <FormField label={t(focusCopy.minutes)} required control={<Input aria-label={t(focusCopy.minutes)} type="number" min="1" value={correctionMinutes} onChange={(event) => setCorrectionMinutes(event.target.value)} />} />
              <FormField label={t(focusCopy.correctionReason)} required control={<Input aria-label={t(focusCopy.correctionReason)} value={correctionNote} onChange={(event) => setCorrectionNote(event.target.value)} />} />
              <button type="submit" hidden aria-hidden="true" />
            </form>
          )}
        </section>
      </Dialog>
    </section></ObservatoryScene>
  );
}

function todayLocalDate(): string {
  const date = new Date();
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function actualInterval(date: string, start: string, end: string) {
  const startInstant = uniqueLocalTime(date, start);
  const endInstant = uniqueLocalTime(date, end);
  if (startInstant === null || endInstant === null || endInstant <= startInstant) return undefined;
  return { start: BigInt(startInstant / 1000), end: BigInt(endInstant / 1000) };
}

function uniqueLocalTime(date: string, time: string): number | null {
  const instant = new Date(`${date}T${time}`);
  const localTime = (value: Date) => `${String(value.getHours()).padStart(2, "0")}:${String(value.getMinutes()).padStart(2, "0")}`;
  if (!Number.isFinite(instant.getTime()) || localTime(instant) !== time) return null;
  const nextDay = new Date(instant.getTime() + 86_400_000);
  const repeatedMinutes = nextDay.getTimezoneOffset() - instant.getTimezoneOffset();
  if (repeatedMinutes > 0 && localTime(new Date(instant.getTime() + repeatedMinutes * 60_000)) === time) return null;
  return instant.getTime();
}
