import type { ReactNode } from "react";
import { PenLine, Send, ShieldCheck, Sparkles, WandSparkles } from "lucide-react";
import type { DeskController } from "./useReleaseDesk";
import { cancelAreaSummaries, proposeThemes, startAreaSummaries, writeDraft } from "./api";
import { between, duration, runSteps, type DeskTab, type StepState } from "./model";
import { buttonClass, Panel, PanelTitle, StepDot } from "./parts";

interface RunPanelProps {
  controller: DeskController;
  tab: DeskTab;
  onTab: (tab: DeskTab) => void;
  collapsed?: boolean;
  onToggle?: () => void;
  /** Phone: render only the next action as a bar. */
  bar?: boolean;
}

function Step({ n, title, state, detail, action }: { n: number; title: string; state: StepState; detail: ReactNode; action?: ReactNode }) {
  const dim = state === "pending";
  return (
    <li className="flex gap-3">
      <StepDot state={state} n={n} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center justify-between gap-2">
          <span className={`text-sm font-semibold ${dim ? "text-slate-400" : "text-slate-200"}`}>{title}</span>
          {action}
        </div>
        <div className="text-xs leading-relaxed text-slate-500">{detail}</div>
      </div>
    </li>
  );
}

/** The next run action, shared by the desktop panel and the phone bar. */
function useNextAction({ controller, tab, onTab }: RunPanelProps) {
  const { desk, run, busy, ref } = controller;
  if (!desk) return null;
  const steps = runSteps(desk);
  const progress = desk.run?.areas;
  const excluded = desk.areas.filter((a) => a.excluded).length;
  switch (steps.next) {
    case "summaries":
      return { label: "Start summaries", icon: <Sparkles className="h-3.5 w-3.5" />, onClick: () => run("areas", () => startAreaSummaries(ref, "fast")), note: "Nothing starts until you press Start.", primary: true };
    case "themes":
      return { label: "Propose themes", icon: <WandSparkles className="h-3.5 w-3.5" />, onClick: () => run("themes", () => proposeThemes(ref)), note: progress?.failed ? `${progress.failed} areas have no summary; they are grouped by their fact sheets.` : "One call on the strong model.", primary: true };
    case "draft":
      return { label: "Write draft", icon: <PenLine className="h-3.5 w-3.5" />, onClick: () => run("draft", () => writeDraft(ref)), note: "Nothing starts until you press Write.", primary: true };
    case "wait":
      return { label: busy ? "Working…" : "Running…", icon: <Sparkles className="h-3.5 w-3.5" />, onClick: undefined, note: progress?.waiting || "Runs while this desk is open. AI jobs return text only; they can't stage, commit or publish.", primary: false };
    default:
      return tab === "handoff"
        ? { label: "Back to draft", icon: <PenLine className="h-3.5 w-3.5" />, onClick: () => onTab("draft"), note: "Copy, save or open GitHub from the Handoff tab.", primary: false }
        : { label: "Go to handoff", icon: <Send className="h-3.5 w-3.5" />, onClick: () => onTab("handoff"), note: excluded ? `Draft only. ${excluded} excluded areas stay out of the text.` : "Draft only. Nothing has left this machine.", primary: true };
  }
}

