import type { ReactNode } from "react";
import { PenLine, Send, Sparkles, WandSparkles } from "lucide-react";
import type { DeskController } from "./useReleaseDesk";
import { cancelAreaSummaries, proposeThemes, startAreaSummaries, writeDraft } from "./api";
import { between, duration, runSteps, type DeskTab, type RunSteps, type StepState } from "./model";
import { buttonClass, Panel, PanelTitle, StepDot } from "./parts";

interface RunPanelProps {
  controller: DeskController;
  tab: DeskTab;
  onTab: (tab: DeskTab) => void;
  onReviewFailures?: () => void;
  collapsed?: boolean;
  onToggle?: () => void;
  /** Compact progress and actions for the phone layout. */
  bar?: boolean;
}

function Step({ n, title, state, detail, action }: { n: number; title: string; state: StepState; detail: ReactNode; action?: ReactNode }) {
  const dim = state === "pending";
  return (
    <li className="flex gap-3">
      <StepDot state={state} n={n} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center justify-between gap-2">
          <span className={`text-sm font-semibold ${dim ? "text-app-muted-foreground" : "text-slate-200"}`}>{title}</span>
          {action}
        </div>
        <div className="text-xs leading-relaxed text-app-muted-foreground">{detail}</div>
      </div>
    </li>
  );
}

/** The next run action, shared by the desktop panel and the phone bar. */
function nextAction({ controller, tab, onTab }: RunPanelProps, steps: RunSteps) {
  const { desk, run, busy, ref } = controller;
  if (!desk) return null;
  const progress = desk.run?.areas;
  const excluded = desk.areas.filter((a) => a.excluded).length;
  switch (steps.next) {
    case "no-areas":
      if (tab !== "themes") return { label: "Open Themes", icon: null, onClick: () => onTab("themes"), note: "Add a section yourself, or include an area to propose themes.", primary: false };
      return desk.areas.length
        ? { label: "Review areas", icon: null, onClick: () => onTab("area"), note: "Include an area to propose themes.", primary: false }
        : { label: "No included areas", icon: null, onClick: undefined, note: desk.areas.length ? "Include an area to propose themes, or add a section in Themes." : "Choose a comparison with changes, or add a section in Themes.", primary: false };
    case "summaries":
      return { label: progress?.state === "cancelled" ? "Resume summaries" : "Start summaries", icon: <Sparkles className="h-3.5 w-3.5" />, onClick: () => run("areas", () => startAreaSummaries(ref, "fast")), note: "Current and manual summaries are kept.", primary: true };
    case "themes":
      return { label: "Propose themes", icon: <WandSparkles className="h-3.5 w-3.5" />, onClick: () => run("themes", () => proposeThemes(ref)), note: desk.run?.themes?.error || (progress?.failed ? `${progress.failed} failed. Review those areas or continue with their available evidence.` : "One call on the strong model."), primary: true };
    case "draft":
      return { label: "Write draft", icon: <PenLine className="h-3.5 w-3.5" />, onClick: () => run("draft", () => writeDraft(ref)), note: desk.run?.draft?.error || "Edited sections are kept for comparison.", primary: true };
    case "wait":
      return { label: busy ? "Working…" : "Running…", icon: <Sparkles className="h-3.5 w-3.5" />, onClick: undefined, note: progress?.waiting || (steps.areas === "running" ? "Keep the desk open while summaries run." : steps.themes === "running" ? "Grouping areas into themes…" : "Writing the draft…"), primary: false };
    default:
      return tab === "handoff"
        ? { label: "Back to draft", icon: <PenLine className="h-3.5 w-3.5" />, onClick: () => onTab("draft"), note: "Copy, save or open GitHub from the Handoff tab.", primary: false }
        : { label: "Go to handoff", icon: <Send className="h-3.5 w-3.5" />, onClick: () => onTab("handoff"), note: excluded ? `Draft only. ${excluded} excluded areas stay out of the text.` : "Review the draft and its handoff checks.", primary: true };
  }
}

