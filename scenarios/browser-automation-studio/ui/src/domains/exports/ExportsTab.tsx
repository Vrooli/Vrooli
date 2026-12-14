import React, { useEffect, useState, useCallback } from 'react';
import {
  Film,
  FileJson,
  Image,
  FolderOpen,
  HardDrive,
  Trash2,
  Eye,
  Pencil,
  RefreshCw,
  Loader2,
  Copy,
  Sparkles,
  Share2,
  Plus,
  Clock,
  CheckCircle2,
} from 'lucide-react';
import { useExportStore, type Export } from './store';
import { useDashboardStore } from '@stores/dashboardStore';
import { formatDistanceToNow } from 'date-fns';
import { toast } from 'react-hot-toast';
import { useConfirmDialog } from '@hooks/useConfirmDialog';
import { ConfirmDialog } from '@shared/ui';
import { TabEmptyState, ExportsEmptyPreview } from '@/views/DashboardView/previews';
import { useNewExportFlow } from './hooks/useNewExportFlow';
import { useEditExportFlow } from './hooks/useEditExportFlow';
import { SelectExecutionDialog } from './SelectExecutionDialog';
import { InlineExportDialog } from './InlineExportDialog';
import { ExportDetailsModal } from './ExportDetailsModal';
// Import presentation utilities from consolidated module
import {
  formatFileSize,
  formatDuration,
  getFormatConfig,
  getExportStatusConfig,
} from './presentation';
// Import download seam for testable download operations
import { defaultDownloadClient, type DownloadClient } from './api/downloadClient';

interface ExportsTabProps {
  onViewExecution: (executionId: string, workflowId: string) => void;
  onNavigateToWorkflow?: (projectId: string, workflowId: string) => void;
  onNavigateToExecutions?: () => void;
  onNavigateToHome?: () => void;
  onCreateWorkflow?: () => void;
  onOpenSettings?: (tab?: string) => void;
  /** Optional download client for testing. Defaults to defaultDownloadClient. */
  downloadClient?: DownloadClient;
}

// Format and status configs are now imported from ./presentation module

