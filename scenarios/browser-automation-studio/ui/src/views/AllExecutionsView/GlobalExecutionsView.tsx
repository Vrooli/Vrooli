import React, { useState, useEffect, useCallback, useMemo } from 'react';
import { Search, X, ChevronLeft, Clock, Filter, RefreshCw, CheckCircle, XCircle, Loader, Ban, AlertCircle } from 'lucide-react';
import { logger } from '@utils/logger';
import { formatRelativeTime } from '@utils/relativeTime';
import toast from 'react-hot-toast';
import { loadGlobalExecutions, type ExecutionStatus, type GlobalExecutionItem } from './controllers/executionListController';

interface GlobalExecutionsViewProps {
  onBack: () => void;
  onViewExecution: (executionId: string, workflowId: string) => void;
}

const formatDuration = (ms: number): string => {
  if (ms < 1000) return `${ms}ms`;
  const seconds = Math.floor(ms / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  const remainingSeconds = seconds % 60;
  return `${minutes}m ${remainingSeconds}s`;
};

type StatusFilter = 'all' | ExecutionStatus;

interface ExecutionListItemProps {
  execution: GlobalExecutionItem;
  onViewExecution: (executionId: string, workflowId: string) => void;
}

const StatusIcon: React.FC<{ status: ExecutionStatus; size?: number }> = ({ status, size = 16 }) => {
  switch (status) {
    case 'completed':
      return <CheckCircle size={size} className="text-[color:var(--color-success-green-400)]" />;
    case 'failed':
      return <XCircle size={size} className="text-[color:var(--color-danger-red-400)]" />;
    case 'running':
      return <Loader size={size} className="text-[color:var(--color-primary-blue-400)] animate-spin" />;
    case 'pending':
      return <Clock size={size} className="text-[color:var(--color-warning-yellow-400)]" />;
    case 'cancelled':
      return <Ban size={size} className="text-[color:var(--color-neutral-gray-400)]" />;
    default:
      return <AlertCircle size={size} className="text-[color:var(--color-neutral-gray-400)]" />;
  }
};

const StatusBadge: React.FC<{ status: ExecutionStatus }> = ({ status }) => {
  const config = {
    completed: { bg: 'bg-[color:var(--color-success-green-500)]/20', text: 'text-[color:var(--color-success-green-400)]', label: 'Completed' },
    failed: { bg: 'bg-[color:var(--color-danger-red-500)]/20', text: 'text-[color:var(--color-danger-red-400)]', label: 'Failed' },
    running: { bg: 'bg-[color:var(--color-primary-blue-500)]/20', text: 'text-[color:var(--color-primary-blue-400)]', label: 'Running' },
    pending: { bg: 'bg-[color:var(--color-warning-yellow-500)]/20', text: 'text-[color:var(--color-warning-yellow-400)]', label: 'Pending' },
    cancelled: { bg: 'bg-[color:var(--color-neutral-gray-500)]/20', text: 'text-[color:var(--color-neutral-gray-400)]', label: 'Cancelled' },
  };
  const { bg, text, label } = config[status] ?? config.cancelled;

  return (
    <span className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-medium ${bg} ${text}`}>
      <StatusIcon status={status} size={12} />
      {label}
    </span>
  );
};

const ExecutionListItem = React.memo(function ExecutionListItem({
  execution,
  onViewExecution,
}: ExecutionListItemProps) {
  return (
    <div
      onClick={() => onViewExecution(execution.id, execution.workflowId)}
      className="group flex items-center gap-3 p-3 rounded-lg hover:bg-[color:var(--color-neutral-gray-700)]/50 cursor-pointer transition-colors border border-transparent hover:border-[color:var(--color-neutral-gray-600)]"
    >
      <div className="flex items-center justify-center w-10 h-10 bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg transition-colors">
        <StatusIcon status={execution.status} size={20} />
      </div>
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium text-surface truncate">{execution.workflowName}</span>
          <StatusBadge status={execution.status} />
        </div>
        <div className="text-xs text-[color:var(--color-neutral-gray-500)] truncate">
          {execution.projectName && <span>{execution.projectName} &middot; </span>}
          <Clock className="inline w-3 h-3 mr-1" />
          {formatRelativeTime(execution.startedAt)}
          {execution.duration && (
            <span> &middot; {formatDuration(execution.duration)}</span>
          )}
        </div>
        {execution.error && (
          <div className="text-xs text-[color:var(--color-danger-red-400)] truncate mt-1">{execution.error}</div>
        )}
      </div>
      <svg className="w-4 h-4 text-[color:var(--color-neutral-gray-500)] group-hover:text-[color:var(--color-neutral-gray-300)] transition-colors" fill="none" stroke="currentColor" viewBox="0 0 24 24">
        <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
      </svg>
    </div>
  );
});

export const GlobalExecutionsView: React.FC<GlobalExecutionsViewProps> = ({
  onBack,
  onViewExecution,
}) => {
  const [executions, setExecutions] = useState<GlobalExecutionItem[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [searchTerm, setSearchTerm] = useState('');
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [showFilters, setShowFilters] = useState(false);

  const fetchAllExecutions = useCallback(async (refresh = false) => {
    if (refresh) {
      setIsRefreshing(true);
    } else {
      setIsLoading(true);
    }

    try {
      const executionItems = await loadGlobalExecutions(200);
      setExecutions(executionItems);
    } catch (error) {
      logger.error('Failed to fetch all executions', { component: 'GlobalExecutionsView', action: 'fetchAllExecutions' }, error);
      toast.error('Failed to load executions');
    } finally {
      setIsLoading(false);
      setIsRefreshing(false);
    }
  }, []);

  // Fetch once on mount
  useEffect(() => {
    fetchAllExecutions();
  }, [fetchAllExecutions]);

  // Only poll when there are active executions (running/pending)
  useEffect(() => {
    const hasActiveExecutions = executions.some(
      e => e.status === 'running' || e.status === 'pending'
    );
    if (!hasActiveExecutions) return;

    const interval = setInterval(() => {
      fetchAllExecutions(true);
    }, 15000);

    return () => clearInterval(interval);
  }, [fetchAllExecutions, executions]);

  const { filteredExecutions, stats } = useMemo(() => {
    const term = searchTerm.trim().toLowerCase();
    const filtered: GlobalExecutionItem[] = [];
    const nextStats = { running: 0, completed: 0, failed: 0, total: executions.length };

    for (const execution of executions) {
      if (execution.status === 'running' || execution.status === 'pending') nextStats.running += 1;
      if (execution.status === 'completed') nextStats.completed += 1;
      if (execution.status === 'failed') nextStats.failed += 1;

      const matchesStatus = statusFilter === 'all' || execution.status === statusFilter;
      const matchesSearch =
        term.length === 0 ||
        execution.workflowName.toLowerCase().includes(term) ||
        execution.projectName?.toLowerCase().includes(term) ||
        execution.id.toLowerCase().includes(term);

      if (matchesStatus && matchesSearch) {
        filtered.push(execution);
      }
    }

    return { filteredExecutions: filtered, stats: nextStats };
  }, [executions, statusFilter, searchTerm]);

  return (
    <div className="flex-1 flex flex-col min-h-[100svh] overflow-hidden bg-flow-bg">
      {/* Header */}
      <header className="sticky top-0 z-30 border-b border-[color:var(--color-neutral-gray-800)] bg-flow-bg/95 backdrop-blur supports-[backdrop-filter]:bg-flow-bg/90">
        <div className="px-4 py-4 sm:px-6">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-4">
              <button
                onClick={onBack}
                className="p-2 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors"
                title="Back to Dashboard"
              >
                <ChevronLeft size={20} />
              </button>
              <div>
                <h1 className="text-xl font-bold text-surface">All Executions</h1>
                <p className="text-sm text-[color:var(--color-neutral-gray-400)]">
                  {isLoading ? 'Loading...' : `${filteredExecutions.length} of ${stats.total} execution${stats.total !== 1 ? 's' : ''}`}
                </p>
              </div>
            </div>
            <button
              onClick={() => fetchAllExecutions(true)}
              disabled={isRefreshing}
              className="flex items-center gap-2 px-3 py-1.5 text-subtle hover:text-surface bg-[color:var(--color-neutral-gray-800)]/50 hover:bg-[color:var(--color-neutral-gray-700)] border border-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50"
              title="Refresh"
            >
              <RefreshCw size={14} className={isRefreshing ? 'animate-spin' : ''} />
              <span className="text-sm hidden sm:inline">Refresh</span>
            </button>
          </div>

          {/* Stats Bar */}
          {!isLoading && stats.total > 0 && (
            <div className="mt-3 flex items-center gap-4">
              {stats.running > 0 && (
                <div className="flex items-center gap-1.5 text-sm">
                  <span className="w-2 h-2 bg-[color:var(--color-primary-blue-400)] rounded-full animate-pulse" />
                  <span className="text-[color:var(--color-primary-blue-400)] font-medium">{stats.running} running</span>
                </div>
              )}
              <div className="flex items-center gap-1.5 text-sm text-[color:var(--color-neutral-gray-500)]">
                <CheckCircle size={14} className="text-[color:var(--color-success-green-400)]" />
                <span>{stats.completed} completed</span>
              </div>
              {stats.failed > 0 && (
                <div className="flex items-center gap-1.5 text-sm text-[color:var(--color-neutral-gray-500)]">
                  <XCircle size={14} className="text-[color:var(--color-danger-red-400)]" />
                  <span>{stats.failed} failed</span>
                </div>
              )}
            </div>
          )}

          {/* Search and Filters */}
          <div className="mt-4 flex flex-col sm:flex-row gap-3">
            <div className="relative flex-1">
              <Search size={16} className="absolute left-3 top-1/2 -translate-y-1/2 text-[color:var(--color-neutral-gray-500)]" />
              <input
                type="text"
                placeholder="Search executions..."
                value={searchTerm}
                onChange={(e) => setSearchTerm(e.target.value)}
                className="w-full pl-10 pr-10 py-2 bg-flow-node border border-[color:var(--color-neutral-gray-700)] rounded-lg text-surface placeholder-[color:var(--color-neutral-gray-500)] focus:outline-none focus:border-flow-accent focus:ring-2 focus:ring-flow-accent/50"
              />
              {searchTerm && (
                <button
                  onClick={() => setSearchTerm('')}
                  className="absolute right-3 top-1/2 -translate-y-1/2 text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-neutral-gray-300)]"
                >
                  <X size={16} />
                </button>
              )}
            </div>
            <button
              onClick={() => setShowFilters(!showFilters)}
              className={`flex items-center gap-2 px-3 py-2 rounded-lg border transition-colors ${
                showFilters || statusFilter !== 'all'
                  ? 'bg-flow-accent/20 border-flow-accent text-flow-accent'
                  : 'bg-[color:var(--color-neutral-gray-800)]/50 border-[color:var(--color-neutral-gray-700)] text-subtle hover:text-surface'
              }`}
            >
              <Filter size={16} />
              <span className="text-sm">Filters</span>
              {statusFilter !== 'all' && (
                <span className="px-1.5 py-0.5 bg-flow-accent/30 rounded text-xs">1</span>
              )}
            </button>
          </div>

          {/* Filter Options */}
          {showFilters && (
            <div className="mt-3 p-3 bg-[color:var(--color-neutral-gray-800)]/50 rounded-lg border border-[color:var(--color-neutral-gray-700)]">
              <label className="block text-xs text-[color:var(--color-neutral-gray-400)] mb-2">Status</label>
              <div className="flex flex-wrap gap-2">
                {[
                  { value: 'all', label: 'All' },
                  { value: 'running', label: 'Running' },
                  { value: 'pending', label: 'Pending' },
                  { value: 'completed', label: 'Completed' },
                  { value: 'failed', label: 'Failed' },
                  { value: 'cancelled', label: 'Cancelled' },
                ].map((option) => (
                  <button
                    key={option.value}
                    onClick={() => setStatusFilter(option.value as StatusFilter)}
                    className={`px-3 py-1.5 rounded-md text-sm transition-colors ${
                      statusFilter === option.value
                        ? 'bg-flow-accent text-[color:var(--color-contrast-light)]'
                        : 'bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-300)] hover:bg-[color:var(--color-neutral-gray-600)]'
                    }`}
                  >
                    {option.label}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </header>

      {/* Content */}
      <div className="flex-1 min-h-0 overflow-auto px-4 py-6 sm:px-6">
        {isLoading ? (
          <div className="space-y-4">
            {[1, 2, 3, 4, 5].map((i) => (
              <div key={i} className="animate-pulse flex items-center gap-3 p-3 bg-[color:var(--color-neutral-gray-800)]/30 rounded-lg">
                <div className="w-10 h-10 bg-[color:var(--color-neutral-gray-700)] rounded-lg" />
                <div className="flex-1">
                  <div className="h-4 bg-[color:var(--color-neutral-gray-700)] rounded w-1/3 mb-2" />
                  <div className="h-3 bg-[color:var(--color-neutral-gray-700)]/50 rounded w-1/2" />
                </div>
              </div>
            ))}
          </div>
        ) : filteredExecutions.length === 0 ? (
          <div className="text-center py-12">
            <div className="w-16 h-16 mx-auto mb-4 rounded-full bg-[color:var(--color-neutral-gray-800)] flex items-center justify-center">
              {statusFilter !== 'all' ? (
                <Filter size={28} className="text-[color:var(--color-neutral-gray-500)]" />
              ) : searchTerm ? (
                <Search size={28} className="text-[color:var(--color-neutral-gray-500)]" />
              ) : (
                <Clock size={28} className="text-[color:var(--color-neutral-gray-500)]" />
              )}
            </div>
            <h3 className="text-lg font-semibold text-surface mb-2">
              {statusFilter !== 'all'
                ? `No ${statusFilter} executions`
                : searchTerm
                ? 'No executions found'
                : 'No executions yet'}
            </h3>
            <p className="text-[color:var(--color-neutral-gray-400)]">
              {statusFilter !== 'all'
                ? `There are no executions with status "${statusFilter}"`
                : searchTerm
                ? `No executions match "${searchTerm}"`
                : 'Run a workflow to see execution history'}
            </p>
            {(searchTerm || statusFilter !== 'all') && (
              <button
                onClick={() => {
                  setSearchTerm('');
                  setStatusFilter('all');
                }}
                className="mt-4 text-flow-accent hover:text-[color:var(--color-primary-blue-400)] text-sm"
              >
                Clear filters
              </button>
            )}
          </div>
        ) : (
          <div className="space-y-1">
            {filteredExecutions.map((execution) => (
              <ExecutionListItem
                key={execution.id}
                execution={execution}
                onViewExecution={onViewExecution}
              />
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
