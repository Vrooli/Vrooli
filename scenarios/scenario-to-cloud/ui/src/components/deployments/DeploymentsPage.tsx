import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useState, useMemo } from "react";
import {
  Server,
  RefreshCw,
  ExternalLink,
  Trash2,
  Eye,
  Search,
  AlertCircle,
  CheckCircle2,
  Clock,
  Loader2,
  XCircle,
  Pause,
  Globe,
} from "lucide-react";
import { useDeployments, useDeleteDeployment, useInspectDeployment, getStatusInfo } from "../../hooks/useDeployments";
import { useDeploymentListProgress } from "../../hooks/useDeploymentListProgress";
import { useDeploymentUrl } from "../../hooks/useDeploymentUrl";
import { cn } from "../../lib/utils";
import { StatusBadge as RclStatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import type { DeploymentSummary } from "../../lib/api";
import { DeploymentDetails } from "./DeploymentDetails";

interface DeploymentsPageProps {
  onBack: () => void;
}

export function DeploymentsPage({ onBack }: DeploymentsPageProps) {
  const { data: deployments, isLoading, error, refetch } = useDeployments();
  const { state: urlState, selectDeployment } = useDeploymentUrl();
  const selectedId = urlState.deploymentId;
  const [showDeleteDialog, setShowDeleteDialog] = useState<string | null>(null);
  const [deleteStopOnVPS, setDeleteStopOnVPS] = useState(false);
  const [deleteCleanupBundles, setDeleteCleanupBundles] = useState(false);

  const deleteMutation = useDeleteDeployment();
  const inspectMutation = useInspectDeployment();

  // Get IDs of in-progress deployments for real-time progress tracking
  const inProgressIds = useMemo(() => {
    if (!deployments) return [];
    return deployments
      .filter((d) => d.status === "setup_running" || d.status === "deploying" || d.status === "pending")
      .map((d) => d.id);
  }, [deployments]);

  // Track progress for in-progress deployments
  const { progressMap } = useDeploymentListProgress(inProgressIds);

  const handleDelete = async () => {
    if (!showDeleteDialog) return;
    await deleteMutation.mutateAsync({
      id: showDeleteDialog,
      stopOnVPS: deleteStopOnVPS,
      cleanupBundles: deleteCleanupBundles,
    });
    setShowDeleteDialog(null);
    setDeleteStopOnVPS(false);
    setDeleteCleanupBundles(false);
  };

  const handleInspect = async (id: string) => {
    await inspectMutation.mutateAsync(id);
  };

  // If a deployment is selected, show the detail view
  if (selectedId) {
    return (
      <DeploymentDetails
        deploymentId={selectedId}
        onBack={() => selectDeployment(null)}
      />
    );
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-[color:var(--color-contrast-light)]">Deployments</h1>
          <p className="text-sm text-[color:var(--color-neutral-slate-400)] mt-1">
            Manage your deployed scenarios
          </p>
        </div>
        <RclButton
          onClick={() => refetch()}
          disabled={isLoading}
          className={cn(
            "flex items-center gap-2 px-4 py-2 rounded-lg border border-[color:var(--color-contrast-light)]/10",
            "hover:bg-[color:var(--color-contrast-light)]/5 transition-colors text-sm font-medium",
            isLoading && "opacity-50 cursor-not-allowed"
          )}
        >
          <RefreshCw className={cn("h-4 w-4", isLoading && "animate-spin")} />
          Refresh
        </RclButton>
      </div>

      {/* Error state */}
      {error && (
        <div className="p-4 rounded-lg border border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/10 text-[color:var(--color-danger-red-400)]">
          <div className="flex items-center gap-2">
            <AlertCircle className="h-5 w-5" />
            <span>Failed to load deployments: {error.message}</span>
          </div>
        </div>
      )}

      {/* Loading state */}
      {isLoading && !deployments && (
        <div className="flex items-center justify-center py-12">
          <Loader2 className="h-8 w-8 animate-spin text-[color:var(--color-primary-blue-400)]" />
        </div>
      )}

      {/* Empty state */}
      {!isLoading && deployments && deployments.length === 0 && (
        <div className="text-center py-12 border border-[color:var(--color-contrast-light)]/10 rounded-lg bg-[color:var(--color-neutral-slate-900)]/50">
          <Server className="h-12 w-12 text-[color:var(--color-neutral-slate-600)] mx-auto mb-4" />
          <h3 className="text-lg font-medium text-[color:var(--color-contrast-light)] mb-2">No deployments yet</h3>
          <p className="text-[color:var(--color-neutral-slate-400)] max-w-md mx-auto">
            Start a new deployment from the Dashboard to see your deployed scenarios here.
          </p>
          <RclButton
            onClick={onBack}
            className="mt-4 px-4 py-2 rounded-lg bg-[color:var(--color-primary-blue-500)] hover:bg-[color:var(--color-primary-blue-600)] text-[color:var(--color-contrast-light)] font-medium transition-colors"
          >
            Go to Dashboard
          </RclButton>
        </div>
      )}

      {/* Deployments list */}
      {deployments && deployments.length > 0 && (
        <div className="space-y-3">
          {deployments.map((deployment) => {
            // Use real-time progress from polling if available, fall back to initial API data
            const liveProgress = progressMap[deployment.id];
            const progressStep = liveProgress?.progress_step ?? deployment.progress_step;
            const progressPercent = liveProgress?.progress_percent ?? deployment.progress_percent ?? 0;

            return (
              <DeploymentCard
                key={deployment.id}
                deployment={deployment}
                progressStep={progressStep}
                progressPercent={progressPercent}
                onSelect={() => selectDeployment(deployment.id)}
                onInspect={() => handleInspect(deployment.id)}
                onDelete={() => setShowDeleteDialog(deployment.id)}
                isInspecting={inspectMutation.isPending && inspectMutation.variables === deployment.id}
              />
            );
          })}
        </div>
      )}

      {/* Delete confirmation dialog */}
      {showDeleteDialog && (
        <div className="fixed inset-0 bg-[color:var(--color-contrast-dark)]/50 flex items-center justify-center z-50">
          <div className="bg-[color:var(--color-neutral-slate-900)] border border-[color:var(--color-contrast-light)]/10 rounded-lg p-6 max-w-md w-full mx-4">
            <h3 className="text-lg font-semibold text-[color:var(--color-contrast-light)] mb-2">Delete Deployment</h3>
            <p className="text-[color:var(--color-neutral-slate-400)] mb-4">
              Are you sure you want to delete this deployment record?
            </p>
            <label className="flex items-center gap-2 mb-3 text-sm">
              <RclCheckbox
                checked={deleteStopOnVPS}
                onChange={(e) => setDeleteStopOnVPS(e.target.checked)}
                className="rounded border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-neutral-slate-800)] text-[color:var(--color-primary-blue-500)] focus:ring-[color:var(--color-primary-blue-500)]"
              />
              <span className="text-[color:var(--color-neutral-slate-300)]">Also stop the scenario on the VPS</span>
            </label>
            <label className="flex items-center gap-2 mb-4 text-sm">
              <RclCheckbox
                checked={deleteCleanupBundles}
                onChange={(e) => setDeleteCleanupBundles(e.target.checked)}
                className="rounded border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-neutral-slate-800)] text-[color:var(--color-primary-blue-500)] focus:ring-[color:var(--color-primary-blue-500)]"
              />
              <span className="text-[color:var(--color-neutral-slate-300)]">Also delete associated bundle files (local + VPS)</span>
            </label>
            <div className="flex justify-end gap-3">
              <RclButton
                onClick={() => {
                  setShowDeleteDialog(null);
                  setDeleteStopOnVPS(false);
                  setDeleteCleanupBundles(false);
                }}
                className="px-4 py-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5 transition-colors"
              >
                Cancel
              </RclButton>
              <RclButton
                onClick={handleDelete}
                disabled={deleteMutation.isPending}
                className="px-4 py-2 rounded-lg bg-[color:var(--color-danger-red-500)] hover:bg-[color:var(--color-danger-red-600)] text-[color:var(--color-contrast-light)] font-medium transition-colors disabled:opacity-50"
              >
                {deleteMutation.isPending ? "Deleting..." : "Delete"}
              </RclButton>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

// Status badge component
function DeploymentStatus({ status }: { status: DeploymentSummary["status"] }) {
  const info = getStatusInfo(status);
  const tone = { slate: "neutral", blue: "info", emerald: "success", red: "danger", amber: "warning" } as const;

  const icons = {
    clock: Clock,
    loader: Loader2,
    check: CheckCircle2,
    "check-circle": CheckCircle2,
    "x-circle": XCircle,
    pause: Pause,
    help: AlertCircle,
  };

  const IconComponent = icons[info.icon as keyof typeof icons] || AlertCircle;
  const isAnimated = info.icon === "loader";

  return (
    <RclStatusBadge tone={tone[info.color as keyof typeof tone]} className="gap-1.5">
      <IconComponent className={cn("h-3.5 w-3.5", isAnimated && "animate-spin")} />
      {info.label}
    </RclStatusBadge>
  );
}

// Deployment card component
interface DeploymentCardProps {
  deployment: DeploymentSummary;
  progressStep?: string;
  progressPercent?: number;
  onSelect: () => void;
  onInspect: () => void;
  onDelete: () => void;
  isInspecting: boolean;
}

function DeploymentCard({
  deployment,
  progressStep,
  progressPercent = 0,
  onSelect,
  onInspect,
  onDelete,
  isInspecting,
}: DeploymentCardProps) {
  const formattedDate = deployment.last_deployed_at
    ? new Date(deployment.last_deployed_at).toLocaleString()
    : new Date(deployment.created_at).toLocaleString();

  const isInProgress = deployment.status === "setup_running" || deployment.status === "deploying" || deployment.status === "pending";

  return (
    <div className="border border-[color:var(--color-contrast-light)]/10 rounded-lg bg-[color:var(--color-neutral-slate-900)]/50 p-4 hover:border-[color:var(--color-contrast-light)]/20 transition-colors">
      <div className="flex items-start justify-between gap-4">
        {/* Left: Info */}
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-3 mb-2">
            <h3 className="text-lg font-medium text-[color:var(--color-contrast-light)] truncate">
              {deployment.name}
            </h3>
            <DeploymentStatus status={deployment.status} />
          </div>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-[color:var(--color-neutral-slate-400)]">
            <span className="flex items-center gap-1.5">
              <Server className="h-4 w-4" />
              {deployment.scenario_id}
            </span>
            {deployment.domain && (
              <span className="flex items-center gap-1.5">
                <Globe className="h-4 w-4" />
                {deployment.domain}
              </span>
            )}
            <span className="flex items-center gap-1.5">
              <Clock className="h-4 w-4" />
              {formattedDate}
            </span>
          </div>
          {deployment.error_message && (
            <p className="mt-2 text-sm text-[color:var(--color-danger-red-400)] truncate">
              Error: {deployment.error_message}
            </p>
          )}
        </div>

        {/* Right: Actions */}
        <div className="flex items-center gap-2">
          <RclButton
            onClick={(e) => {
              e.stopPropagation();
              onInspect();
            }}
            disabled={isInspecting}
            className={cn(
              "p-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5 transition-colors",
              isInspecting && "opacity-50 cursor-not-allowed"
            )}
            title="Inspect deployment"
          >
            {isInspecting ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Search className="h-4 w-4" />
            )}
          </RclButton>
          {deployment.domain && deployment.status === "deployed" && (
            <a
              href={`https://${deployment.domain}`}
              target="_blank"
              rel="noopener noreferrer"
              onClick={(e) => e.stopPropagation()}
              className="p-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5 transition-colors"
              title="Open in browser"
            >
              <ExternalLink className="h-4 w-4" />
            </a>
          )}
          <RclButton
            onClick={(e) => {
              e.stopPropagation();
              onSelect();
            }}
            className="p-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5 transition-colors"
            title="View details"
          >
            <Eye className="h-4 w-4" />
          </RclButton>
          <RclButton
            onClick={(e) => {
              e.stopPropagation();
              onDelete();
            }}
            className="p-2 rounded-lg border border-[color:var(--color-danger-red-500)]/30 hover:bg-[color:var(--color-danger-red-500)]/10 text-[color:var(--color-danger-red-400)] transition-colors"
            title="Delete deployment"
          >
            <Trash2 className="h-4 w-4" />
          </RclButton>
        </div>
      </div>

      {/* Progress bar for in-progress deployments */}
      {isInProgress && (
        <div className="mt-3 pt-3 border-t border-[color:var(--color-contrast-light)]/10">
          <div className="flex items-center justify-between text-xs text-[color:var(--color-neutral-slate-400)] mb-1.5">
            <span className="flex items-center gap-1.5">
              <Loader2 className="h-3 w-3 animate-spin" />
              {progressStep ?? "Starting..."}
            </span>
            <span className="font-medium">{Math.round(progressPercent)}%</span>
          </div>
          <div className="w-full bg-[color:var(--color-neutral-slate-700)] rounded-full h-2 overflow-hidden">
            <div
              className="h-2 rounded-full bg-gradient-to-r from-[color:var(--color-primary-blue-500)] to-[color:var(--color-success-emerald-500)] transition-all duration-500 ease-out"
              style={{ width: `${Math.min(progressPercent, 100)}%` }}
            />
          </div>
        </div>
      )}
    </div>
  );
}
