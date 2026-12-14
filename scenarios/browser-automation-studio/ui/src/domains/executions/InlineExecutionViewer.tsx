/**
 * InlineExecutionViewer Component
 *
 * A compact execution viewer for the Project view that reuses components from
 * the Record page. Displays execution with two tabs: Replay and Artifacts.
 */

import { useState, useCallback, useMemo, useEffect } from 'react';
import { Play, FileText } from 'lucide-react';
import { InlineExecutionHeader } from './InlineExecutionHeader';
import { ExecutionPreviewPanel } from '@/domains/recording/timeline/ExecutionPreviewPanel';
import { ArtifactsTab } from '@/domains/recording/sidebar/ArtifactsTab';
import type { DomSnapshotEntry } from '@/domains/recording/sidebar/ArtifactsTab';
import { extractConsoleLogs, extractNetworkEvents } from '@/domains/recording/utils/artifact-extraction';
import type { ArtifactSubType } from '@/domains/recording/sidebar/types';
import { useExecutionStore, type TimelineFrame, type Execution } from './store';
import { useWorkflowStore } from '@stores/workflowStore';
import { useExecutionExport } from './viewer/useExecutionExport';
import { useReplayCustomization } from './viewer/useReplayCustomization';
import { useExportStore } from '@/domains/exports';
import { ExportDialog } from './export/components/ExportDialog';
import { ExportDialogProvider } from './export/context/ExportDialogProvider';
import { buildExportDialogContextValue } from './export/context/ExportDialogContext';
import { useExecutionEvents } from './hooks/useExecutionEvents';
import { useExecutionHeartbeat } from './viewer/useExecutionHeartbeat';
import { selectors } from '@constants/selectors';

type ViewerTab = 'replay' | 'artifacts';

export interface InlineExecutionViewerProps {
  /** Execution ID to display */
  executionId: string;
  /** Workflow ID (for re-run and metadata) */
  workflowId: string;
  /** Project ID (for navigation - kept for future use) */
  projectId: string;
  /** Callback when close is clicked */
  onClose: () => void;
  /** Callback when re-run is requested (optional, if not provided re-run is disabled) */
  onRerun?: () => void;
}

// Default execution for export hook when no execution loaded
const defaultExecution: Execution = {
  id: '',
  workflowId: '',
  status: 'pending',
  screenshots: [],
  logs: [],
  timeline: [],
  progress: 0,
  startedAt: new Date(),
};

// ============================================================================
// Data Extraction Helpers
// ============================================================================

function extractDomSnapshots(timeline: TimelineFrame[]): DomSnapshotEntry[] {
  const snapshots: DomSnapshotEntry[] = [];
  for (const frame of timeline) {
    if (!frame.artifacts) continue;
    for (const artifact of frame.artifacts) {
      if (artifact.type === 'dom_snapshot') {
        snapshots.push({
          id: artifact.id,
          stepIndex: artifact.step_index ?? frame.stepIndex ?? 0,
          stepName: artifact.label ?? frame.stepType ?? 'Step',
          timestamp: new Date(),
        });
      }
    }
  }
  return snapshots;
}

// ============================================================================
// Component
// ============================================================================

