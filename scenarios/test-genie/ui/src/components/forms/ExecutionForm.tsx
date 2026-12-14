import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpRight } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Form } from "@vrooli/react-component-library/Form/1";
import { InfoTip } from "../cards/InfoTip";
import { selectors } from "../../consts/selectors";
import { useUIStore } from "../../stores/uiStore";
import { EXECUTION_PRESETS } from "../../lib/constants";
import { useExecutionStream } from "../../hooks/useExecutionStream";
import { useExecutionPlan } from "../../hooks/useExecutionPlan";
import { cn } from "../../lib/utils";

import { Input } from "@vrooli/react-component-library/Input/1";
interface ExecutionFormProps {
  scenarioOptions: string[];
  datalistId: string;
  scenarioName?: string;
  onSuccess?: () => void;
}

function formatDuration(seconds: number): string {
  if (seconds <= 0) return "0s";
  const total = Math.round(seconds);
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const remainingSeconds = total % 60;
  if (hours > 0) {
    return `${hours}h ${minutes}m`;
  }
  if (minutes > 0) {
    return `${minutes}m ${remainingSeconds}s`;
  }
  return `${remainingSeconds}s`;
}

function formatEstimateNote(source: string, confidence: string, sampleSize: number): string {
  if (source === "timeout_fallback") return "Timeout fallback";
  if (sampleSize > 0) return `${confidence} confidence from ${sampleSize} run${sampleSize === 1 ? "" : "s"}`;
  return `${confidence} confidence`;
}

function formatPresetName(preset: string): string {
  return preset.slice(0, 1).toUpperCase() + preset.slice(1);
}

const phaseDecisionLabels: Readonly<Record<string, string | undefined>> = {
  selected_after_required_overflow: "Kept because this phase fits the target on its own",
  selected_budget_fit: "Fits the profile budget",
  selected_required: "Required by the phase policy",
  omitted_budget_exceeded: "Would exceed the profile budget",
  omitted_explicit_only: "Runs only when requested explicitly",
  fleet_default_disabled: "Disabled by fleet policy",
};

const findingsLabels: Readonly<Record<string, string | undefined>> = {
  gating: "Can block the run",
  high_confidence_gating: "High-confidence findings can block the run",
  advisory: "Advisory findings",
};

