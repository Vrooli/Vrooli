import { lazy, Suspense, useEffect, useCallback } from "react";
import { Plus, WifiOff } from "lucide-react";
import { logger } from "@utils/logger";
import { getConfig } from "@/config";
import toast from "react-hot-toast";
import { selectors } from "@constants/selectors";
import type { Project } from "./store";
import { useProjectStore } from "./store";
import type { WorkflowWithStats } from "./hooks/useProjectDetailStore";
import { useDeleteProjectDialog } from "@hooks/useDeleteProjectDialog";
import { DeleteProjectDialog } from "@shared/ui/DeleteProjectDialog";
import ProjectModal from "./ProjectModal";

// New decomposed components
import { ProjectDetailHeader } from "./ProjectDetailHeader";
import { ProjectDetailTabs } from "./ProjectDetailTabs";
import { WorkflowCardGrid } from "./WorkflowCardGrid";
import { ProjectFileTree } from "./ProjectFileTree";
import { useProjectDetailStore } from "./hooks/useProjectDetailStore";
import {
  ExperienceSurface,
  type ExperienceSurfaceState,
} from "@vrooli/react-component-library/ExperienceSurface/1";

const ExecutionPanel = lazy(async () => {
  const module = await import("./ExecutionPanel");
  return { default: module.ExecutionPanel };
});

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null;

const pickString = (record: Record<string, unknown>, key: string): string | undefined => {
  const value = record[key];
  return typeof value === "string" ? value : undefined;
};

interface ProjectDetailProps {
  project: Project;
  onBack: () => void;
  onWorkflowSelect: (workflow: WorkflowWithStats) => Promise<void>;
  onCreateWorkflow: () => void;
  onCreateWorkflowDirect?: () => void;
  onStartRecording?: () => void;
  onImportWorkflow?: () => void;
  /** Initial preview workflow ID from URL */
  initialPreviewWorkflowId?: string;
  /** Callback when preview changes (for URL sync) */
  onPreviewChange?: (workflowId: string | null) => void;
}

/**
 * ProjectDetail - Orchestrator component for project detail view
 *
 * This component manages the overall layout and coordination between
 * sub-components. State is managed via the useProjectDetailStore Zustand store.
 */
