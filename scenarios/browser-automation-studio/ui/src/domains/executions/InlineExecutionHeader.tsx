/**
 * InlineExecutionHeader Component
 *
 * Simplified header for the inline execution viewer used in Project view.
 * Shows action buttons: Re-run, Export, Close.
 */

import { RotateCw, Download, X, Loader2, Square } from 'lucide-react';
import { selectors } from '@constants/selectors';

export interface InlineExecutionHeaderProps {
  /** Workflow name to display */
  workflowName?: string;
  /** Execution status for display */
  status?: 'pending' | 'running' | 'completed' | 'failed' | 'cancelled';
  /** Callback when re-run is clicked */
  onRerun?: () => void;
  /** Callback when export is clicked */
  onExport?: () => void;
  /** Requests cancellation for an active execution. */
  onStop?: () => void;
  /** Callback when close is clicked */
  onClose: () => void;
  /** Whether re-run is available */
  canRerun?: boolean;
  /** Whether export is available */
  canExport?: boolean;
  /** Whether an export is in progress */
  isExporting?: boolean;
  /** Whether a re-run is in progress */
  isRerunning?: boolean;
  /** Whether a stop request is in flight. */
  isStopping?: boolean;
  /** Current execution liveness summary, when timeline activity is available. */
  heartbeatLabel?: string | null;
}

function getStatusBadge(status: InlineExecutionHeaderProps['status']) {
  if (!status) return null;

  const baseClasses = 'px-2 py-0.5 text-xs font-medium rounded-full';

  switch (status) {
    case 'running':
      return (
        <span data-testid={selectors.executions.viewer.status} className={`${baseClasses} bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]`}>
          Running
        </span>
      );
    case 'completed':
      return (
        <span data-testid={selectors.executions.viewer.statusCompleted} className={`${baseClasses} bg-[color:var(--color-success-green-500)]/20 text-[color:var(--color-success-green-400)]`}>
          Completed
        </span>
      );
    case 'failed':
      return (
        <span data-testid={selectors.executions.viewer.statusFailed} className={`${baseClasses} bg-[color:var(--color-danger-red-500)]/20 text-[color:var(--color-danger-red-400)]`}>
          Failed
        </span>
      );
    case 'cancelled':
      return (
        <span data-testid={selectors.executions.viewer.statusCancelled} className={`${baseClasses} bg-[color:var(--color-warning-yellow-500)]/20 text-[color:var(--color-warning-yellow-400)]`}>
          Cancelled
        </span>
      );
    case 'pending':
      return (
        <span data-testid={selectors.executions.viewer.status} className={`${baseClasses} bg-[color:var(--color-neutral-gray-500)]/20 text-[color:var(--color-neutral-gray-400)]`}>
          Pending
        </span>
      );
    default:
      return null;
  }
}

export function InlineExecutionHeader({
  workflowName,
  status,
  onRerun,
  onExport,
  onStop,
  onClose,
  canRerun = true,
  canExport = true,
  isExporting = false,
  isRerunning = false,
  isStopping = false,
  heartbeatLabel,
}: InlineExecutionHeaderProps) {
  const canStop = Boolean(onStop) && (status === 'pending' || status === 'running');

  return (
    <div className="flex items-center justify-between px-4 py-3 border-b border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)]">
      {/* Left: Title and status */}
      <div className="flex items-center gap-3 min-w-0">
        <h3 className="text-sm font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-neutral-gray-100)] truncate">
          {workflowName || 'Execution'}
        </h3>
        {getStatusBadge(status)}
        {heartbeatLabel && (
          <span
            data-testid={selectors.heartbeat.indicator}
            className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]"
            title={heartbeatLabel}
          >
            {heartbeatLabel}
          </span>
        )}
      </div>

      {/* Right: Action buttons */}
      <div className="flex items-center gap-2">
        {/* Re-run button */}
        {onRerun && canRerun && (
          <button
            type="button"
            onClick={onRerun}
            disabled={isRerunning || status === 'running'}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            title="Run workflow again"
            data-testid={selectors.executions.viewer.rerunButton}
          >
            {isRerunning ? (
              <Loader2 size={14} className="animate-spin" />
            ) : (
              <RotateCw size={14} />
            )}
            <span className="hidden sm:inline">Re-run</span>
          </button>
        )}

        {canStop && (
          <button
            type="button"
            onClick={onStop}
            disabled={isStopping}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-sm font-medium text-[color:var(--color-danger-red-700)] dark:text-[color:var(--color-danger-red-300)] bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-950)]/30 hover:bg-[color:var(--color-danger-red-100)] dark:hover:bg-[color:var(--color-danger-red-950)]/50 rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            title="Stop execution"
            data-testid={selectors.executions.viewer.stopButton}
          >
            {isStopping ? <Loader2 size={14} className="animate-spin" /> : <Square size={14} />}
            <span className="hidden sm:inline">Stop</span>
          </button>
        )}

        {/* Export button */}
        {onExport && canExport && (
          <button
            type="button"
            onClick={onExport}
            disabled={isExporting}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-800)] hover:bg-[color:var(--color-neutral-gray-200)] dark:hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            title="Export execution replay"
            data-testid={selectors.executions.actions.exportReplayButton}
          >
            {isExporting ? (
              <Loader2 size={14} className="animate-spin" />
            ) : (
              <Download size={14} />
            )}
            <span className="hidden sm:inline">Export</span>
          </button>
        )}

        {/* Close button */}
        <button
          type="button"
          onClick={onClose}
          className="inline-flex items-center justify-center w-8 h-8 text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-700)] dark:hover:text-[color:var(--color-neutral-gray-200)] hover:bg-[color:var(--color-neutral-gray-100)] dark:hover:bg-[color:var(--color-neutral-gray-800)] rounded-lg transition-colors"
          title="Close viewer"
        >
          <X size={18} />
        </button>
      </div>
    </div>
  );
}