export function ReleaseRunPanel(props: RunPanelProps) {
  const { controller, collapsed, onToggle, bar } = props;
  const { desk, run, ref, busy } = controller;
  const next = useNextAction(props);
  if (!desk || !next) return null;
  const steps = runSteps(desk);
  const progress = desk.run?.areas;
  const running = progress && ["running", "cancelling"].includes(progress.state);
  const done = (progress?.succeeded ?? 0) + (progress?.cached ?? 0);

  const actionButton = (
    <button type="button" className={`${next.primary ? buttonClass.primary : buttonClass.secondary} w-full py-2 text-sm`} onClick={next.onClick} disabled={!next.onClick || Boolean(busy)} data-testid="release-next-action">
      {next.icon}{next.label}
    </button>
  );
  const note = <p className="flex items-start gap-1.5 text-[11px] text-slate-500"><ShieldCheck className="mt-px h-3.5 w-3.5 shrink-0 text-emerald-500" />{next.note}</p>;

  if (bar) {
    return <div className="space-y-1.5 border-t border-slate-800 bg-slate-950/95 px-3 py-2">{actionButton}{note}</div>;
  }

  const areaDetail = !progress || progress.total === 0
    ? `${desk.areas.length} text-only jobs on the fast local model via AI Gateway. Current summaries are reused.`
    : running
      ? null
      : `${done} of ${progress.total}${progress.failed ? ` · ${progress.failed} failed` : ""}${progress.cached ? ` · ${progress.cached} reused` : ""}${progress.startedAt && progress.finishedAt ? ` · ${between(progress.startedAt, progress.finishedAt)}` : ""}`;
  const themes = desk.themes?.themes ?? [];
  const draft = desk.draft;
  return (
    <Panel
      testId="release-run-panel"
      header={<PanelTitle icon={<Sparkles className="h-3.5 w-3.5 text-slate-500" />} title="Release run" collapsed={collapsed} onToggle={onToggle} />}
      bodyClassName={collapsed ? "hidden" : "flex min-h-0 flex-1 flex-col overflow-auto p-3"}
    >
      <ol className="space-y-3">
        <Step n={1} title="Snapshot" state="done" detail={desk.run?.snapshot?.detail || `${desk.areas.length} areas · no AI`} />
        <Step
          n={2}
          title="Summarize areas"
          state={steps.areas}
          action={running ? <button type="button" className="text-xs text-slate-400 hover:text-slate-200" onClick={() => run("cancel", () => cancelAreaSummaries(ref))} disabled={progress.state === "cancelling"}>{progress.state === "cancelling" ? "Cancelling…" : "Cancel"}</button> : undefined}
          detail={running ? (
            <div className="mt-1 space-y-1">
              <div className="h-1.5 overflow-hidden rounded bg-slate-800" role="progressbar" aria-valuemin={0} aria-valuemax={progress.total} aria-valuenow={done} aria-label="Area summaries">
                <div className="h-full rounded bg-cyan-400 transition-all" style={{ width: `${progress.total ? (done / progress.total) * 100 : 0}%` }} />
              </div>
              <div className="flex justify-between gap-2">
                <span>{done} of {progress.total} · {progress.running} running{progress.failed ? ` · ${progress.failed} failed` : ""}</span>
                {progress.etaSeconds > 0 && <span>about {duration(progress.etaSeconds * 1000)} left</span>}
              </div>
            </div>
          ) : areaDetail}
        />
        <Step n={3} title="Propose themes" state={steps.themes} detail={desk.run?.themes?.error || (themes.length ? `${themes.length} sections${desk.themes?.operatorMoves ? ` · ${desk.themes.operatorMoves} ${desk.themes.operatorMoves === 1 ? "edit" : "edits"} by you` : ""}` : steps.themes === "running" ? "Grouping areas…" : "One call on the strong model")} />
        <Step n={4} title="Write draft" state={steps.draft} detail={desk.run?.draft?.error || (draft?.title ? `Version ${draft.versions.length || 1} · ${draft.wordCount.toLocaleString("en-US")} words${draft.editedSections ? ` · your edits in ${draft.editedSections} sections` : ""}` : steps.draft === "running" ? "Writing…" : `One call · style from ${desk.styleExamples.slice(0, 2).map((s) => s.version).join(", ") || "built-in examples"}`)} />
      </ol>
      <div className="mt-auto space-y-1.5 pt-4">
        {actionButton}
        {note}
        {controller.actionError && <p className="text-[11px] text-rose-300" role="alert">{controller.actionError}</p>}
      </div>
    </Panel>
  );
}