function ProjectDetail({
  project,
  onBack,
  onWorkflowSelect,
  onCreateWorkflow,
  onCreateWorkflowDirect,
  onStartRecording,
  onImportWorkflow,
  initialPreviewWorkflowId,
  onPreviewChange,
}: ProjectDetailProps) {
  // Store state
  const activeTab = useProjectDetailStore((s) => s.activeTab);
  const viewMode = useProjectDetailStore((s) => s.viewMode);
  const workflows = useProjectDetailStore((s) => s.workflows);
  const error = useProjectDetailStore((s) => s.error);
  const isLoading = useProjectDetailStore((s) => s.isLoading);

  // Declared lifecycle for the project-workflows region
  // (experience/pages/project-detail.json). A caller that clicked into a project
  // waits on this rather than on the Workflows tab button, which renders with the
  // tab strip and so says nothing about whether the workflow list arrived.
  const projectWorkflowsState: ExperienceSurfaceState = error
    ? "error"
    : isLoading
      ? "loading"
      : workflows.length === 0
        ? "empty"
        : "ready";
  const showEditProjectModal = useProjectDetailStore((s) => s.showEditProjectModal);
  const previewWorkflowId = useProjectDetailStore((s) => s.previewWorkflowId);

  // Store actions
  const initializeForProject = useProjectDetailStore((s) => s.initializeForProject);
  const reset = useProjectDetailStore((s) => s.reset);
  const fetchWorkflows = useProjectDetailStore((s) => s.fetchWorkflows);
  const fetchProjectEntries = useProjectDetailStore((s) => s.fetchProjectEntries);
  const setError = useProjectDetailStore((s) => s.setError);
  const setShowEditProjectModal = useProjectDetailStore((s) => s.setShowEditProjectModal);
  const setIsDeletingProject = useProjectDetailStore((s) => s.setIsDeletingProject);
  const setIsImportingRecording = useProjectDetailStore((s) => s.setIsImportingRecording);
  const setPreviewWorkflowId = useProjectDetailStore((s) => s.setPreviewWorkflowId);

  // Project store
  const { deleteProject } = useProjectStore();

  // Dialog hook for delete project confirmation
  const {
    dialogState: deleteDialogState,
    requestConfirmation: requestDeleteConfirm,
    setDeleteFiles,
    close: closeDeleteDialog,
  } = useDeleteProjectDialog();

  // Initialize store when project changes
  useEffect(() => {
    initializeForProject(project.id);
    fetchWorkflows(project.id);
    fetchProjectEntries(project.id);

    return () => {
      reset();
    };
  }, [project.id, initializeForProject, fetchWorkflows, fetchProjectEntries, reset]);

  // Initialize preview from URL param on mount
  useEffect(() => {
    if (initialPreviewWorkflowId) {
      setPreviewWorkflowId(initialPreviewWorkflowId);
    }
  }, [initialPreviewWorkflowId, setPreviewWorkflowId]);

  // Sync preview changes to URL
  useEffect(() => {
    if (onPreviewChange) {
      onPreviewChange(previewWorkflowId);
    }
  }, [previewWorkflowId, onPreviewChange]);

  // Handle delete project
  const handleDeleteProject = useCallback(async () => {
    const result = await requestDeleteConfirm({
      projectName: project.name,
    });
    if (!result.confirmed) return;

    setIsDeletingProject(true);
    try {
      await deleteProject(project.id, result.deleteFiles);
      const message = result.deleteFiles
        ? "Project and files deleted successfully"
        : "Project removed successfully";
      toast.success(message);
      onBack();
    } catch (error) {
      logger.error(
        "Failed to delete project",
        {
          component: "ProjectDetail",
          action: "handleDeleteProject",
          projectId: project.id,
          deleteFiles: result.deleteFiles,
        },
        error,
      );
      toast.error("Failed to delete project");
    } finally {
      setIsDeletingProject(false);
    }
  }, [project.id, project.name, deleteProject, onBack, requestDeleteConfirm, setIsDeletingProject]);

  // Handle recording import
  const handleImportRecording = useCallback(
    async (file: File) => {
      setIsImportingRecording(true);

      try {
        const config = await getConfig();
        const formData = new FormData();
        formData.append("file", file);
        formData.append("project_id", project.id);
        if (project.name) {
          formData.append("project_name", project.name);
        }

        // RESTReason: multipart_upload — recording archive (.zip) ingestion;
        // bytes path stays REST, see docs/internal/REST_EXCEPTIONS.md.
        const response = await fetch(`${config.API_URL}/recordings/import`, {
          method: "POST",
          body: formData,
        });

        if (!response.ok) {
          const text = await response.text();
          try {
            const payload: unknown = JSON.parse(text);
            const message = isRecord(payload)
              ? pickString(payload, "message")
                ?? pickString(payload, "error")
                ?? "Failed to import recording"
              : "Failed to import recording";
            throw new Error(message);
          } catch {
            throw new Error(text || "Failed to import recording");
          }
        }

        const payload: unknown = await response.json();
        const executionId = isRecord(payload)
          ? pickString(payload, "execution_id") ?? pickString(payload, "executionId")
          : undefined;
        toast.success(
          `Recording imported${executionId ? ` (execution ${executionId})` : ""}.`,
        );
      } catch (error) {
        const message =
          error instanceof Error ? error.message : "Failed to import recording";
        toast.error(message);
      } finally {
        setIsImportingRecording(false);
      }
    },
    [project.id, project.name, setIsImportingRecording],
  );

  // Status bar for API connection issues
  const StatusBar = () => {
    if (!error) return null;

    return (
      <div className="bg-[color:var(--color-danger-red-900)]/20 border-l-4 border-[color:var(--color-danger-red-500)] p-4 mx-6 mb-4 rounded-r-lg">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-3">
            <WifiOff size={20} className="text-[color:var(--color-danger-red-400)]" />
            <div>
              <div className="text-[color:var(--color-danger-red-400)] font-medium">API Connection Failed</div>
              <div className="text-[color:var(--color-danger-red-300)]/80 text-sm">{error}</div>
            </div>
          </div>
          <button
            onClick={() => {
              setError(null);
              fetchWorkflows(project.id);
            }}
            className="px-3 py-1 bg-[color:var(--color-danger-red-500)] text-[color:var(--color-contrast-light)] text-sm rounded-lg hover:bg-[color:var(--color-danger-red-600)] transition-colors"
          >
            Retry
          </button>
        </div>
      </div>
    );
  };

  return (
    <>
      <div className="flex-1 flex flex-col h-full overflow-hidden min-h-0">
        {/* Header with breadcrumbs, project info, and actions */}
        <ProjectDetailHeader
          project={project}
          onBack={onBack}
          onCreateWorkflow={onCreateWorkflow}
          onStartRecording={onStartRecording}
          onDeleteProject={handleDeleteProject}
          onImportRecording={handleImportRecording}
          onWorkflowSelect={onWorkflowSelect}
        />

        {/* Tab navigation and search */}
        <div className="px-6 pb-4 border-b border-[color:var(--color-neutral-gray-800)]">
          <ProjectDetailTabs workflowCount={workflows.length} />
        </div>

        {/* Status Bar for API errors */}
        <StatusBar />

        {/* Content Area */}
        <div className={`flex-1 overflow-hidden min-h-0 ${activeTab === "executions" ? "relative" : ""}`}>
          {activeTab === "executions" ? (
            <Suspense fallback={null}>
              <ExecutionPanel />
            </Suspense>
          ) : (
            <ExperienceSurface
              surfaceId="project-workflows"
              state={projectWorkflowsState}
              data-testid="project-workflows-surface"
              aria-label="Workflows"
              statusMessage={
                projectWorkflowsState === "loading"
                  ? "Loading workflows"
                  : projectWorkflowsState === "error"
                    ? `Workflows could not be loaded: ${error}`
                    : undefined
              }
            >
              {viewMode === "tree" ? (
                <ProjectFileTree
                  project={project}
                  onWorkflowSelect={onWorkflowSelect}
                  onCreateWorkflow={onCreateWorkflow}
                  onCreateWorkflowDirect={onCreateWorkflowDirect}
                  onStartRecording={onStartRecording}
                  onImportWorkflow={onImportWorkflow}
                />
              ) : (
                <WorkflowCardGrid
                  projectId={project.id}
                  onWorkflowSelect={onWorkflowSelect}
                  onCreateWorkflow={onCreateWorkflow}
                  onCreateWorkflowDirect={onCreateWorkflowDirect}
                  onStartRecording={onStartRecording}
                  onImportWorkflow={onImportWorkflow}
                />
              )}
            </ExperienceSurface>
          )}
        </div>
      </div>

      {/* Floating Action Button (FAB) - Mobile only */}
      <button
        data-testid={selectors.workflows.newButtonFab}
        onClick={onCreateWorkflow}
        className="md:hidden fixed bottom-6 right-6 z-40 w-14 h-14 bg-flow-accent text-[color:var(--color-contrast-light)] rounded-full shadow-lg hover:bg-app-primary transition-all hover:shadow-xl flex items-center justify-center"
        aria-label="New Workflow"
      >
        <Plus size={24} />
      </button>

      {/* Edit Project Modal */}
      {showEditProjectModal && (
        <ProjectModal
          onClose={() => setShowEditProjectModal(false)}
          project={project}
          onSuccess={() => toast.success("Project updated successfully")}
        />
      )}

      {/* Delete Project Confirmation Dialog */}
      <DeleteProjectDialog
        state={deleteDialogState}
        onDeleteFilesChange={setDeleteFiles}
        onClose={closeDeleteDialog}
      />
    </>
  );
}

export default ProjectDetail;
