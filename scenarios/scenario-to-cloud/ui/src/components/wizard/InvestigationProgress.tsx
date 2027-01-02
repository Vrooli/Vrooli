import { Loader2, CheckCircle2, XCircle, StopCircle, Bot } from "lucide-react";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1";
import { Button } from "../ui/button-adapter";
import { Tooltip, TooltipContent, TooltipTrigger } from "@vrooli/react-component-library/Tooltip/1";
import type { Investigation, InvestigationStatus } from "../../types/investigation";

interface InvestigationProgressProps {
  investigation: Investigation | null | undefined;
  onViewReport?: (investigationId: string) => void;
  isRunning?: boolean;
  onStop?: () => void;
  isStopping?: boolean;
  isOutdated?: boolean;
}

function StatusIcon({ status }: { status: InvestigationStatus }) {
  switch (status) {
    case "completed":
      return <CheckCircle2 className="h-5 w-5 text-[color:var(--color-success-emerald-400)]" />;
    case "failed":
      return <XCircle className="h-5 w-5 text-[color:var(--color-danger-red-400)]" />;
    case "cancelled":
      return <StopCircle className="h-5 w-5 text-[color:var(--color-neutral-slate-400)]" />;
    case "running":
    case "pending":
    default:
      return <Loader2 className="h-5 w-5 text-[color:var(--color-primary-blue-400)] animate-spin" />;
  }
}

function statusLabel(status: InvestigationStatus, isFixApplication: boolean): string {
  if (isFixApplication) {
    switch (status) {
      case "pending":
        return "Preparing fix application...";
      case "running":
        return "Agent applying fixes...";
      case "completed":
        return "Fix application complete";
      case "failed":
        return "Fix application failed";
      case "cancelled":
        return "Fix application cancelled";
      default:
        return "Unknown status";
    }
  }
  switch (status) {
    case "pending":
      return "Preparing investigation...";
    case "running":
      return "Agent investigating VPS...";
    case "completed":
      return "Investigation complete";
    case "failed":
      return "Investigation failed";
    case "cancelled":
      return "Investigation cancelled";
    default:
      return "Unknown status";
  }
}

export function InvestigationProgress({
  investigation,
  onViewReport,
  isRunning = false,
  onStop,
  isStopping = false,
  isOutdated = false,
}: InvestigationProgressProps) {
  const inv = investigation;
  if (!inv) {
    return null;
  }

  const status = inv.status;
  const isComplete = status === "completed" || status === "failed" || status === "cancelled";
  const isFailed = status === "failed";
  const isSuccess = status === "completed" && !inv.error_message;

  // Check if this is a fix application (operation_mode starts with "fix-application:")
  const isFixApplication = inv.details?.operation_mode?.startsWith("fix-application") ?? false;

  // For completed status, always show 100%. For failed/cancelled, show actual progress (where it stopped)
  const displayProgress = status === "completed" ? 100 : (inv.progress ?? 0);

  // Determine card styling based on status
  const cardClassName = isFailed
    ? "border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/5"
    : isSuccess
      ? "border-[color:var(--color-success-emerald-500)]/30 bg-[color:var(--color-success-emerald-500)]/5"
      : "border-[color:var(--color-primary-blue-500)]/30 bg-[color:var(--color-primary-blue-500)]/5";
  const progressStyle = { width: `${Math.min(displayProgress, 100)}%` };

  return (
    <Card className={cardClassName}>
      <CardContent className="py-4">
        <div className="flex items-center gap-3 mb-4">
          <Bot className={`h-5 w-5 ${isFailed ? "text-[color:var(--color-danger-red-400)]" : isSuccess ? "text-[color:var(--color-success-emerald-400)]" : "text-[color:var(--color-primary-blue-400)]"}`} />
          <span className="font-medium text-[color:var(--color-neutral-slate-200)]">
            {isFixApplication ? "Fix Application" : "Deployment Investigation"}
          </span>
          {isOutdated && (
            <Tooltip placement="top">
              <TooltipTrigger asChild><button type="button" aria-label="Outdated deployment run" className="text-[10px] uppercase tracking-wide text-[color:var(--color-warning-amber-300)] border border-[color:var(--color-warning-amber-500)]/40 rounded-full px-2 py-0.5">
                Outdated
              </button></TooltipTrigger>
              <TooltipContent>From a previous deployment run, not the current one.</TooltipContent>
            </Tooltip>
          )}
          <span className="text-xs text-[color:var(--color-neutral-slate-500)] font-mono ml-auto">
            {inv.id.slice(0, 8)}
          </span>
        </div>

        {/* Progress bar */}
        <div className="mb-3">
          <div className="w-full bg-[color:var(--color-neutral-slate-700)] rounded-full h-2 overflow-hidden">
            <div
              className={`h-2 rounded-full transition-all duration-500 ease-out ${
                status === "failed"
                  ? "bg-gradient-to-r from-[color:var(--color-danger-red-600)] to-[color:var(--color-danger-red-500)]"
                  : status === "cancelled"
                    ? "bg-[color:var(--color-neutral-slate-500)]"
                    : status === "completed"
                      ? "bg-gradient-to-r from-[color:var(--color-primary-blue-500)] to-[color:var(--color-success-emerald-500)]"
                      : "bg-gradient-to-r from-[color:var(--color-primary-blue-500)] to-[color:var(--color-primary-blue-400)]"
              }`}
              style={progressStyle}
            />
          </div>
        </div>

        {/* Status */}
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <StatusIcon status={status} />
            <span className={`text-sm ${isFailed ? "text-[color:var(--color-danger-red-300)]" : "text-[color:var(--color-neutral-slate-300)]"}`}>
              {statusLabel(status, isFixApplication)}
            </span>
          </div>
          <span className="text-sm text-[color:var(--color-neutral-slate-400)] font-mono">{displayProgress}%</span>
        </div>

        {/* Error message */}
        {inv.error_message && (
          <div className="mt-3 text-sm text-[color:var(--color-danger-red-400)] bg-[color:var(--color-danger-red-500)]/10 rounded-md p-2 border border-[color:var(--color-danger-red-500)]/20">
            {inv.error_message}
          </div>
        )}

        {/* No findings message for failed investigations/fixes */}
        {isFailed && !inv.error_message && !inv.findings && (
          <div className="mt-3 text-sm text-[color:var(--color-warning-amber-400)] bg-[color:var(--color-warning-amber-500)]/10 rounded-md p-2 border border-[color:var(--color-warning-amber-500)]/20">
            {isFixApplication
              ? "Fix application failed without details. The agent may have encountered an error."
              : "Investigation failed without details. The agent may have encountered an error."}
          </div>
        )}

        {/* Actions */}
        <div className="flex items-center gap-2 mt-4">
          {/* Show View Report for any completed investigation with findings */}
          {isComplete && inv.findings && (
            <Button
              size="sm"
              onClick={() => {
                onViewReport?.(inv.id);
              }}
            >
              View Report
            </Button>
          )}

          {/* Show View Details for failed investigations even without findings */}
          {isComplete && !inv.findings && (inv.error_message || inv.details) && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                onViewReport?.(inv.id);
              }}
            >
              View Details
            </Button>
          )}

          {isRunning && (
            <Button
              size="sm"
              variant="ghost"
              onClick={onStop}
              disabled={isStopping}
            >
              {isStopping ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <>
                  <StopCircle className="h-4 w-4 mr-1" />
                  Stop
                </>
              )}
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
