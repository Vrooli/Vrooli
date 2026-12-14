import React, { useState, useCallback, useMemo } from 'react';
import {
  CheckCircle2,
  XCircle,
  Loader2,
  Eye,
  Activity,
  Image,
  LineChart,
  X,
} from 'lucide-react';
import { useDashboardStore, type RecentExecution } from '@stores/dashboardStore';
import { useExecutionStore } from '../store';
import { TabEmptyState, ExecutionsEmptyPreview } from '@/views/DashboardView/previews';
import { ExecutionCard, type ExecutionCardData } from './ExecutionCard';
import { ExecutionFilters, type StatusFilter } from './ExecutionFilters';
import { InlineExecutionViewer } from '../InlineExecutionViewer';
import { onProfilerRender } from '@/lib/profiler';
import { logger } from '@utils/logger';
import toast from 'react-hot-toast';

interface ExecutionsTabProps {
  onViewExecution: (executionId: string, workflowId: string) => void;
  onNavigateToHome?: () => void;
  onCreateWorkflow?: () => void;
  /** Called when re-run is requested - if not provided, navigates to record page */
  onRerunWorkflow?: (workflowId: string) => void;
}

/** Convert RecentExecution to ExecutionCardData */
const toCardData = (execution: RecentExecution): ExecutionCardData => ({
  id: execution.id,
  workflowId: execution.workflowId,
  workflowName: execution.workflowName,
  projectName: execution.projectName,
  status: execution.status,
  startedAt: execution.startedAt,
  completedAt: execution.completedAt,
  error: execution.error,
});