export function ExecutionForm({ scenarioOptions: _scenarioOptions, datalistId, scenarioName, onSuccess }: ExecutionFormProps) {
  const queryClient = useQueryClient();
  const {
    executionForm,
    setExecutionForm,
    resetExecutionForm,
    executionFeedback,
    setExecutionFeedback
  } = useUIStore();
  const [feedbackStatus, setFeedbackStatus] = useState<"success" | "error" | null>(null);
  const { startStream, reset, status: streamStatus, logs, error: streamError } = useExecutionStream({
    onComplete: (finalResult) => {
      const mins = ((finalResult.phaseSummary?.durationSeconds ?? 0) / 60).toFixed(1);
      const failing = (finalResult.phases || []).filter((p) => p.status && p.status !== "passed");
      const firstError = failing.find((p) => p.error)?.error;
      const verdict = finalResult.verdict?.toUpperCase();
      const resultLabel = verdict === "PARTIAL"
        ? "partially completed"
        : verdict === "NOT_EVALUATED"
          ? "not evaluated"
          : finalResult.success ? "completed" : "failed";
      const passed = verdict === "PASS" || verdict === "PARTIAL" || (!verdict && finalResult.success);
      const errorNote = !passed && verdict !== "NOT_EVALUATED"
        ? ` · ${failing.length} phase${failing.length === 1 ? "" : "s"} failed${firstError ? `: ${firstError}` : ""}`
        : "";
      setExecutionFeedback(`Tests ${resultLabel} in ${mins} min${errorNote}`);
      setFeedbackStatus(passed ? "success" : "error");
      onSuccess?.();
    }
  });

  // When a scenario is provided by the parent (e.g., scenario detail page), sync it and clear stale execution form state.
  useEffect(() => {
    if (scenarioName) {
      setExecutionForm({ scenarioName });
    }
  }, [scenarioName, setExecutionForm]);

  const isStreaming = streamStatus === "streaming";

  const handleSubmit = () => {
    if (!executionForm.scenarioName.trim()) {
      setExecutionFeedback("Scenario name is required");
      setFeedbackStatus("error");
      return;
    }
    setExecutionFeedback("Starting test run...");
    setFeedbackStatus(null);
    startStream({
      scenarioName: executionForm.scenarioName.trim(),
      target: executionForm.scenarioName.includes(":") ? executionForm.scenarioName.trim() : undefined,
      preset: executionForm.preset,
      failFast: executionForm.failFast
    }).catch((err: Error) => {
      setExecutionFeedback(err.message);
      setFeedbackStatus("error");
    });
  };

  const presetEntries = EXECUTION_PRESETS;
  const planRequest = useMemo(() => ({
    scenarioName: executionForm.scenarioName.trim(),
    target: executionForm.scenarioName.includes(":") ? executionForm.scenarioName.trim() : undefined,
    preset: executionForm.preset,
    failFast: executionForm.failFast
  }), [executionForm.failFast, executionForm.preset, executionForm.scenarioName]);
  const {
    data: executionPlan,
    isLoading: isPlanLoading,
    error: planError
  } = useExecutionPlan(planRequest, planRequest.scenarioName.length > 0);

  const omittedPhases = executionPlan?.omittedPhases ?? [];

  const logTitle = useMemo(() => {
    if (streamStatus === "streaming") return "Live output";
    if (streamStatus === "completed") return "Run output";
    if (streamStatus === "error") return "Run error";
    return null;
  }, [streamStatus]);

  const logContainerRef = useRef<HTMLDivElement | null>(null);

  const stickToBottomRef = useRef(true);

  useLayoutEffect(() => {
    const el = logContainerRef.current;
    if (!el || !stickToBottomRef.current) return;
    el.scrollTop = el.scrollHeight;
  }, [logs]);

  const handleLogScroll = () => {
    const el = logContainerRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.clientHeight - el.scrollTop;
    stickToBottomRef.current = distanceFromBottom < 40;
  };

  useEffect(() => {
    if (streamError) {
      setExecutionFeedback(streamError);
      setFeedbackStatus("error");
    }
  }, [streamError, setExecutionFeedback]);

  const handleReset = () => {
    reset();
    resetExecutionForm();
    setFeedbackStatus(null);
    setExecutionFeedback(null);
    queryClient.invalidateQueries({ queryKey: ["executions"] });
  };

  return (
    <section
      className="rounded-2xl border border-white/10 bg-white/[0.03] p-6"
      data-testid={selectors.forms.executionForm}
    >
      <div className="flex items-center justify-between">
        <div>
          <p className="text-xs uppercase tracking-[0.25em] text-slate-400">Test Runner</p>
          <div className="mt-2 flex items-center gap-2">
            <h2 className="text-2xl font-semibold">Run tests</h2>
            <InfoTip
              title="Run tests"
              description="Execute tests for a scenario using a preset configuration."
            />
          </div>
          <p className="mt-2 text-sm text-slate-400">
            Select a preset; Test Genie resolves its live descriptor-backed phase plan below.
          </p>
        </div>
        <Button variant="secondary" size="sm" onClick={handleReset} disabled={isStreaming}>
          Reset
        </Button>
      </div>
      <Form className="mt-6 space-y-4" onSubmit={handleSubmit} aria-label="Run Test Genie execution" idleStatus="Ready to run">
        {!scenarioName && (
          <label className="block text-sm">
            <span className="text-slate-300">Target</span>
            <Input
              className="mt-1 w-full rounded-xl border border-white/10 bg-black/30 px-4 py-3 text-base text-white focus:outline-none focus:ring-2 focus:ring-cyan-400"
              value={executionForm.scenarioName}
              onChange={(evt) => setExecutionForm({ scenarioName: evt.target.value })}
              placeholder="scenario-under-test or package:api-core"
              list={datalistId}
            />
          </label>
        )}
        {scenarioName && (
          <div className="flex items-center gap-2 text-sm text-slate-300">
            <span className="rounded-full border border-emerald-400/40 bg-emerald-400/10 px-3 py-1 text-emerald-100">
              Scenario: {scenarioName}
            </span>
          </div>
        )}

        <label className="inline-flex items-center gap-3 text-sm text-slate-300">
          <Input
            type="checkbox"
            checked={executionForm.failFast}
            onChange={(evt) => setExecutionForm({ failFast: evt.target.checked })}
            className="h-5 w-5 rounded border border-white/20 bg-black/30"
          />
          Stop on first failed phase
        </label>

        <div className="rounded-2xl border border-white/5 bg-black/30 p-4">
          <p className="text-xs uppercase tracking-[0.25em] text-slate-400">Preset phases</p>
          <p className="mt-1 text-sm text-slate-300">
            Click a card to select. The preview is the source of truth for current phases, descriptions, and time budgets.
          </p>
          <div className="mt-4 grid gap-3 lg:grid-cols-3">
            {presetEntries.map((presetKey) => (
              <div
                key={presetKey}
                role="button"
                tabIndex={0}
                onClick={() => setExecutionForm({ preset: presetKey })}
                onKeyDown={(e) => {
                  if (e.key === "Enter" || e.key === " ") {
                    e.preventDefault();
                    setExecutionForm({ preset: presetKey });
                  }
                }}
                className={cn(
                  "rounded-xl border bg-white/5 p-3 text-sm cursor-pointer focus:outline-none focus:ring-2 focus:ring-cyan-400",
                  executionForm.preset === presetKey
                    ? "border-emerald-400/60 bg-emerald-400/10"
                    : "border-white/10 bg-black/30 hover:border-white/40"
                )}
              >
                <p className="font-semibold">{formatPresetName(presetKey)}</p>
              </div>
            ))}
          </div>
        </div>

        <div className="rounded-2xl border border-cyan-400/15 bg-cyan-400/[0.04] p-4">
          <div className="flex flex-col gap-2 md:flex-row md:items-start md:justify-between">
            <div>
              <p className="text-xs uppercase tracking-[0.25em] text-cyan-200/80">Execution preview</p>

            </div>
            {executionPlan && (
              <div className="rounded-xl border border-white/10 bg-black/30 px-4 py-3 text-sm text-slate-200">
                <p>Estimate: <span className="font-semibold text-white">{formatDuration(executionPlan.summary.estimatedDurationSeconds)}</span></p>
                <p className="mt-1">Timeout budget: <span className="font-semibold text-white">{formatDuration(executionPlan.summary.timeoutSeconds)}</span></p>
              </div>
            )}
          </div>

          {!planRequest.scenarioName && (
            <p className="mt-4 text-sm text-slate-400">Choose a scenario to preview selected phases, estimates, and timeout budgets.</p>
          )}

          {planRequest.scenarioName && isPlanLoading && (
            <p className="mt-4 text-sm text-slate-300">Calculating scenario-specific phase timing...</p>
          )}

          {planRequest.scenarioName && !isPlanLoading && planError instanceof Error && (
            <p className="mt-4 text-sm text-amber-300">
              Unable to load execution timing right now: {planError.message}
            </p>
          )}

          {executionPlan && (
            <div className="mt-4 space-y-3">
              {executionPlan.summary.budgetExceededByRequired && (
                <p role="status" className="text-sm text-amber-200">
                  Required phases alone are estimated at {formatDuration(executionPlan.summary.requiredEstimatedDurationSeconds ?? 0)} against the {formatDuration(executionPlan.summary.budgetSeconds ?? 0)} profile target.
                </p>
              )}
              {executionPlan.warnings?.map((warning) => (
                <p key={warning} className="text-sm text-amber-200">{warning}</p>
              ))}
              <details className="border-t border-white/10">
                <summary className="min-h-11 cursor-pointer py-3 text-sm font-medium text-slate-200">
                  {executionPlan.phases.length} selected · {omittedPhases.length} omitted · {executionPlan.notApplicablePhases?.length ?? 0} not applicable
                </summary>
                <ul aria-label="Phase decisions" className="divide-y divide-white/10">
                  {[...executionPlan.phases, ...omittedPhases].map((phase, index) => {
                    const selected = index < executionPlan.phases.length;
                    const reasons = selected ? phase.selectionReasons : phase.omissionReasons;
                    // Older planners paired budget fit with required overflow.
                    const decisionReasons = reasons?.includes("budget_exceeded_by_required")
                      ? ["selected_after_required_overflow"] : reasons;
                    const gating = phase.policy?.resultGating;
                    return (
                      <li key={phase.name} className="py-2.5">
                        <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-sm">
                          <span className="font-medium text-white">{phase.displayName ?? phase.name}</span>
                          <span className="text-slate-300">
                            {selected ? `${formatDuration(phase.estimatedDurationSeconds)} estimated · ${formatDuration(phase.timeoutSeconds)} timeout` : "Omitted"}
                          </span>
                        </div>
                        {phase.description && <p className="text-xs text-slate-400">{phase.description}</p>}
                        {selected && (
                          <p className="text-xs text-slate-400">
                            {formatEstimateNote(phase.estimateSource, phase.estimateConfidence, phase.estimateSampleSize)}
                            {gating && findingsLabels[gating] && ` · ${findingsLabels[gating]}`}
                          </p>
                        )}
                        {decisionReasons?.map((reason) => (
                          <p key={reason} className="text-xs text-slate-300">{phaseDecisionLabels[reason] ?? reason.replace(/_/g, " ")}</p>
                        ))}
                      </li>
                    );
                  })}
                </ul>
              </details>
            </div>
          )}
        </div>

        <Button
          className="w-full"
          type="submit"
          disabled={isStreaming}
          data-testid={selectors.forms.submitExecution}
        >
          {isStreaming ? "Streaming..." : "Run tests"}
          <ArrowUpRight className="ml-2 h-4 w-4" />
        </Button>
        {executionFeedback && (
          <p
            className={cn(
              "text-sm",
              feedbackStatus === "error"
                ? "text-red-400"
                : feedbackStatus === "success"
                  ? "text-emerald-300"
                  : "text-slate-300"
            )}
          >
            {executionFeedback}
          </p>
        )}

        {logTitle && (
          <div className="rounded-xl border border-white/10 bg-black/40 p-4">
            <div className="mb-2 flex items-center justify-between text-xs uppercase tracking-[0.2em] text-slate-400">
              <span>{logTitle}</span>
              <span className={cn(
                "font-semibold",
                streamStatus === "streaming" ? "text-emerald-300" : streamStatus === "error" ? "text-red-300" : "text-slate-300"
              )}>
                {streamStatus === "streaming" ? "Streaming" : streamStatus === "error" ? "Error" : "Complete"}
              </span>
            </div>
            <div
              ref={logContainerRef}
              onScroll={handleLogScroll}
              className="max-h-64 space-y-1 overflow-y-auto rounded-lg bg-black/60 p-3 font-mono text-xs text-slate-100"
            >
              {logs.length === 0 && (
                <p className="text-slate-500">{streamStatus === "streaming" ? "Waiting for output..." : "No output"}</p>
              )}
              {logs.map((log) => (
                <div
                  key={log.id}
                  className={cn(
                    "flex gap-2",
                    log.level === "error" ? "text-red-300" : "text-slate-100"
                  )}
                >
                  {log.timestamp && <span className="text-slate-500">{log.timestamp}</span>}
                  {log.phase && <span className="text-cyan-300">[{log.phase}]</span>}
                  <span className="flex-1">{log.message}</span>
                </div>
              ))}
            </div>
          </div>
        )}
      </Form>
    </section>
  );
}
