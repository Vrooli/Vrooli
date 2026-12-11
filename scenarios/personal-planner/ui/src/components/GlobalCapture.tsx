import { useCallback, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { Command, NotebookPen, Sparkles } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3.1.8";
import { Input } from "@vrooli/react-component-library/Input/1";
import type { OverlaySecondaryAction } from "@vrooli/react-component-library/OverlayActionBar/1";
import { createWorkItem, newWorkItemIdempotencyKey } from "../api/work";
import { applyAllocationProposal, previewAllocation } from "../api/calendar";
import { fetchPlanningProfile } from "../api/workspace";
import { isWorkspaceBound } from "../api/client";
import { isRecord } from "../api/privateResponse";
import { useWorkspaceSession } from "../features/access/workspaceSession";
import { useKeyboardShortcut } from "../hooks/useKeyboardShortcut";
import { PlannerDialog } from "./PlannerDialog";
import { isPendingWorkCapture, readCaptureStorage, writeCaptureStorage } from "../lib/captureStorage";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { localDateForSource, parseNaturalCapture, startMinutesForTime } from "../lib/naturalCapture";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

type PlacementRequest = { date: string; time: string; minutes: number };
type ScheduleSession = { localDate: string; startMinutes: number; durationMinutes: number };
type CaptureCommand = {
  raw: string;
  input: Parameters<typeof createWorkItem>[0];
  request?: PlacementRequest;
  relativeDay?: { source: string; capturedAt: number };
};
type SavedTask = { id: string; title: string };
type Preview = { id: string; revision: string; session: ScheduleSession; reason: string };
type Review = { task: SavedTask; request: PlacementRequest };
type Recovery =
  | { step: "save"; command: CaptureCommand }
  | ({ step: "preview"; issue?: "unavailable" | "stale" | "blocked"; reason?: string } & Review)
  | ({ step: "review" | "apply"; preview: Preview } & Review);
type Stage = Recovery
  | { step: "draft"; error?: "invalid" }
  | { step: "done"; task: SavedTask; session?: ScheduleSession };

const draft: Stage = { step: "draft" };
const copy = strings.capture;
const formId = "global-capture-form";
const captureShortcut = "⌘K";

function isPlacementRequest(value: unknown): value is PlacementRequest {
  return isRecord(value) && typeof value.date === "string" && typeof value.time === "string"
    && typeof value.minutes === "number" && Number.isFinite(value.minutes);
}

function isCaptureCommand(value: unknown): value is CaptureCommand {
  if (!isRecord(value) || typeof value.raw !== "string" || !isPendingWorkCapture(value.input)) return false;
  const { request, relativeDay } = value;
  return (request === undefined || isPlacementRequest(request))
    && (relativeDay === undefined || (
      isRecord(relativeDay) && typeof relativeDay.source === "string"
      && typeof relativeDay.capturedAt === "number" && Number.isFinite(relativeDay.capturedAt)
    ));
}

function isPreview(value: unknown): value is Preview {
  if (!isRecord(value) || !isRecord(value.session)) return false;
  const { localDate, startMinutes, durationMinutes } = value.session;
  return typeof value.id === "string" && value.id !== ""
    && typeof value.revision === "string" && /^\d+$/.test(value.revision)
    && typeof value.reason === "string"
    && typeof localDate === "string" && /^\d{4}-\d{2}-\d{2}$/.test(localDate) && Number.isFinite(Date.parse(localDate))
    && typeof startMinutes === "number" && Number.isInteger(startMinutes) && startMinutes >= 0 && startMinutes < 1440
    && typeof durationMinutes === "number" && Number.isFinite(durationMinutes);
}

function readRecovery(key: string | null): Stage {
  const record = readCaptureStorage(key);
  if (!isRecord(record)) return draft;
  const { step, command, task, request, preview, issue, reason } = record;
  if (step === "save" && isCaptureCommand(command)) return { step, command };
  if (!isRecord(task) || typeof task.id !== "string" || !task.id || typeof task.title !== "string"
    || !isPlacementRequest(request)) return draft;
  const reviewed = { task: { id: task.id, title: task.title }, request };
  if (step === "preview"
    && (issue === undefined || issue === "unavailable" || issue === "stale" || issue === "blocked")
    && (reason === undefined || typeof reason === "string")) {
    return { step, ...reviewed, issue, reason };
  }
  if ((step === "review" || step === "apply") && isPreview(preview)) return { step, ...reviewed, preview };
  return draft;
}

function clockInput(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

function sessionLabel(session: ScheduleSession, locale: string): string {
  // The proposal already carries wall-clock values. Format them without a
  // browser-zone conversion that could shift the time at a DST boundary.
  const date = new Date(`${session.localDate}T${clockInput(session.startMinutes)}:00Z`);
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short", timeZone: "UTC" }).format(date);
}

export function GlobalCapture() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const workspace = useWorkspaceSession()?.workspace;
  const recoveryKey = workspace ? `personal-planner.capture.v1:${workspace}` : null;
  const [open, setOpen] = useState(false);
  const [value, setValue] = useState("");
  const [stage, setStage] = useState<Stage>(() => readRecovery(recoveryKey));
  const [busy, setBusy] = useState<"save" | "preview" | "apply" | null>(null);
  const inFlight = useRef(false);
  const inputRef = useRef<HTMLInputElement>(null);

  const transition = (next: Stage) => {
    writeCaptureStorage(recoveryKey, next.step === "draft" || next.step === "done" ? null : next);
    setStage(next);
  };
  const run = async (operation: () => Promise<void>) => {
    if (inFlight.current) return;
    inFlight.current = true;
    try {
      await operation();
    } finally {
      inFlight.current = false;
      setBusy(null);
    }
  };
  const preview = async ({ task, request }: Review) => {
    const startMinutes = startMinutesForTime(request.time);
    if (!request.date || startMinutes === null) return;
    setBusy("preview");
    transition({ step: "preview", task, request });
    try {
      const proposal = await previewAllocation({ workItemId: task.id, localDate: request.date, startMinutes, durationMinutes: request.minutes });
      const session = { localDate: proposal.localDate, startMinutes: proposal.startMinutes, durationMinutes: proposal.durationMinutes };
      if (proposal.state === "feasible" && proposal.id) {
        transition({ step: "review", task, request, preview: { id: proposal.id, revision: String(proposal.baseRevision), session, reason: proposal.reason } });
      } else {
        transition({ step: "preview", task, request, issue: "blocked", reason: proposal.reason });
      }
    } catch {
      transition({ step: "preview", task, request, issue: "unavailable" });
    }
  };
  const save = async (command: CaptureCommand) => {
    setBusy("save");
    transition({ step: "save", command });
    let task: SavedTask;
    try {
      const item = await createWorkItem(command.input);
      if (!item.id) return;
      task = { id: item.id, title: item.title || command.input.title };
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.InvalidArgument) {
        setValue(command.raw);
        transition({ step: "draft", error: "invalid" });
      }
      return;
    }
    if (workspace && !isWorkspaceBound(workspace)) {
      if (command.request) transition({ step: "preview", task, request: command.request });
      else transition({ step: "done", task });
      return;
    }
    void queryClient.invalidateQueries({ queryKey: ["work-items"] });
    void queryClient.invalidateQueries({ queryKey: ["forecast"] });
    setValue("");
    if (!command.request) {
      transition({ step: "done", task });
      return;
    }
    let request = command.request;
    if (command.relativeDay) {
      transition({ step: "preview", task, request });
      setBusy("preview");
      try {
        const { timezone } = await queryClient.fetchQuery({ queryKey: ["planning-profile"], queryFn: fetchPlanningProfile });
        if (!timezone) throw new Error("The workspace timezone is unavailable");
        const date = localDateForSource(command.relativeDay.source, new Date(command.relativeDay.capturedAt), timezone);
        request = { ...request, date };
      } catch {
        transition({ step: "preview", task, request, issue: "unavailable" });
        return;
      }
    }
    if (workspace && !isWorkspaceBound(workspace)) return;
    await preview({ task, request });
  };
  const apply = async (review: Extract<Recovery, { preview: Preview }>) => {
    setBusy("apply");
    transition({ ...review, step: "apply" });
    try {
      const allocation = await applyAllocationProposal({ proposalId: review.preview.id, expectedRevision: BigInt(review.preview.revision), idempotencyKey: `${review.preview.id}:capture` });
      if (!allocation.id) return;
      transition({ step: "done", task: review.task, session: allocation });
    } catch (error) {
      // Revision and precondition failures come after the receipt lookup.
      // Transport errors require replay of the same key.
      if (error instanceof ConnectError && (error.code === Code.Aborted || error.code === Code.FailedPrecondition)) {
        transition({ step: "preview", task: review.task, request: review.request, issue: "stale" });
      }
      return;
    }
    void queryClient.invalidateQueries({ queryKey: ["today-allocations"] });
    void queryClient.invalidateQueries({ queryKey: ["calendar-range"] });
    void queryClient.invalidateQueries({ queryKey: ["today-signals"] });
    void queryClient.invalidateQueries({ queryKey: ["forecast"] });
  };

  const openCapture = useCallback(() => setOpen(true), []);
  useKeyboardShortcut("k", openCapture);
  const close = () => {
    setOpen(false);
    if (!inFlight.current && stage.step !== "save" && stage.step !== "apply") transition(draft);
  };
  const parsed = parseNaturalCapture(value);
  const submitDraft = (asWritten = false) => {
    if (!parsed.title) return;
    const raw = value.trim();
    const start = startMinutesForTime(parsed.time);
    const request = !asWritten && start !== null && parsed.minutes > 0
      ? { date: "", time: clockInput(start), minutes: parsed.minutes }
      : undefined;
    const timing = [parsed.source === "quick capture" ? "" : parsed.source, parsed.time].filter(Boolean).join(" · ");
    const input = {
      title: asWritten ? raw : parsed.title,
      remainingMinutes: asWritten ? 0 : parsed.minutes,
      sourceLabel: "quick capture",
      description: !asWritten && timing ? t(copy.requestedTiming, { timing }) : "",
      idempotencyKey: newWorkItemIdempotencyKey(),
    };
    const relativeDay = request ? { source: parsed.source, capturedAt: Date.now() } : undefined;
    void run(() => save({ raw, input, request, relativeDay }));
  };
  const submit = () => {
    switch (stage.step) {
      case "draft": submitDraft(); break;
      case "save": void run(() => save(stage.command)); break;
      case "preview": void run(() => preview(stage)); break;
      case "review":
      case "apply": void run(() => apply(stage)); break;
      case "done": close(); break;
    }
  };

  const secondaryActions = (): [] | [OverlaySecondaryAction] => {
    if (busy) return [];
    if (stage.step === "draft" && parsed.title !== value.trim()) {
      return [{ id: "capture-as-written", label: t(copy.asWritten), onSelect: () => submitDraft(true) }];
    }
    if (stage.step !== "preview" && stage.step !== "review") return [];
    const { task } = stage;
    const planLater = { id: "keep-unscheduled", label: t(copy.keepUnscheduled), onSelect: () => transition({ step: "done", task }) };
    return [planLater];
  };
  const actionLabels = {
    draft: t(strings.overlay.captureTask),
    save: t(copy.retrySave),
    preview: t(copy.previewTime),
    review: t(copy.addToPlan),
    apply: t(copy.retryPlacement),
    done: t(copy.done),
  };
  const busyLabels = { save: t(strings.overlay.capturing), preview: t(strings.overlay.checking), apply: t(strings.overlay.placing) };
  const disabled = !!busy || (stage.step === "draft" && !parsed.title)
    || (stage.step === "preview" && (!stage.request.date || !stage.request.time || stage.request.minutes < 1 || stage.request.minutes > 1440));
  const needsApproval = stage.step === "review" || stage.step === "apply";
  const editablePlacement = !busy && (stage.step === "review" || stage.step === "preview") ? stage : null;
  const editPlacement = (changes: Partial<PlacementRequest>) => {
    if (!editablePlacement) return;
    transition({ step: "preview", task: editablePlacement.task, request: { ...editablePlacement.request, ...changes } });
  };
  const locale = i18n.language === "cimode" ? "en" : i18n.language;
  const task = "task" in stage ? stage.task : null;

  return <>
    <Button className="global-capture-trigger" type="button" variant="ghost" onClick={openCapture} aria-keyshortcuts="Meta+K Control+K" icon={<Command size={15} aria-hidden="true" />}>{t(copy.trigger)} <kbd>{captureShortcut}</kbd></Button>
    <IconButton className="global-capture-fab" type="button" surface="solid" shape="circle" size="lg" aria-label={t(copy.trigger)} onClick={openCapture}><NotebookPen size={21} aria-hidden="true" /></IconButton>
    <PlannerDialog
      open={open}
      title={t(copy.title)}
      description={stage.step === "draft" ? t(copy.description) : undefined}
      onClose={close}
      initialFocusRef={inputRef}
      avoidKeyboard
      closeLabel={t(copy.close)}
      className="task-capture-dialog"
      contentClassName="global-capture-dialog"
      actions={overlayActions(
        { id: "capture-task", label: busy ? busyLabels[busy] : actionLabels[stage.step], onSelect: needsApproval ? submit : submitForm(formId), primary: true, disabled, testId: "global-capture-submit" },
        ...secondaryActions(),
      )}
    >
      <form id={formId} onSubmit={(event) => { event.preventDefault(); if (!disabled && !needsApproval) submit(); }} aria-busy={!!busy}>
        <button type="submit" hidden disabled={disabled || needsApproval} />
        {stage.step === "draft" && <>
          <label className="global-capture-input">
            <span>{t(copy.input)}</span>
            <Input ref={inputRef} value={value} onChange={(event) => setValue(event.target.value)} placeholder={t(copy.example)} />
          </label>
          {parsed.title && <p className="global-capture-preview">
            <Sparkles size={15} aria-hidden="true" /> {parsed.title} · {parsed.minutes ? t(copy.minutes, { minutes: parsed.minutes }) : t(copy.noEstimate)}{parsed.source !== "quick capture" ? ` · ${parsed.source}` : ""}{parsed.time ? ` · ${parsed.time}` : ""}
          </p>}
          {stage.error && <p role="alert">{t(copy.invalid)}</p>}
        </>}
        {stage.step === "save" && <>
          <strong>{stage.command.input.title}</strong>
          {!busy && <p role="alert">{t(copy.saveUncertain)}</p>}
        </>}
        {task && <p role="status">{t(copy.saved, { title: task.title })}</p>}
        {(stage.step === "review" || stage.step === "apply") && <>
          <p className="global-capture-preview">
            <Sparkles size={15} aria-hidden="true" /> {t(copy.proposed, { time: sessionLabel(stage.preview.session, locale), minutes: stage.preview.session.durationMinutes })}
          </p>
          {stage.preview.reason && <p>{stage.preview.reason}</p>}
          {stage.step === "apply" && !busy && <p role="alert">{t(copy.applyUncertain)}</p>}
        </>}
        {stage.step === "preview" && !busy && <>
          {stage.issue && <p role="alert">{stage.issue === "blocked" ? stage.reason || t(copy.blocked) : t(copy[stage.issue])}</p>}
          <label className="global-capture-input">
            <span>{t(copy.date)}</span>
            <Input type="date" required value={stage.request.date} onChange={(event) => editPlacement({ date: event.target.value })} />
          </label>
        </>}
        {editablePlacement && <label className="global-capture-input">
          <span>{t(copy.time)}</span>
          <Input type="time" required value={editablePlacement.request.time} onChange={(event) => editPlacement({ time: event.target.value })} />
        </label>}
        {stage.step === "preview" && !busy && <>
          <label className="global-capture-input">
            <span>{t(copy.duration)}</span>
            <Input type="number" min={1} max={1440} required value={stage.request.minutes || ""} onChange={(event) => editPlacement({ minutes: Number(event.target.value) })} />
          </label>
        </>}
        {stage.step === "review" && <div>
          <Button type="button" variant="secondary" onClick={() => editPlacement({})}>{t(copy.changeDateOrDuration)}</Button>
        </div>}
        {stage.step === "done" && <p role="status">
          {stage.session ? t(copy.accepted, { time: sessionLabel(stage.session, locale), minutes: stage.session.durationMinutes }) : t(copy.unscheduled)}
        </p>}
      </form>
    </PlannerDialog>
  </>;
}