export function ReleaseRunPanel(props: RunPanelProps) {
  const { controller, collapsed, onToggle, bar } = props;
  const { desk, run, ref, busy } = controller;
  if (!desk) return null;
  const steps = runSteps(desk);
  const next = nextAction(props, steps);
  if (!next) return null;
  const progress = desk.run?.areas;
  const running = progress && steps.areas === "running";
  const done = progress ? progress.succeeded + progress.failed + progress.cancelled : 0;

  const actionButton = (
    <button type="button" className={`${next.primary ? buttonClass.primary : buttonClass.secondary} w-full py-2 text-sm`} onClick={next.onClick} disabled={!next.onClick || Boolean(busy)} data-testid="release-next-action">
      {next.icon}{next.label}
    </button>
  );
  const note = <p className="flex items-start gap-1.5 text-[11px] text-app-muted-foreground">{next.note}</p>;

  const cancel = running && <button type="button" className={buttonClass.ghost} onClick={() => run("cancel", () => cancelAreaSummaries(ref))} disabled={Boolean(busy) || progress.state === "cancelling"}>{progress.state === "cancelling" ? "Cancelling…" : "Cancel summaries"}</button>;
  const areaProgress = running && (
    <div className="mt-1 space-y-1 text-xs text-app-muted-foreground">
      <div className="h-1.5 overflow-hidden rounded bg-app-surface-muted" role="progressbar" aria-valuemin={0} aria-valuemax={progress.total} aria-valuenow={done} aria-label="Area summaries">
        <svg aria-hidden="true" className="h-full w-full text-app-primary" viewBox="0 0 100 1" preserveAspectRatio="none"><rect fill="currentColor" width={`${String(progress.total ? (done / progress.total) * 100 : 0)}%`} height="1" /></svg>
      </div>
      <span>{done} of {progress.total} finished · {progress.queued} queued · {progress.running} running{progress.failed > 0 && ` · ${progress.failed} failed`}{progress.cancelled > 0 && ` · ${progress.cancelled} cancelled`}{progress.etaSeconds > 0 && ` · about ${duration(progress.etaSeconds * 1000)} left`}</span>
    </div>
  );
  const failed = desk.areas.filter(row => row.summaryState === "failed").length;
  const review = props.onReviewFailures && failed > 0 && (
    <button type="button" className="block rounded py-1.5 text-xs font-medium text-sky-300 hover:underline" onClick={props.onReviewFailures}>
      Review {failed} failed {failed === 1 ? "summary" : "summaries"}
    </button>
  );
  if (bar && running) {
    return <div className="shrink-0 border-t border-slate-800 bg-app-background px-3 py-1">
      <details>
        <summary className="cursor-pointer rounded py-2 text-xs text-slate-300">
          {progress.state === "cancelling" ? "Cancelling summaries" : "Summary progress"} · {done} of {progress.total} finished
        </summary>
        {areaProgress}
        {note}
      </details>
      <div className="flex flex-wrap items-center justify-between gap-x-2">{review}{cancel}</div>
    </div>;
  }
  if (bar) {
    return <div className="space-y-1.5 border-t border-slate-800 bg-app-background/95 px-3 py-2">{review}{actionButton}{note}</div>;
  }

  const areaDetail = !progress?.state || progress.state === "idle"
    ? "Current and manual summaries are reused. Excluded areas are skipped."
    : `${progress.succeeded} of ${progress.total} summarized${progress.failed ? ` · ${progress.failed} failed` : ""}${progress.cancelled ? ` · ${progress.cancelled} cancelled` : ""}${progress.cached ? ` · ${progress.cached} reused` : ""}${progress.startedAt && progress.finishedAt ? ` · ${between(progress.startedAt, progress.finishedAt)}` : ""}`;
  const themes = desk.themes?.themes ?? [];
  const draft = desk.draft;
  return (
    <Panel
      testId="release-run-panel"
      header={<PanelTitle icon={<Sparkles className="h-3.5 w-3.5 text-app-muted-foreground" />} title="Release run" collapsed={collapsed} onToggle={onToggle} />}
      bodyClassName={collapsed ? "hidden" : "flex min-h-0 flex-1 flex-col overflow-auto p-3"}
    >
      <ol className="space-y-3">
        <Step n={1} title="Snapshot" state="done" detail={desk.run?.snapshot?.detail || `${desk.areas.length} areas · no AI`} />
        <Step
          n={2}
          title="Summarize areas"
          state={steps.areas}
          action={cancel}
          detail={<>{areaProgress || areaDetail}{review}</>}
        />
        <Step n={3} title="Propose themes" state={steps.themes} detail={desk.run?.themes?.error || (themes.length ? `${themes.length} sections${desk.themes?.operatorMoves ? ` · ${desk.themes.operatorMoves} ${desk.themes.operatorMoves === 1 ? "edit" : "edits"} by you` : ""}` : steps.themes === "running" ? "Grouping areas…" : "One call on the strong model")} />
        <Step n={4} title="Write draft" state={steps.draft} detail={desk.run?.draft?.error || (draft?.title ? `Version ${draft.versions.length || 1} · ${draft.wordCount.toLocaleString("en-US")} words${draft.editedSections ? ` · your edits in ${draft.editedSections} sections` : ""}` : steps.draft === "running" ? "Writing…" : `One call · style from ${desk.styleExamples.slice(0, 2).map((s) => s.version).join(", ") || "built-in examples"}`)} />
      </ol>
      <div className="mt-auto space-y-1.5 pt-4">
        {actionButton}
        {note}
      </div>
    </Panel>
  );
}
