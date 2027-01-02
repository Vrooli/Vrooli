/**
 * Pipeline history modal showing past pipelines for the current scenario.
 * Read-only view of historical pipelines with status badges and timestamps.
 */

import { useState, useEffect, useCallback } from "react";
import {
  RefreshCw,
  Clock,
  CheckCircle,
  XCircle,
  AlertCircle,
  Loader2,
} from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { usePipelineStore } from "../../store";
import { stageResultKey } from "../../store";
import type { VerbosePipelineStatus } from "../../lib/api";
import {
  StageName,
  StageStatus,
} from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

interface PipelineHistoryDropdownProps {
  open: boolean;
  onClose: () => void;
}

/** Format Unix timestamp to locale string */
function formatTimestamp(
  value: { seconds: bigint; nanos: number } | undefined,
): string {
  if (!value) return "-";
  return new Date(
    Number(value.seconds) * 1000 + value.nanos / 1_000_000,
  ).toLocaleString();
}

/** Get status icon and color */
function getStatusDisplay(status: StageStatus): {
  icon: typeof CheckCircle;
  color: string;
} {
  switch (status) {
    case StageStatus.COMPLETED:
      return { icon: CheckCircle, color: "text-[color:var(--color-success-green-400)]" };
    case StageStatus.FAILED:
      return { icon: XCircle, color: "text-app-danger" };
    case StageStatus.CANCELLED:
      return { icon: AlertCircle, color: "text-[color:var(--color-warning-yellow-400)]" };
    case StageStatus.RUNNING:
    case StageStatus.PENDING:
      return { icon: Loader2, color: "text-app-primary" };
    default:
      return { icon: AlertCircle, color: "text-app-muted-foreground" };
  }
}

export function PipelineHistoryDropdown({
  open,
  onClose,
}: PipelineHistoryDropdownProps) {
  if (!open) return null;

  return <PipelineHistoryContent onClose={onClose} />;
}

function PipelineHistoryContent({ onClose }: { onClose: () => void }) {
  const [pipelines, setPipelines] = useState<VerbosePipelineStatus[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const scenarioName = usePipelineStore((s) => s.scenarioName);
  const currentPipelineId = usePipelineStore((s) => s.pipelineId);
  const loadPipelineHistory = usePipelineStore((s) => s.loadPipelineHistory);

  const fetchHistory = useCallback(async () => {
    if (!scenarioName) {
      setPipelines([]);
      setIsLoading(false);
      return;
    }

    setIsLoading(true);
    setError(null);

    try {
      const history = await loadPipelineHistory(10);
      setPipelines(history);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load history");
    } finally {
      setIsLoading(false);
    }
  }, [scenarioName, loadPipelineHistory]);

  useEffect(() => {
    void fetchHistory();
  }, [fetchHistory]);

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title="Pipeline History"
      ariaLabel={scenarioName ? `Pipeline history for ${scenarioName}` : "Pipeline history"}
      closeLabel="Close pipeline history"
      size="lg"
      contentPadding="comfortable"
      subheader={
        <p className="px-4 py-2 text-sm text-app-muted-foreground">
          {scenarioName
            ? `Historical pipelines for ${scenarioName}`
            : "Select a scenario to view history"}
        </p>
      }
      headerActions={
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void fetchHistory()}
          disabled={isLoading}
          className="h-8 gap-2"
          title="Refresh history"
          shape="square"
        >
          <RefreshCw className={`h-4 w-4 ${isLoading ? "animate-spin" : ""}`} />
          Refresh
        </Button>
      }
    >
      <div className="space-y-3 p-4">
        {error && (
          <div className="rounded-lg bg-[color:var(--color-danger-red-950)]/50 border border-[color:var(--color-danger-red-800)] p-3 text-sm text-[color:var(--color-danger-red-300)]">
            {error}
          </div>
        )}

        {!error && isLoading && (
          <div className="flex items-center justify-center py-8">
            <Loader2 className="h-6 w-6 animate-spin text-app-muted-foreground" />
          </div>
        )}

        {!error && !isLoading && pipelines.length === 0 && (
          <div className="text-center py-8 text-app-muted-foreground">
            No pipeline history found.
          </div>
        )}

        {!error && !isLoading && pipelines.length > 0 && (
          <div className="space-y-3">
            {pipelines.map((pipeline) => {
              const { icon: StatusIcon, color } = getStatusDisplay(
                pipeline.status,
              );
              const isCurrent = pipeline.pipelineId === currentPipelineId;

              return (
                <div
                  key={pipeline.pipelineId}
                  className={`rounded-lg border p-3 ${
                    isCurrent
                      ? "border-[color:var(--color-primary-blue-500)]/50 bg-[color:var(--color-primary-blue-950)]/20"
                      : "border-[color:var(--color-neutral-slate-800)] bg-app-surface/50"
                  }`}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex-1 min-w-0">
                      <div className="flex items-center gap-2">
                        <code className="text-xs font-mono text-[color:var(--color-neutral-slate-300)] truncate">
                          {pipeline.pipelineId}
                        </code>
                        {isCurrent && (
                          <Badge
                            tone="neutral"
                            className="text-app-primary border-[color:var(--color-primary-blue-500)]/50"
                          >
                            Current
                          </Badge>
                        )}
                      </div>
                      <div className="mt-2 flex items-center gap-4 text-xs text-app-muted-foreground">
                        <div className="flex items-center gap-1">
                          <Clock className="h-3 w-3" />
                          <span>{formatTimestamp(pipeline.startedAt)}</span>
                        </div>
                        {pipeline.completedAt && (
                          <div className="flex items-center gap-1">
                            <CheckCircle className="h-3 w-3" />
                            <span>{formatTimestamp(pipeline.completedAt)}</span>
                          </div>
                        )}
                      </div>
                    </div>
                    <Badge
                      tone="neutral"
                      className={`flex items-center gap-1.5 ${color}`}
                    >
                      <StatusIcon
                        className={`h-3 w-3 ${pipeline.status === StageStatus.RUNNING ? "animate-spin" : ""}`}
                      />
                      {StageStatus[pipeline.status]}
                    </Badge>
                  </div>

                  {pipeline.stageOrder.length > 0 && (
                    <div className="mt-3 flex flex-wrap gap-1">
                      {pipeline.stageOrder.map((stage: StageName) => {
                        const stageResult =
                          pipeline.stages[stageResultKey(stage)];
                        const stageStatus =
                          stageResult?.status ?? StageStatus.PENDING;
                        const statusColors: Partial<Record<StageStatus, string>> = {
                          [StageStatus.COMPLETED]: "bg-app-success",
                          [StageStatus.FAILED]: "bg-[color:var(--color-danger-red-500)]",
                          [StageStatus.RUNNING]: "bg-[color:var(--color-primary-blue-500)]",
                          [StageStatus.SKIPPED]: "bg-[color:var(--color-neutral-slate-600)]",
                          [StageStatus.PENDING]: "bg-[color:var(--color-neutral-slate-700)]",
                        };
                        return (
                          <div
                            key={stage}
                            className={`px-2 py-0.5 rounded text-xs ${statusColors[stageStatus] ?? "bg-[color:var(--color-neutral-slate-700)]"} text-[color:var(--color-contrast-light)]`}
                            title={`${StageName[stage]}: ${StageStatus[stageStatus]}`}
                          >
                            {StageName[stage]}
                          </div>
                        );
                      })}
                    </div>
                  )}

                  {pipeline.error && (
                    <div
                      className="mt-2 text-xs text-app-danger truncate"
                      title={pipeline.error}
                    >
                      {pipeline.error}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </ResponsiveDialog>
  );
}
