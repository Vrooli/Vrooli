import {
  ClipboardCheck,
  Move,
  Share2,
  RefreshCw,
  Search,
  Settings, GitCompareArrows } from "lucide-react";
import type { RepoStatus, HealthResponse, SyncStatusResponse } from "../lib/api";
import type { ViewingCommit } from "./HistoryModeHeader";
import type { ViewingFileBlame } from "./BlameModeHeader";
import { BranchSelector, type BranchActions, type RepoActions } from "./BranchSelector";
import { HealthIndicator } from "@vrooli/react-component-library/HealthIndicator/1";
import { FileStatsBadges } from "./FileStatsBadges";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { HistoryModeHeader } from "./HistoryModeHeader";
import { BlameModeHeader } from "./BlameModeHeader";
import { SyncButton } from "./SyncButton";
import { useHeaderState } from "../hooks/useHeaderState";
import { useBranches, useHealth, useHealthIssueCount } from "../lib/hooks";
import { useMemo } from "react";

interface StatusHeaderProps {
  status?: RepoStatus;
  health?: HealthResponse;
  syncStatus?: SyncStatusResponse;
  branchActions: BranchActions;
  repoActions?: RepoActions;
  onRepoChange?: (repoId: string | null) => void;
  repoId?: string | null;
  isLoading: boolean;
  onRefresh: () => void;
  onOpenSettings: () => void;
  /** Desktop only: enter the temporary mode that shows pane drag grips. */
  paneDragEnabled?: boolean;
  onTogglePaneDrag?: () => void;
  /** Actionable repository-health findings; drives the settings badge. */
  healthIssueCount?: number;
  onOpenUpstreamInfo?: () => void;
  onOpenFileSearch?: () => void;
  onOpenReview?: () => void;
  /** Opens Release Desk mode (compare two branches and draft release notes). */
  onOpenReleaseDesk?: () => void;
  onOpenSourceDistributions?: () => void;
  viewingCommit?: ViewingCommit | null;
  onExitHistoryMode?: () => void;
  viewingFileBlame?: ViewingFileBlame | null;
  onExitBlameMode?: () => void;
  onPush?: () => void;
  onPull?: () => void;
  isPushing?: boolean;
  isPulling?: boolean;
  /** Phase and elapsed time while a remote operation is running. */
  syncProgressLabel?: string;
}