export const ExportsTab: React.FC<ExportsTabProps> = ({
  onViewExecution,
  onNavigateToExecutions,
  onNavigateToHome,
  onCreateWorkflow,
  onOpenSettings,
  downloadClient = defaultDownloadClient,
}) => {
  const {
    exports,
    isLoading,
    fetchExports,
    deleteExport,
  } = useExportStore();
  const {
    recentWorkflows,
    recentExecutions,
    runningExecutions,
  } = useDashboardStore();
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [detailsExport, setDetailsExport] = useState<Export | null>(null);

  // Dialog hooks
  const {
    dialogState: confirmDialogState,
    requestConfirmation,
    close: closeConfirm,
  } = useConfirmDialog();

  // New export flow
  const newExportFlow = useNewExportFlow({ onViewExecution });

  // Edit export flow
  const editExportFlow = useEditExportFlow();

  const hasExecutions = recentExecutions.length > 0 || runningExecutions.length > 0;
  const totalRuns = recentExecutions.length + runningExecutions.length;
  const hasWorkflows = recentWorkflows.length > 0;

  useEffect(() => {
    void fetchExports();
  }, [fetchExports]);

  const handleRefresh = useCallback(async () => {
    setIsRefreshing(true);
    await fetchExports();
    setIsRefreshing(false);
  }, [fetchExports]);

  const handleOpenFolder = useCallback(async (export_: Export) => {
    if (!export_.storageUrl) {
      toast.error('Export file not available');
      return;
    }

    const result = await downloadClient.revealFile(export_.id);

    if (result.success) {
      toast.success('Opened in file manager');
    } else {
      toast.error(result.error ?? 'Failed to open folder');
    }
  }, [downloadClient]);

  const handleCopyCaption = useCallback(async (caption: string) => {
    const result = await downloadClient.copyToClipboard(caption);
    if (result.success) {
      toast.success('Caption copied to clipboard');
    } else {
      toast.error(result.error ?? 'Failed to copy caption');
    }
  }, [downloadClient]);

  const handleCopyPath = useCallback(async (path?: string) => {
    if (!path) {
      toast.error('No path available');
      return;
    }
    const result = await downloadClient.copyToClipboard(path);
    if (result.success) {
      toast.success('Path copied');
    } else {
      toast.error(result.error ?? 'Failed to copy path');
    }
  }, [downloadClient]);

  const openDeleteDialog = useCallback(async (export_: Export) => {
    const confirmed = await requestConfirmation({
      title: 'Delete Export',
      message: `Are you sure you want to delete "${export_.name}"? This action cannot be undone.`,
      confirmLabel: 'Delete',
      danger: true,
    });

    if (confirmed) {
      const success = await deleteExport(export_.id);
      if (success) {
        toast.success('Export deleted');
      }
    }
  }, [requestConfirmation, deleteExport]);

  const renderExportCard = (export_: Export) => {
    const formatCfg = getFormatConfig(export_.format);
    const statusCfg = getExportStatusConfig(export_.status);
    const FormatIcon = formatCfg.icon;
    const StatusIcon = statusCfg.icon;

    return (
      <div
        key={export_.id}
        className="group relative flex flex-col bg-[color:var(--color-neutral-gray-800)]/50 border border-[color:var(--color-neutral-gray-700)]/50 hover:border-[color:var(--color-neutral-gray-600)] rounded-lg overflow-hidden transition-all"
      >
        {/* Thumbnail or format icon */}
        <div className={`relative h-32 ${formatCfg.bgColor} flex items-center justify-center`}>
          {export_.thumbnailUrl ? (
            <img
              src={export_.thumbnailUrl}
              alt={export_.name}
              className="w-full h-full object-cover"
            />
          ) : (
            <FormatIcon size={40} className={formatCfg.color} />
          )}

          {/* Status badge */}
          <div className={`absolute top-2 right-2 flex items-center gap-1 px-2 py-1 rounded-full bg-[color:var(--color-neutral-gray-900)]/80 backdrop-blur-sm ${statusCfg.color} text-xs`}>
            <StatusIcon size={12} className={export_.status === 'processing' ? 'animate-spin' : ''} />
            {statusCfg.label}
          </div>

          {/* Hover overlay with actions */}
          <div className="absolute inset-0 bg-[color:var(--color-neutral-gray-900)]/80 opacity-0 group-hover:opacity-100 transition-opacity flex items-center justify-center gap-2">
            {export_.status === 'completed' && export_.storageUrl && (
              <button
                onClick={() => handleOpenFolder(export_)}
                className="p-2 bg-flow-accent text-[color:var(--color-contrast-light)] rounded-lg hover:bg-app-primary transition-colors"
                title="Show in folder"
              >
                <FolderOpen size={18} />
              </button>
            )}
            <button
              onClick={() => setDetailsExport(export_)}
              className="p-2 bg-[color:var(--color-neutral-gray-700)] text-surface rounded-lg hover:bg-[color:var(--color-neutral-gray-600)] transition-colors"
              title="View details"
            >
              <Eye size={18} />
            </button>
            <button
              onClick={() => editExportFlow.openEditDialog(export_)}
              className="p-2 bg-[color:var(--color-neutral-gray-700)] text-surface rounded-lg hover:bg-[color:var(--color-neutral-gray-600)] transition-colors"
              title="Edit"
            >
              <Pencil size={18} />
            </button>
            <button
              onClick={() => openDeleteDialog(export_)}
              className="p-2 bg-[color:var(--color-danger-red-600)] text-[color:var(--color-contrast-light)] rounded-lg hover:bg-[color:var(--color-danger-red-700)] transition-colors"
              title="Delete"
            >
              <Trash2 size={18} />
            </button>
            <button
              onClick={() => handleCopyPath(export_.storageUrl)}
              className="p-2 bg-[color:var(--color-neutral-gray-700)] text-surface rounded-lg hover:bg-[color:var(--color-neutral-gray-600)] transition-colors"
              title="Copy path"
            >
              <Copy size={18} />
            </button>
          </div>
        </div>

        {/* Content */}
        <div className="p-3 flex-1 flex flex-col">
          <h4 className="font-medium text-surface truncate" title={export_.name}>
            {export_.name}
          </h4>

          {export_.workflowName && (
            <p className="text-xs text-[color:var(--color-neutral-gray-500)] truncate mt-0.5">
              {export_.workflowName}
            </p>
          )}

          <div className="flex items-center gap-3 mt-2 text-xs text-[color:var(--color-neutral-gray-400)]">
            <span className={formatCfg.color}>{formatCfg.label}</span>
            {export_.fileSizeBytes && (
              <>
                <span>·</span>
                <span>{formatFileSize(export_.fileSizeBytes)}</span>
              </>
            )}
            {export_.durationMs && (
              <>
                <span>·</span>
                <span>{formatDuration(export_.durationMs)}</span>
              </>
            )}
          </div>

          <p className="text-xs text-[color:var(--color-neutral-gray-500)] mt-1">
            {formatDistanceToNow(export_.createdAt, { addSuffix: true })}
          </p>

          {/* AI Caption section */}
          {export_.aiCaption && (
            <div className="mt-3 p-2 bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg border border-[color:var(--color-neutral-gray-600)]/50">
              <div className="flex items-center gap-1.5 text-xs text-[color:var(--color-accent-purple-400)] mb-1">
                <Sparkles size={12} />
                <span>AI Caption</span>
              </div>
              <p className="text-xs text-[color:var(--color-neutral-gray-300)] line-clamp-2">
                {export_.aiCaption}
              </p>
              <button
                onClick={() => handleCopyCaption(export_.aiCaption ?? '')}
                className="mt-1.5 flex items-center gap-1 text-xs text-[color:var(--color-neutral-gray-400)] hover:text-surface transition-colors"
              >
                <Copy size={10} />
                Copy
              </button>
            </div>
          )}
        </div>
      </div>
    );
  };

  return (
    <div className="space-y-6">
      {/* Summary band */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 bg-gradient-to-r from-[color:var(--color-neutral-gray-900)]/80 via-[color:var(--color-neutral-gray-900)] to-[color:var(--color-accent-purple-900)]/20 border border-[color:var(--color-neutral-gray-800)]/70 rounded-2xl p-4">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-xl bg-[color:var(--color-accent-purple-500)]/20 border border-[color:var(--color-accent-purple-500)]/40 flex items-center justify-center">
            <Film size={18} className="text-[color:var(--color-accent-purple-200)]" />
          </div>
          <div>
            <div className="text-xs text-[color:var(--color-neutral-gray-400)]">Total exports</div>
            <div className="text-lg font-semibold text-surface">{exports.length}</div>
          </div>
        </div>
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-xl bg-[color:var(--color-success-green-500)]/15 border border-[color:var(--color-success-green-500)]/40 flex items-center justify-center">
            <CheckCircle2 size={18} className="text-[color:var(--color-success-green-200)]" />
          </div>
          <div>
            <div className="text-xs text-[color:var(--color-neutral-gray-400)]">Ready to share</div>
            <div className="text-lg font-semibold text-surface">
              {exports.filter(e => e.status === 'completed').length}
            </div>
          </div>
        </div>
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-xl bg-[color:var(--color-primary-blue-500)]/15 border border-[color:var(--color-primary-blue-500)]/40 flex items-center justify-center">
            <HardDrive size={18} className="text-[color:var(--color-primary-blue-200)]" />
          </div>
          <div>
            <div className="text-xs text-[color:var(--color-neutral-gray-400)]">Last export size</div>
            <div className="text-lg font-semibold text-surface">
              {exports[0]?.fileSizeBytes ? formatFileSize(exports[0].fileSizeBytes) : '—'}
            </div>
          </div>
        </div>
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-xl bg-[color:var(--color-warning-amber-500)]/15 border border-[color:var(--color-warning-amber-500)]/40 flex items-center justify-center">
            <Plus size={18} className="text-[color:var(--color-warning-amber-200)]" />
          </div>
          <div>
            <div className="text-xs text-[color:var(--color-neutral-gray-400)]">Need a new export?</div>
            <button
              onClick={newExportFlow.openSelectDialog}
              className="hero-button-secondary w-full justify-center mt-1"
            >
              <Plus size={14} />
              New Export
            </button>
          </div>
        </div>
      </div>

      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div>
          <h2 className="text-lg font-semibold text-surface">Exports Library</h2>
          <p className="text-sm text-[color:var(--color-neutral-gray-400)]">
            Your exported replay videos, GIFs, and packages
          </p>
        </div>
        <button
          onClick={handleRefresh}
          disabled={isRefreshing || isLoading}
          className="flex items-center gap-2 px-3 py-1.5 text-sm text-[color:var(--color-neutral-gray-400)] hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-lg transition-colors disabled:opacity-50"
        >
          <RefreshCw size={14} className={isRefreshing ? 'animate-spin' : ''} />
          Refresh
        </button>
      </div>

      {/* Exports Grid */}
      {isLoading ? (
        <div className="flex items-center justify-center py-12">
          <Loader2 size={24} className="animate-spin text-[color:var(--color-neutral-gray-500)]" />
        </div>
      ) : exports.length === 0 ? (
        <TabEmptyState
          icon={<Film size={22} />}
          title="Share your automations with the world"
          subtitle={
            hasExecutions
              ? `You’ve run ${totalRuns} workflow${totalRuns !== 1 ? 's' : ''}. Export recordings as video, GIF, or data packages.`
              : hasWorkflows
                ? `Run a workflow to generate replay videos and exportable datasets.`
                : 'Create your first workflow, run it, then export ready-to-share artifacts.'
          }
          preview={<ExportsEmptyPreview />}
          variant="polished"
          primaryCta={{
            label: hasExecutions
              ? 'Open executions to export'
              : hasWorkflows
                ? 'Run a workflow'
                : 'Create your first workflow',
            onClick:
              (hasExecutions ? onNavigateToExecutions : hasWorkflows ? onNavigateToHome : onCreateWorkflow) ??
              onCreateWorkflow ??
              (() => {}),
          }}
          secondaryCta={
            !hasExecutions && !hasWorkflows && onOpenSettings
              ? { label: 'Open export settings', onClick: () => onOpenSettings('replay') }
              : hasExecutions && onNavigateToHome
                ? { label: 'Run another workflow', onClick: onNavigateToHome }
                : hasWorkflows && onCreateWorkflow
                  ? { label: 'Create another workflow', onClick: onCreateWorkflow }
                  : undefined
          }
          progressPath={[
            { label: 'Create workflow', completed: hasWorkflows || hasExecutions },
            { label: 'Run & record', active: hasWorkflows && !hasExecutions, completed: hasExecutions },
            { label: 'Export & share', active: hasExecutions },
          ]}
          features={[
            {
              title: 'Video replays',
              description: 'MP4/WebM with full browser context for walkthroughs and demos.',
              icon: <Film size={16} />,
            },
            {
              title: 'GIF highlights',
              description: 'Lightweight loops perfect for tickets and docs.',
              icon: <Image size={16} />,
            },
            {
              title: 'Data packages',
              description: 'JSON/CSV bundles with logs, timings, and captured values.',
              icon: <FileJson size={16} />,
            },
            {
              title: 'Share & sync',
              description: 'Send exports to teams or plug into CI pipelines.',
              icon: <Share2 size={16} />,
            },
          ]}
        />
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-[2fr,1fr] gap-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-4">
            {exports.map((export_) => renderExportCard(export_))}
          </div>
          <div className="space-y-3 bg-[color:var(--color-neutral-gray-800)]/50 border border-[color:var(--color-neutral-gray-700)]/70 rounded-xl p-4">
            <h4 className="text-sm font-semibold text-surface">Popular next steps</h4>
            <p className="text-xs text-[color:var(--color-neutral-gray-400)]">Keep users moving after exporting.</p>
            <div className="space-y-2">
              <button
                onClick={onNavigateToExecutions}
                className="w-full flex items-center justify-between px-3 py-2 text-sm rounded-lg bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-700)] hover:border-flow-accent/60 hover:text-surface transition-colors"
              >
                Schedule export
                <Clock size={14} />
              </button>
              <button
                onClick={onNavigateToHome}
                className="w-full flex items-center justify-between px-3 py-2 text-sm rounded-lg bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-700)] hover:border-flow-accent/60 hover:text-surface transition-colors"
              >
                Send via email/Slack
                <Share2 size={14} />
              </button>
              <button
                onClick={onNavigateToHome}
                className="w-full flex items-center justify-between px-3 py-2 text-sm rounded-lg bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-700)] hover:border-flow-accent/60 hover:text-surface transition-colors"
              >
                Create follow-up workflow
                <Sparkles size={14} />
              </button>
            </div>
            <div className="text-[11px] text-[color:var(--color-neutral-gray-500)]">
              Tip: use exports as inputs to downstream checks or reports.
            </div>
          </div>
        </div>
      )}

      {/* Dialogs */}
      <ConfirmDialog state={confirmDialogState} onClose={closeConfirm} />

      {/* New Export Dialog */}
      <SelectExecutionDialog
        isOpen={newExportFlow.isSelectDialogOpen}
        onClose={newExportFlow.closeSelectDialog}
        executions={newExportFlow.executions}
        isLoading={newExportFlow.isLoadingExecutions}
        filters={newExportFlow.filters}
        onSelectExecution={newExportFlow.handleExecutionSelected}
        getExportCount={newExportFlow.getExportCountForExecution}
      />

      {/* Inline Export Dialog (for workflows without projects) */}
      {newExportFlow.selectedExecution && (
        <InlineExportDialog
          execution={newExportFlow.selectedExecution}
          workflowName={newExportFlow.selectedWorkflowName}
          onClose={newExportFlow.clearSelectedExecution}
        />
      )}

      {/* Loading overlay when fetching execution for inline export */}
      {newExportFlow.isLoadingSelectedExecution && (
        <div className="fixed inset-0 bg-[color:var(--color-contrast-dark)]/50 flex items-center justify-center z-50">
          <div className="bg-[color:var(--color-neutral-gray-800)] rounded-lg p-6 flex items-center gap-3">
            <Loader2 className="animate-spin text-flow-accent" size={24} />
            <span className="text-surface">Loading execution...</span>
          </div>
        </div>
      )}

      {/* Export Details Modal */}
      {detailsExport && (
        <ExportDetailsModal
          export_={detailsExport}
          onClose={() => setDetailsExport(null)}
          onEdit={() => {
            editExportFlow.openEditDialog(detailsExport);
            setDetailsExport(null);
          }}
          onDelete={() => {
            openDeleteDialog(detailsExport);
            setDetailsExport(null);
          }}
          downloadClient={downloadClient}
        />
      )}

      {/* Inline Export Dialog for Edit mode */}
      {editExportFlow.executionForEdit && editExportFlow.exportToEdit && (
        <InlineExportDialog
          execution={editExportFlow.executionForEdit}
          workflowName={editExportFlow.workflowNameForEdit}
          onClose={editExportFlow.clearEditState}
          exportToEdit={editExportFlow.exportToEdit}
          onExportUpdated={() => {
            editExportFlow.clearEditState();
            void fetchExports();
          }}
        />
      )}

      {/* Loading overlay when fetching execution for edit */}
      {editExportFlow.isLoadingExecution && (
        <div className="fixed inset-0 bg-[color:var(--color-contrast-dark)]/50 flex items-center justify-center z-50">
          <div className="bg-[color:var(--color-neutral-gray-800)] rounded-lg p-6 flex items-center gap-3">
            <Loader2 className="animate-spin text-flow-accent" size={24} />
            <span className="text-surface">Loading export...</span>
          </div>
        </div>
      )}
    </div>
  );
};

export default ExportsTab;
