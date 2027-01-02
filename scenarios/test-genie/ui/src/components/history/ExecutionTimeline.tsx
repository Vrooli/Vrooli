import { Clock, Loader2, RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { formatRelative, formatDuration } from "../../lib/formatters";
import type { SuiteExecutionResult } from "../../lib/api";
import { PhaseResultCard } from "../cards/PhaseResultCard";
import { StatusPill } from "../cards/StatusPill";
import { RetainedRunEvidence } from "./RetainedRunEvidence";

interface ExecutionTimelineProps {
  executions: SuiteExecutionResult[];
  isLoading?: boolean;
  onRefresh?: () => void;
  isRefreshing?: boolean;
  onRerun?: (execution: SuiteExecutionResult) => void;
}

export function ExecutionTimeline({
  executions,
  isLoading,
  onRefresh,
  isRefreshing,
  onRerun,
}: ExecutionTimelineProps) {
  const groups = new Map<string, SuiteExecutionResult[]>();
  for (const execution of executions) {
    const date = new Date(execution.completedAt).toLocaleDateString();
    const group = groups.get(date);
    if (group) group.push(execution);
    else groups.set(date, [execution]);
  }

  return (
    <div className="rounded-2xl border border-white/10 bg-white/[0.02] p-4 sm:p-6">
      {onRefresh && (
        <div className="mb-4 flex justify-end">
          <Button size="sm" variant="secondary" onClick={onRefresh} disabled={isRefreshing}>
            <RefreshCw aria-hidden className="me-2 h-4 w-4" />
            {isRefreshing ? "Refreshing…" : "Refresh"}
          </Button>
        </div>
      )}
      {isLoading ? (
        <p role="status" className="flex items-center justify-center gap-2 py-8 text-sm text-slate-400">
          <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          Loading test history…
        </p>
      ) : groups.size === 0 ? (
        <p className="flex items-center justify-center gap-2 py-8 text-sm text-slate-400">
          <Clock aria-hidden className="h-4 w-4" />
          No previous runs
        </p>
      ) : (
        <div className="space-y-5">
          {Array.from(groups, ([date, runs]) => (
            <section key={date} aria-label={date} className="space-y-2">
              <h3 className="text-xs font-medium text-slate-400">{date}</h3>
              {runs.map((execution) => (
                <article
                  key={execution.executionId || execution.runId || execution.completedAt}
                  className="rounded-lg border border-white/10 bg-slate-900/50 p-3"
                >
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm text-slate-400">
                    <span className="font-medium text-slate-100">
                      {execution.preset ? `${execution.preset} preset` : "Custom phases"}
                    </span>
                    <StatusPill status={execution.success ? "completed" : "failed"} />
                    {execution.phaseSummary.total > 0 && (
                      <span>{execution.phaseSummary.passed}/{execution.phaseSummary.total} phases passed</span>
                    )}
                    {execution.phaseSummary.durationSeconds > 0 && <span>{formatDuration(execution.phaseSummary.durationSeconds)}</span>}
                    <span>{formatRelative(execution.completedAt)}</span>
                    {onRerun && (
                      <Button size="sm" variant="ghost" className="ms-auto" onClick={() => onRerun(execution)}>
                        Rerun tests
                      </Button>
                    )}
                  </div>
                  {execution.runId ? (
                    <RetainedRunEvidence scenario={execution.scenarioName} runId={execution.runId} />
                  ) : execution.phases.length > 0 && (
                    <details className="mt-3">
                      <summary className="cursor-pointer py-2 text-sm font-medium text-slate-200">Phase results</summary>
                      <div className="grid gap-2 sm:grid-cols-2">
                        {execution.phases.map((phase) => <PhaseResultCard key={phase.name} phase={phase} />)}
                      </div>
                    </details>
                  )}
                </article>
              ))}
            </section>
          ))}
        </div>
      )}
    </div>
  );
}
