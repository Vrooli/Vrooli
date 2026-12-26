/**
 * Compact pipeline info bar shown at the top of the generator page on mobile.
 * Replaces the full sidebar — tapping it opens the drawer.
 */

import { Menu, Loader2, CheckCircle2, XCircle, Circle } from "lucide-react";
import {
  usePipelineStore,
  selectProgress,
  selectCurrentStage,
  selectIsRunning,
} from "../../store";
import { cn } from "../../lib/utils";
import { formatStageName } from "../../lib/status-display";

interface MobilePipelineSummaryProps {
  onOpenDrawer: () => void;
}

export function MobilePipelineSummary({
  onOpenDrawer,
}: MobilePipelineSummaryProps) {
  const scenarioName = usePipelineStore((s) => s.scenarioName);
  const pipelineStatus = usePipelineStore((s) => s.pipelineStatus);
  const runStatus = usePipelineStore((s) => s.runStatus);
  const progress = usePipelineStore(selectProgress);
  const currentStage = usePipelineStore(selectCurrentStage);
  const isRunning = usePipelineStore(selectIsRunning);

  const status = pipelineStatus?.status ?? runStatus;
  const progressPercent = Math.round(progress * 100);

  const StatusIcon =
    status === "completed"
      ? CheckCircle2
      : status === "failed"
        ? XCircle
        : isRunning
          ? Loader2
          : Circle;

  const statusColor =
    status === "completed"
      ? "text-[color:var(--color-success-green-400)]"
      : status === "failed"
        ? "text-app-danger"
        : isRunning
          ? "text-app-primary"
          : "text-[color:var(--color-neutral-slate-500)]";

  return (
    <button
      type="button"
      onClick={onOpenDrawer}
      className="flex w-full items-center gap-2 rounded-md border border-[color:var(--color-contrast-light)]/10 bg-app-surface/60 px-2.5 py-1.5 text-left"
      aria-label="Open pipeline sidebar"
    >
      <Menu className="h-4 w-4 shrink-0 text-app-muted-foreground" />

      <StatusIcon
        className={cn(
          "h-3.5 w-3.5 shrink-0",
          statusColor,
          isRunning && "animate-spin",
        )}
      />
      <span className="text-xs font-medium text-[color:var(--color-neutral-slate-200)] truncate flex-1 min-w-0">
        {scenarioName || "No scenario selected"}
      </span>

      {/* Inline progress when running */}
      {isRunning && (
        <div className="flex items-center gap-1.5 shrink-0">
          <div className="h-1 w-16 rounded-full bg-app-surface-muted overflow-hidden">
            <div
              className="h-full bg-[color:var(--color-primary-blue-500)] transition-all duration-300 ease-out"
              style={{ width: `${String(progressPercent)}%` }}
            />
          </div>
          <span className="text-[10px] text-[color:var(--color-neutral-slate-500)]">
            {currentStage
              ? formatStageName(currentStage)
              : `${String(progressPercent)}%`}
          </span>
        </div>
      )}
    </button>
  );
}