export function InlineExecutionViewer({
  executionId,
  workflowId,
  projectId: _projectId, // Kept for future navigation features
  onClose,
  onRerun,
}: InlineExecutionViewerProps) {
  const [activeTab, setActiveTab] = useState<ViewerTab>('replay');
  const [selectedScreenshotIndex, setSelectedScreenshotIndex] = useState<number>(0);
  const [logFilter, setLogFilter] = useState<'all' | 'error' | 'warning' | 'info' | 'success'>('all');
  const [artifactSubType, setArtifactSubType] = useState<ArtifactSubType>('screenshots');
  const [isRerunning, setIsRerunning] = useState(false);
  const [isStopping, setIsStopping] = useState(false);

  // Get execution from store
  const currentExecution = useExecutionStore((s) => s.currentExecution);
  const stopExecution = useExecutionStore((s) => s.stopExecution);
  const autoOpenExport = useExecutionStore((s) => s.autoOpenExport);
  const setAutoOpenExport = useExecutionStore((s) => s.setAutoOpenExport);
  const executionForViewer = currentExecution ?? defaultExecution;
  const { heartbeatDescriptor } = useExecutionHeartbeat(executionForViewer);

  // Subscribe to WebSocket updates for real-time progress
  useExecutionEvents(
    currentExecution ? { id: currentExecution.id, status: currentExecution.status } : undefined
  );

  // Get workflow name
  const workflows = useWorkflowStore((s) => s.workflows);
  const workflowName = useMemo(() => {
    return workflows.find((w) => w.id === workflowId)?.name ?? 'Workflow';
  }, [workflows, workflowId]);

  // Export setup
  const { createExport } = useExportStore();
  const replayCustomization = useReplayCustomization({ executionId });
  const exportController = useExecutionExport({
    execution: executionForViewer,
    replayFrames: currentExecution?.timeline ?? [],
    workflowName,
    replayCustomization,
    createExport: createExport as Parameters<typeof useExecutionExport>[0]['createExport'],
  });

  // Handle re-run
  const handleRerun = useCallback(async () => {
    if (!onRerun) return;
    setIsRerunning(true);
    try {
      await onRerun();
    } finally {
      setIsRerunning(false);
    }
  }, [onRerun]);

  const handleStop = useCallback(async () => {
    if (!currentExecution || isStopping) return;
    setIsStopping(true);
    try {
      await stopExecution(currentExecution.id);
    } finally {
      setIsStopping(false);
    }
  }, [currentExecution, isStopping, stopExecution]);

  // Extract artifacts data
  const timeline = useMemo(() => currentExecution?.timeline ?? [], [currentExecution?.timeline]);
  const consoleLogs = useMemo(() => extractConsoleLogs(timeline), [timeline]);
  const networkEvents = useMemo(() => extractNetworkEvents(timeline), [timeline]);
  const domSnapshots = useMemo(() => extractDomSnapshots(timeline), [timeline]);

  const canExport = (currentExecution?.timeline?.length ?? 0) > 0;

  // Auto-open export dialog when coming from the Exports tab "New Export" flow
  useEffect(() => {
    if (autoOpenExport && canExport && !exportController.isExportDialogOpen) {
      exportController.openExportDialog();
      setAutoOpenExport(false);
    }
  }, [autoOpenExport, canExport, exportController, setAutoOpenExport]);

  return (
    <div data-testid={selectors.executions.viewer.root} className="flex flex-col h-full bg-app-surface dark:bg-[color:var(--color-neutral-gray-900)]">
      {/* Header */}
      <InlineExecutionHeader
        workflowName={workflowName}
        status={currentExecution?.status}
        onRerun={onRerun ? handleRerun : undefined}
        onExport={canExport ? exportController.openExportDialog : undefined}
        onStop={handleStop}
        onClose={onClose}
        canRerun={!!onRerun}
        canExport={canExport}
        isExporting={exportController.isExporting}
        isRerunning={isRerunning}
        isStopping={isStopping}
        heartbeatLabel={heartbeatDescriptor?.label}
      />

      {/* Tab Bar */}
      <div className="flex border-b border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)]">
        <button
          type="button"
          onClick={() => setActiveTab('replay')}
          data-testid={selectors.executions.tabs.replay}
          className={`flex-1 flex items-center justify-center gap-2 px-4 py-2.5 text-sm font-medium transition-colors ${
            activeTab === 'replay'
              ? 'text-app-primary dark:text-[color:var(--color-primary-blue-400)] bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20 border-b-2 border-[color:var(--color-primary-blue-500)]'
              : 'text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-900)] dark:hover:text-[color:var(--color-neutral-gray-200)] hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-800)]'
          }`}
        >
          <Play size={14} />
          Replay
        </button>
        <button
          type="button"
          onClick={() => setActiveTab('artifacts')}
          data-testid={selectors.executions.tabs.artifacts}
          className={`flex-1 flex items-center justify-center gap-2 px-4 py-2.5 text-sm font-medium transition-colors ${
            activeTab === 'artifacts'
              ? 'text-app-primary dark:text-[color:var(--color-primary-blue-400)] bg-[color:var(--color-primary-blue-50)] dark:bg-[color:var(--color-primary-blue-900)]/20 border-b-2 border-[color:var(--color-primary-blue-500)]'
              : 'text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] hover:text-[color:var(--color-neutral-gray-900)] dark:hover:text-[color:var(--color-neutral-gray-200)] hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-800)]'
          }`}
        >
          <FileText size={14} />
          Artifacts
        </button>
      </div>

      {/* Content */}
      <div className="flex-1 overflow-hidden">
        {activeTab === 'replay' ? (
          <ExecutionPreviewPanel
            executionId={executionId}
            onExport={canExport ? exportController.openExportDialog : undefined}
            onRerun={onRerun ? handleRerun : undefined}
            canExport={canExport}
            canRerun={!!onRerun}
            isExporting={exportController.isExporting}
          />
        ) : (
          <ArtifactsTab
            screenshots={currentExecution?.screenshots ?? []}
            selectedScreenshotIndex={selectedScreenshotIndex}
            onSelectScreenshot={setSelectedScreenshotIndex}
            executionLogs={currentExecution?.logs ?? []}
            logFilter={logFilter}
            onLogFilterChange={setLogFilter}
            consoleLogs={consoleLogs}
            networkEvents={networkEvents}
            domSnapshots={domSnapshots}
            executionStatus={currentExecution?.status}
            activeSubType={artifactSubType}
            onSubTypeChange={setArtifactSubType}
            className="h-full"
          />
        )}
      </div>

      {/* Export Dialog */}
      <ExportDialogProvider
        value={buildExportDialogContextValue({
          dialogTitleId: 'inline-execution-export-dialog-title',
          dialogDescriptionId: 'inline-execution-export-dialog-description',
          onClose: exportController.closeExportDialog,
          onConfirm: exportController.confirmExport,
          ...exportController.exportDialogProps,
        })}
      >
        <ExportDialog isOpen={exportController.isExportDialogOpen} />
      </ExportDialogProvider>
    </div>
  );
}