export function StatusHeader({
  status,
  health,
  syncStatus,
  branchActions,
  repoActions,
  onRepoChange,
  repoId,
  isLoading,
  onRefresh,
  onOpenSettings,
  paneDragEnabled,
  onTogglePaneDrag,
  healthIssueCount,
  onOpenUpstreamInfo,
  onOpenFileSearch,
  onOpenReview,
  onOpenReleaseDesk,
  onOpenSourceDistributions,
  viewingCommit,
  onExitHistoryMode,
  viewingFileBlame,
  onExitBlameMode,
  onPush,
  onPull,
  isPushing,
  isPulling,
  syncProgressLabel
}: StatusHeaderProps) {
  const healthQuery = useHealth();
  const currentHealth = health ?? healthQuery.data;
  const branchesQuery = useBranches(repoId, Boolean(repoId));
  const currentBranchActions = useMemo(() => ({
    ...branchActions,
    branches: branchesQuery.data,
    isLoading: branchesQuery.isLoading,
  }), [branchActions, branchesQuery.data, branchesQuery.isLoading]);
  const { isHealthy, cleanDetails } =
    useHeaderState(status, currentHealth, syncStatus);
  const liveHealthIssueCount = useHealthIssueCount(repoId);
  const displayedHealthIssueCount = healthIssueCount ?? liveHealthIssueCount;
  const headerLoading = isLoading || healthQuery.isLoading;

  if (viewingFileBlame && onExitBlameMode) {
    return <BlameModeHeader file={viewingFileBlame} onExit={onExitBlameMode} />;
  }

  if (viewingCommit && onExitHistoryMode) {
    return <HistoryModeHeader commit={viewingCommit} onExit={onExitHistoryMode} />;
  }

  return (
    <header
      className="relative z-30 flex items-center justify-between px-4 py-3 border-b border-slate-800 bg-app-surface"
      data-testid="status-header"
    >
      <div className="flex items-center gap-4">
        {/* Branch Info */}
        <div className="flex items-center gap-2" data-testid="branch-info">
          <BranchSelector
            status={status}
            syncStatus={syncStatus}
            actions={currentBranchActions}
            repoActions={repoActions}
            onRepoChange={onRepoChange}
            onOpenUpstreamInfo={onOpenUpstreamInfo}
            commitOid={status?.branch.oid}
          />
        </div>

        {/* Sync Button */}
        {onPush && onPull && (
          <SyncButton
            ahead={syncStatus?.ahead ?? 0}
            behind={syncStatus?.behind ?? 0}
            canPush={syncStatus?.can_push ?? false}
            canPull={syncStatus?.can_pull ?? false}
            onPush={onPush}
            onPull={onPull}
            isPushing={isPushing ?? false}
            isPulling={isPulling ?? false}
            progressLabel={syncProgressLabel}
            warning={syncStatus?.safety_warnings?.join("; ")}
          />
        )}
      </div>

      <div className="flex items-center gap-4">
        <FileStatsBadges
          staged={status?.summary.staged ?? 0}
          unstaged={status?.summary.unstaged ?? 0}
          untracked={status?.summary.untracked ?? 0}
          conflicts={status?.summary.conflicts ?? 0}
          cleanDetails={cleanDetails}
          variant="compact"
        />

        <div
          data-testid="health-status"
          title={isHealthy ? "All systems healthy" : "System issues detected"}
        >
          <HealthIndicator state={isHealthy ? "healthy" : currentHealth ? "degraded" : "unknown"} />
        </div>

        <IconButton
          onClick={onOpenReview}
          aria-label="Scenario review"
          size="xs"
          surface="ghost"
          title="Scenario review"
          data-testid="review-button"
        >
          <ClipboardCheck className="h-4 w-4 text-app-muted-foreground" />
        </IconButton>

        {onOpenReleaseDesk && (
          <div className="group relative">
            <IconButton
              onClick={onOpenReleaseDesk}
              aria-label="Release Desk"
              size="xs"
              surface="ghost"
              aria-describedby="release-desk-entry-hint"
              data-testid="release-desk-button"
            >
              <GitCompareArrows className="h-4 w-4 text-app-info" />
            </IconButton>
            <div id="release-desk-entry-hint" role="tooltip" className="pointer-events-none invisible absolute right-0 top-full z-40 mt-2 w-64 rounded-lg border border-app-border bg-app-surface p-3 text-xs leading-relaxed text-slate-300 shadow-lg group-hover:visible group-focus-within:visible">
              <strong className="block text-sm text-sky-300">Release Desk</strong>
              Compare branches and draft the pull request and release notes. You review the draft before sharing.
            </div>
          </div>
        )}

        {onOpenSourceDistributions && <IconButton onClick={onOpenSourceDistributions} aria-label="Source distributions" size="xs" surface="ghost" title="Source distributions" data-testid="source-distributions-button"><Share2 className="h-4 w-4 text-app-primary" /></IconButton>}

        <IconButton
          onClick={onOpenFileSearch}
          aria-label="Search files (Ctrl+K)"
          size="xs"
          surface="ghost"
          title="Search files (Ctrl+K)"
          data-testid="file-search-button"
        >
          <Search className="h-4 w-4 text-app-muted-foreground" />
        </IconButton>

        {onTogglePaneDrag && (
          <IconButton
            onClick={onTogglePaneDrag}
            aria-label={paneDragEnabled ? "Finish rearranging panes" : "Rearrange panes"}
            aria-pressed={paneDragEnabled}
            title={paneDragEnabled ? "Finish rearranging panes (Esc)" : "Rearrange panes"}
            data-testid="pane-rearrange-button"
          >
            <Move className={`h-4 w-4 ${paneDragEnabled ? "text-cyan-300" : "text-app-muted-foreground"}`} />
          </IconButton>
        )}

        <IconButton
          onClick={onOpenSettings}
          aria-label={
            displayedHealthIssueCount > 0
              ? `Review repository health (${displayedHealthIssueCount} ${displayedHealthIssueCount === 1 ? "issue" : "issues"})`
              : "Open settings"
          }
          title={displayedHealthIssueCount > 0 ? "Review repository health issues" : "Open settings"}
          data-testid="settings-button"
        >
          <span className="relative inline-flex">
            <Settings className="h-4 w-4 text-app-muted-foreground" />
            {/* Actionable findings only, so a lit dot always means something to do. */}
            {displayedHealthIssueCount > 0 && (
              <span
                className="absolute -right-1 -top-1 h-2 w-2 rounded-full bg-amber-400 ring-2 ring-slate-900"
                data-testid="settings-health-badge"
              />
            )}
          </span>
        </IconButton>

        <IconButton
          onClick={onRefresh}
          disabled={headerLoading}
          aria-label="Refresh status"
          size="xs"
          surface="ghost"
          data-testid="refresh-button"
        >
          <RefreshCw className={`h-4 w-4 text-app-muted-foreground ${headerLoading ? "animate-spin" : ""}`} />
        </IconButton>
      </div>
    </header>
  );
}