export const ExecutionsTab: React.FC<ExecutionsTabProps> = ({
  onViewExecution,
  onNavigateToHome,
  onCreateWorkflow,
  onRerunWorkflow,
}) => {
  const {
    recentExecutions,
    runningExecutions,
    recentWorkflows,
    isLoadingExecutions,
    fetchRecentExecutions,
    fetchRunningExecutions,
  } = useDashboardStore();
  const { stopExecution, loadExecution, currentExecution, closeViewer } = useExecutionStore();
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [selectedExecutionId, setSelectedExecutionId] = useState<string | null>(null);

  const isViewerOpen = Boolean(currentExecution) && Boolean(selectedExecutionId);

  const handleRefresh = useCallback(async () => {
    setIsRefreshing(true);
    try {
      await Promise.all([fetchRecentExecutions(), fetchRunningExecutions()]);
    } finally {
      setIsRefreshing(false);
    }
  }, [fetchRecentExecutions, fetchRunningExecutions]);

  const handleStopExecution = useCallback(async (executionId: string) => {
    try {
      await stopExecution(executionId);
      await fetchRunningExecutions();
    } catch (error) {
      console.error('Failed to stop execution:', error);
    }
  }, [stopExecution, fetchRunningExecutions]);

  const handleSelectExecution = useCallback(async (executionId: string, _workflowId: string) => {
    try {
      setSelectedExecutionId(executionId);
      await loadExecution(executionId);
    } catch (error) {
      logger.error('Failed to load execution', { component: 'ExecutionsTab', executionId }, error);
      toast.error('Failed to load execution details');
      setSelectedExecutionId(null);
    }
  }, [loadExecution]);

  const handleCloseViewer = useCallback(() => {
    setSelectedExecutionId(null);
    closeViewer();
  }, [closeViewer]);

  const handleRerun = useCallback(() => {
    if (!currentExecution) return;
    if (onRerunWorkflow) {
      onRerunWorkflow(currentExecution.workflowId);
    } else {
      // Fallback: navigate to record page (this will be handled by parent)
      onViewExecution(currentExecution.id, currentExecution.workflowId);
    }
  }, [currentExecution, onRerunWorkflow, onViewExecution]);

  const handleRerunFromCard = useCallback((_executionId: string, workflowId: string) => {
    if (onRerunWorkflow) {
      onRerunWorkflow(workflowId);
    }
  }, [onRerunWorkflow]);

  const executionModel = useMemo(() => {
    const all = [...runningExecutions, ...recentExecutions];
    const counts = {
      all: all.length,
      running: 0,
      completed: 0,
      failed: 0,
    };
    const filtered: RecentExecution[] = [];
    const completed: RecentExecution[] = [];

    for (const execution of all) {
      const isRunning = execution.status === 'running' || execution.status === 'pending';
      const isCompleted = execution.status === 'completed';
      const isFailed = execution.status === 'failed' || execution.status === 'cancelled';

      if (isRunning) counts.running += 1;
      if (isCompleted) counts.completed += 1;
      if (isFailed) counts.failed += 1;

      const matchesFilter =
        statusFilter === 'all' ||
        (statusFilter === 'running' && isRunning) ||
        (statusFilter === 'completed' && isCompleted) ||
        (statusFilter === 'failed' && isFailed);

      if (matchesFilter) {
        filtered.push(execution);
        if (!isRunning) {
          completed.push(execution);
        }
      }
    }

    return {
      allExecutions: all,
      filteredExecutions: filtered,
      statusCounts: counts,
      runningCards: runningExecutions.map(toCardData),
      completedCards: completed.map(toCardData),
    };
  }, [runningExecutions, recentExecutions, statusFilter]);

  const {
    allExecutions,
    filteredExecutions,
    statusCounts,
    runningCards,
    completedCards,
  } = executionModel;

  // For the pulse strip summary
  const failedCount = statusCounts.failed;

  return (
    <React.Profiler id="ExecutionsTab" onRender={onProfilerRender}>
    <div className="absolute inset-0 flex">
      {/* Left side: Execution list */}
      <div className={`flex flex-col ${isViewerOpen ? 'w-1/2 border-r border-[color:var(--color-neutral-gray-800)]' : 'w-full'} transition-all duration-200`}>
        <div className="flex-1 overflow-y-auto p-4 space-y-6">
          {/* Pulse strip */}
          <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between bg-gradient-to-r from-[color:var(--color-neutral-gray-900)]/80 via-[color:var(--color-neutral-gray-900)] to-[color:var(--color-primary-blue-900)]/10 border border-[color:var(--color-neutral-gray-800)]/80 rounded-2xl p-4">
            <div className="flex flex-wrap items-center gap-2">
              <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-success-green-500)]/10 border border-[color:var(--color-success-green-500)]/30 text-[color:var(--color-success-green-100)]">
                <div className="w-2 h-2 rounded-full bg-[color:var(--color-success-green-400)] animate-pulse" />
                {runningExecutions.length} running
              </div>
              <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-danger-red-500)]/10 border border-[color:var(--color-danger-red-500)]/30 text-[color:var(--color-danger-red-100)]">
                <XCircle size={14} />
                {failedCount} failed
              </div>
              <div className="inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-[color:var(--color-neutral-gray-700)]/50 text-[color:var(--color-neutral-gray-100)] border border-[color:var(--color-neutral-gray-700)]">
                <LineChart size={14} />
                {allExecutions.length} total
              </div>
            </div>
            {allExecutions.length > 0 && !isViewerOpen && (
              <button
                onClick={() => {
                  const latest = allExecutions[0];
                  if (latest) {
                    handleSelectExecution(latest.id, latest.workflowId);
                  }
                }}
                className="hero-button-secondary w-full sm:w-auto justify-center"
              >
                Open latest run
              </button>
            )}
          </div>

          {/* Filter controls */}
          <ExecutionFilters
            statusFilter={statusFilter}
            onStatusFilterChange={setStatusFilter}
            statusCounts={statusCounts}
            onRefresh={handleRefresh}
            isRefreshing={isRefreshing || isLoadingExecutions}
            filters={['all', 'running', 'completed', 'failed']}
            showRefreshLabel
          />

          {/* Running Executions Section */}
          {runningExecutions.length > 0 && (statusFilter === 'all' || statusFilter === 'running') && (
            <div className="space-y-3">
              <h3 className="text-sm font-medium text-[color:var(--color-neutral-gray-300)] flex items-center gap-2">
                <div className="w-2 h-2 bg-[color:var(--color-success-green-500)] rounded-full animate-pulse" />
                Running Now ({runningExecutions.length})
              </h3>
              <div className="space-y-2">
                {runningCards.map((execution) => (
                  <ExecutionCard
                    key={execution.id}
                    execution={execution}
                    isRunning
                    isSelected={selectedExecutionId === execution.id}
                    onClick={handleSelectExecution}
                    onStop={handleStopExecution}
                  />
                ))}
              </div>
            </div>
          )}

          {/* Recent Executions Section */}
          <div className="space-y-3">
            <h3 className="text-sm font-medium text-[color:var(--color-neutral-gray-300)]">
              {statusFilter === 'all' ? 'Recent Executions' : `${statusFilter.charAt(0).toUpperCase() + statusFilter.slice(1)} Executions`}
            </h3>

            {isLoadingExecutions ? (
              <div className="flex items-center justify-center py-12">
                <Loader2 size={24} className="animate-spin text-[color:var(--color-neutral-gray-500)]" />
              </div>
            ) : filteredExecutions.length === 0 ? (
              <TabEmptyState
                icon={<Activity size={22} />}
                title="Watch your automations come alive"
                subtitle={
                  recentWorkflows.length > 0
                    ? `You have ${recentWorkflows.length} workflow${recentWorkflows.length !== 1 ? 's' : ''} ready to run.`
                    : 'Create a workflow, run it, and monitor every step with logs, screenshots, and metrics.'
                }
                preview={<ExecutionsEmptyPreview />}
                variant="polished"
                primaryCta={{
                  label: recentWorkflows.length > 0 ? 'Run a workflow' : 'Create your first workflow',
                  onClick:
                    (recentWorkflows.length > 0 ? onNavigateToHome : onCreateWorkflow) ??
                    onCreateWorkflow ??
                    (() => {}),
                }}
                secondaryCta={
                  recentWorkflows.length > 0 && onCreateWorkflow
                    ? { label: 'Create another workflow', onClick: onCreateWorkflow }
                    : undefined
                }
                progressPath={[
                  { label: 'Create workflow', completed: recentWorkflows.length > 0 },
                  { label: 'Run & monitor', active: true },
                  { label: 'Export results' },
                ]}
                features={[
                  {
                    title: 'Live monitoring',
                    description: 'Follow each browser action in real time with streaming logs.',
                    icon: <Eye size={16} />,
                  },
                  {
                    title: 'Step-by-step checks',
                    description: 'Progress, retries, and errors are captured automatically.',
                    icon: <CheckCircle2 size={16} />,
                  },
                  {
                    title: 'Visual evidence',
                    description: 'Screenshots attach to every critical step for quick validation.',
                    icon: <Image size={16} />,
                  },
                ]}
              />
            ) : (
              <div className="space-y-2">
                {completedCards.map((execution) => (
                  <ExecutionCard
                    key={execution.id}
                    execution={execution}
                    isSelected={selectedExecutionId === execution.id}
                    onClick={handleSelectExecution}
                    onRerun={onRerunWorkflow ? handleRerunFromCard : undefined}
                  />
                ))}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Right side: Execution viewer */}
      {isViewerOpen && currentExecution && (
        <div className="w-1/2 flex flex-col bg-[color:var(--color-neutral-gray-900)] relative overflow-hidden">
          {/* Close button for mobile */}
          <button
            onClick={handleCloseViewer}
            className="md:hidden absolute top-2 right-2 z-10 p-2 text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg"
          >
            <X size={20} />
          </button>
          <InlineExecutionViewer
            executionId={currentExecution.id}
            workflowId={currentExecution.workflowId}
            projectId=""
            onClose={handleCloseViewer}
            onRerun={onRerunWorkflow ? handleRerun : undefined}
          />
        </div>
      )}
    </div>
    </React.Profiler>
  );
};

export default ExecutionsTab;
