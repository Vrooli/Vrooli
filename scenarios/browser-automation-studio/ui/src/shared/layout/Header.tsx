import {
  Play,
  Save,
  Bug,
  Edit2,
  Check,
  X,
  Info,
  History,
  Loader2,
  AlertTriangle,
  CheckCircle2,
  Clock,
  HelpCircle,
} from "lucide-react";
import { useState, useRef, useEffect } from "react";
import { formatDistanceToNow } from "date-fns";
import { useWorkflowStore, type Workflow } from "@stores/workflowStore";
import { useProjectStore, type Project } from "@/domains/projects/store";
import { AIEditModal } from "@/domains/ai";
import toast from "react-hot-toast";
import { usePopoverPosition } from "@hooks/usePopoverPosition";
import ResponsiveDialog from "./ResponsiveDialog";
import { selectors } from "@constants/selectors";
import { SubscriptionBadge } from "@shared/components";
import { useEntitlementStore, useIsEntitlementsEnabled } from "@stores/entitlementStore";
import Breadcrumbs from "./Breadcrumbs";
import { useConfirmDialog } from "@hooks/useConfirmDialog";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";

type HeaderWorkflow = Pick<
  Workflow,
  | "id"
  | "name"
  | "description"
  | "folderPath"
  | "createdAt"
  | "updatedAt"
  | "projectId"
> & {
  version?: Workflow["version"];
  lastChangeDescription?: Workflow["lastChangeDescription"];
  nodes?: Workflow["nodes"];
  edges?: Workflow["edges"];
};

interface HeaderProps {
  onNewWorkflow: () => void;
  onBackToDashboard?: () => void;
  onBackToProject?: () => void;
  currentProject?: Project | null;
  currentWorkflow?: HeaderWorkflow | null;
  showBackToProject?: boolean;
  onExecuteWorkflow?: () => void;
  onOpenHelp?: () => void;
  onOpenSettings?: () => void;
}

function Header({
  onNewWorkflow: _onNewWorkflow,
  onBackToDashboard,
  onBackToProject,
  currentProject,
  currentWorkflow: selectedWorkflow,
  showBackToProject,
  onExecuteWorkflow,
  onOpenHelp,
  onOpenSettings,
}: HeaderProps) {
  const currentWorkflow = useWorkflowStore((state) => state.currentWorkflow);
  const entitlement = useEntitlementStore((state) => state.status);
  const entitlementsEnabled = useIsEntitlementsEnabled();
  const saveWorkflow = useWorkflowStore((state) => state.saveWorkflow);
  const updateWorkflow = useWorkflowStore((state) => state.updateWorkflow);
  const loadWorkflow = useWorkflowStore((state) => state.loadWorkflow);
  const isDirty = useWorkflowStore((state) => state.isDirty);
  const isSaving = useWorkflowStore((state) => state.isSaving);
  const lastSavedAt = useWorkflowStore((state) => state.lastSavedAt);
  const lastSaveError = useWorkflowStore((state) => state.lastSaveError);
  const hasVersionConflict = useWorkflowStore(
    (state) => state.hasVersionConflict,
  );
  const conflictWorkflow = useWorkflowStore((state) => state.conflictWorkflow);
  const conflictMetadata = useWorkflowStore((state) => state.conflictMetadata);
  const refreshConflictWorkflow = useWorkflowStore(
    (state) => state.refreshConflictWorkflow,
  );
  const resolveConflictWithReload = useWorkflowStore(
    (state) => state.resolveConflictWithReload,
  );
  const forceSaveWorkflow = useWorkflowStore(
    (state) => state.forceSaveWorkflow,
  );
  const acknowledgeSaveError = useWorkflowStore(
    (state) => state.acknowledgeSaveError,
  );
  const loadWorkflowVersions = useWorkflowStore(
    (state) => state.loadWorkflowVersions,
  );
  const versionHistory = useWorkflowStore((state) => state.versionHistory);
  const isVersionHistoryLoading = useWorkflowStore(
    (state) => state.isVersionHistoryLoading,
  );
  const versionHistoryError = useWorkflowStore(
    (state) => state.versionHistoryError,
  );
  const restoreWorkflowVersion = useWorkflowStore(
    (state) => state.restoreWorkflowVersion,
  );
  const restoringVersion = useWorkflowStore((state) => state.restoringVersion);
  const { isConnected, error } = useProjectStore();
  const [showAIEditModal, setShowAIEditModal] = useState(false);
  const [isEditingTitle, setIsEditingTitle] = useState(false);
  const [editTitle, setEditTitle] = useState("");
  const titleInputRef = useRef<HTMLInputElement>(null);
  const infoButtonRef = useRef<HTMLButtonElement | null>(null);
  const infoPopoverRef = useRef<HTMLDivElement | null>(null);
  const [showWorkflowInfo, setShowWorkflowInfo] = useState(false);
  const [showVersionHistory, setShowVersionHistory] = useState(false);
  const [showSaveErrorDetails, setShowSaveErrorDetails] = useState(false);
  const { dialogState, requestConfirmation, close } = useConfirmDialog();

  const { floatingStyles: workflowInfoStyles } = usePopoverPosition(
    infoButtonRef,
    infoPopoverRef,
    {
      isOpen: showWorkflowInfo,
      placementPriority: ["bottom-end", "bottom-start", "top-end", "top-start"],
    },
  );

  const currentWorkflowId = currentWorkflow?.id;

  useEffect(() => {
    if (hasVersionConflict && !conflictMetadata && currentWorkflowId) {
      refreshConflictWorkflow().catch(() => {});
    }
  }, [
    hasVersionConflict,
    conflictMetadata,
    currentWorkflowId,
    refreshConflictWorkflow,
  ]);

  useEffect(() => {
    if (!lastSaveError && showSaveErrorDetails) {
      setShowSaveErrorDetails(false);
    }
  }, [lastSaveError, showSaveErrorDetails]);

  // Use the workflow from props if provided, otherwise use the one from store
  const displayWorkflow = selectedWorkflow || currentWorkflow;

  const formatDetailDate = (value?: Date | string) => {
    if (!value) {
      return "Not available";
    }
    const date = value instanceof Date ? value : new Date(value);
    if (Number.isNaN(date.getTime())) {
      return "Not available";
    }
    return date.toLocaleString();
  };

  const workflowDescription = displayWorkflow?.description?.trim();

  const openVersionHistory = async () => {
    if (!currentWorkflow) {
      toast.error("No workflow loaded");
      return;
    }
    setShowVersionHistory(true);
    try {
      await loadWorkflowVersions(currentWorkflow.id);
    } catch (_error) {
      toast.error("Failed to load version history");
    }
  };

  const handleHistoryButtonClick = async () => {
    if (!currentWorkflow) {
      toast.error("No workflow loaded");
      return;
    }

    if (isDirty) {
      try {
        await saveWorkflow({
          source: "manual",
          changeDescription: "Manual save before viewing history",
        });
        toast.success("Workflow saved successfully");
      } catch (_error) {
        toast.error("Failed to save workflow");
        return;
      }
    }

    await openVersionHistory();
  };

  const openHistoryFromIndicator = () => {
    void handleHistoryButtonClick();
  };

  const handleAutosaveIndicatorClick = (
    event: React.MouseEvent<HTMLDivElement>,
  ) => {
    event.stopPropagation();
    openHistoryFromIndicator();
  };

  const handleAutosaveIndicatorKeyDown = (
    event: React.KeyboardEvent<HTMLDivElement>,
  ) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      event.stopPropagation();
      openHistoryFromIndicator();
    }
  };

  const handleRestoreVersion = async (versionNumber: number) => {
    if (!currentWorkflow) {
      toast.error("No workflow loaded");
      return;
    }
    const confirmed = await requestConfirmation({ title: 'Restore this version?', message: `Restore workflow to version ${versionNumber}? This will create a new revision.`, confirmLabel: 'Restore', danger: true });
    if (!confirmed) {
      return;
    }
    try {
      await restoreWorkflowVersion(
        currentWorkflow.id,
        versionNumber,
        `Restored from version ${versionNumber}`,
      );
      toast.success(`Workflow restored to version ${versionNumber}`);
    } catch (_error) {
      toast.error("Failed to restore workflow version");
    }
  };

  const handleReloadWorkflow = async () => {
    if (!currentWorkflow) {
      return;
    }
    try {
      if (hasVersionConflict) {
        await resolveConflictWithReload();
      } else {
        await loadWorkflow(currentWorkflow.id);
      }
      toast.success("Workflow reloaded");
    } catch (_error) {
      toast.error("Failed to reload workflow");
    }
  };

  const handleForceSave = async () => {
    if (!currentWorkflow) {
      return;
    }
    try {
      await forceSaveWorkflow({
        changeDescription: "Force save after conflict",
        source: "manual-force-save",
      });
      toast.success("Local changes saved");
    } catch (_error) {
      toast.error("Failed to force save workflow");
    }
  };

  const handleRetrySave = async () => {
    if (!currentWorkflow) {
      toast.error("No workflow to save");
      return;
    }
    try {
      await saveWorkflow({
        source: "manual-retry",
        changeDescription: "Retry after failed autosave",
      });
      acknowledgeSaveError();
      toast.success("Workflow saved");
    } catch (_error) {
      toast.error("Retry failed");
    }
  };

  const handleRefreshConflict = async () => {
    try {
      await refreshConflictWorkflow();
      toast.success("Conflict snapshot refreshed");
    } catch (_error) {
      toast.error("Failed to refresh conflict snapshot");
    }
  };

  const lastSavedLabel = lastSavedAt
    ? formatDistanceToNow(lastSavedAt, { addSuffix: true })
    : null;
  const baseIndicatorClass =
    "flex flex-wrap items-center gap-2 rounded-lg border px-3 py-1.5 text-xs shadow-sm backdrop-blur-sm";
  const historyButtonDisabled =
    !currentWorkflow || isSaving || restoringVersion !== null;
  const remoteVersionLabel = conflictMetadata
    ? `v${conflictMetadata.remoteVersion}`
    : "server version";
  const remoteSavedLabel = conflictMetadata
    ? formatDistanceToNow(conflictMetadata.remoteUpdatedAt, { addSuffix: true })
    : null;
  const remoteSourceLabel =
    conflictMetadata?.changeSource ?? conflictWorkflow?.lastChangeSource ?? "";

  let saveStatusNode: React.ReactNode;
  if (!currentWorkflow) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-neutral-gray-800)] bg-[color:var(--color-neutral-gray-900)]/70 text-[color:var(--color-neutral-gray-400)]`}
      >
        <Info size={14} className="text-[color:var(--color-neutral-gray-400)]" />
        <span>No workflow loaded</span>
      </div>
    );
  } else if (restoringVersion !== null) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-primary-blue-500)]/40 bg-[color:var(--color-primary-blue-500)]/10 text-[color:var(--color-primary-blue-100)]`}
      >
        <Loader2 size={14} className="animate-spin" />
        <span>Restoring version {restoringVersion}…</span>
      </div>
    );
  } else if (hasVersionConflict) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-warning-amber-500)]/50 bg-[color:var(--color-warning-amber-500)]/10 text-[color:var(--color-warning-amber-100)]`}
      >
        <AlertTriangle size={14} className="text-[color:var(--color-warning-amber-200)]" />
        <span className="font-medium">
          Version conflict with {remoteVersionLabel}
          {remoteSavedLabel ? ` · saved ${remoteSavedLabel}` : ""}
          {remoteSourceLabel ? ` · ${remoteSourceLabel}` : ""}
        </span>
        <div className="flex flex-wrap items-center gap-1 sm:gap-2">
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation();
              if (historyButtonDisabled) {
                return;
              }
              void openVersionHistory();
            }}
            disabled={historyButtonDisabled}
            className="rounded border border-[color:var(--color-warning-amber-400)]/40 bg-[color:var(--color-warning-amber-500)]/10 px-2 py-1 text-[color:var(--color-warning-amber-100)] transition-colors hover:bg-[color:var(--color-warning-amber-500)]/20 disabled:cursor-not-allowed disabled:opacity-60"
            data-testid={selectors.header.buttons.versionConflictDetails}
          >
            Details
          </button>
        </div>
      </div>
    );
  } else if (lastSaveError) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-danger-rose-500)]/60 bg-[color:var(--color-danger-rose-500)]/10 text-[color:var(--color-danger-rose-100)]`}
      >
        <AlertTriangle size={14} className="text-[color:var(--color-danger-rose-200)]" />
        <span className="font-medium">Failed to save</span>
        <div className="flex items-center gap-1 sm:gap-2">
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation();
              setShowSaveErrorDetails(true);
            }}
            className="inline-flex h-7 w-7 items-center justify-center rounded-full border border-[color:var(--color-danger-rose-400)]/40 bg-[color:var(--color-danger-rose-500)]/20 text-[color:var(--color-danger-rose-50)] transition-colors hover:bg-[color:var(--color-danger-rose-500)]/30 focus:outline-none focus:ring-2 focus:ring-[color:var(--color-danger-rose-300)]/60 focus:ring-offset-2 focus:ring-offset-gray-900"
            title="View autosave error details"
            aria-label="View autosave error details"
            data-testid={selectors.header.buttons.saveErrorDetails}
          >
            <Info size={14} />
          </button>
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation();
              handleRetrySave();
            }}
            disabled={isSaving}
            className="rounded border border-[color:var(--color-danger-rose-400)]/40 bg-[color:var(--color-danger-rose-500)]/20 px-2 py-1 text-xs font-medium text-[color:var(--color-danger-rose-50)] transition-colors hover:bg-[color:var(--color-danger-rose-500)]/30 focus:outline-none focus:ring-2 focus:ring-[color:var(--color-danger-rose-300)]/60 focus:ring-offset-2 focus:ring-offset-gray-900 disabled:cursor-not-allowed disabled:opacity-60"
            data-testid={selectors.header.buttons.saveRetry}
          >
            Retry
          </button>
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation();
              acknowledgeSaveError();
            }}
            className="inline-flex h-7 w-7 items-center justify-center rounded-full border border-[color:var(--color-danger-rose-400)]/40 bg-[color:var(--color-danger-rose-500)]/20 text-[color:var(--color-danger-rose-50)] transition-colors hover:bg-[color:var(--color-danger-rose-500)]/30 focus:outline-none focus:ring-2 focus:ring-[color:var(--color-danger-rose-300)]/60 focus:ring-offset-2 focus:ring-offset-gray-900"
            title="Dismiss autosave error"
            aria-label="Dismiss autosave error"
            data-testid={selectors.header.buttons.saveErrorDismiss}
          >
            <X size={14} />
          </button>
        </div>
      </div>
    );
  } else if (isSaving) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-primary-blue-500)]/40 bg-[color:var(--color-primary-blue-500)]/10 text-[color:var(--color-primary-blue-100)]`}
      >
        <Loader2 size={14} className="animate-spin" />
        <span>Saving…</span>
      </div>
    );
  } else if (isDirty) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-warning-yellow-500)]/50 bg-[color:var(--color-warning-yellow-500)]/10 text-[color:var(--color-warning-yellow-100)]`}
      >
        <span className="font-medium">Unsaved changes</span>
        <button
          type="button"
          onClick={(event) => {
            event.stopPropagation();
            void handleHistoryButtonClick();
          }}
          disabled={historyButtonDisabled}
          className="inline-flex h-7 w-7 items-center justify-center rounded-full border border-[color:var(--color-warning-yellow-400)]/60 bg-[color:var(--color-warning-yellow-500)]/20 text-[color:var(--color-warning-yellow-50)] transition-colors hover:bg-[color:var(--color-warning-yellow-500)]/30 focus:outline-none focus:ring-2 focus:ring-[color:var(--color-warning-yellow-300)]/60 focus:ring-offset-2 focus:ring-offset-gray-900 disabled:cursor-not-allowed disabled:opacity-50"
          title="Save now and open history"
          aria-label="Save now and open history"
        >
          <Save size={14} />
        </button>
      </div>
    );
  } else if (lastSavedLabel) {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-success-emerald-500)]/40 bg-[color:var(--color-success-emerald-500)]/10 text-[color:var(--color-success-emerald-100)]`}
      >
        <CheckCircle2 size={14} className="text-[color:var(--color-success-emerald-200)]" />
        <span>Saved {lastSavedLabel}</span>
        <button
          type="button"
          data-testid={selectors.header.buttons.versionHistory}
          onClick={(event) => {
            event.stopPropagation();
            void handleHistoryButtonClick();
          }}
          disabled={historyButtonDisabled}
          className="inline-flex h-7 w-7 items-center justify-center rounded-full border border-[color:var(--color-success-emerald-400)]/60 bg-[color:var(--color-success-emerald-500)]/20 text-[color:var(--color-success-emerald-50)] transition-colors hover:bg-[color:var(--color-success-emerald-500)]/30 focus:outline-none focus:ring-2 focus:ring-[color:var(--color-success-emerald-300)]/60 focus:ring-offset-2 focus:ring-offset-gray-900 disabled:cursor-not-allowed disabled:opacity-50"
          title="Open version history"
          aria-label="Open version history"
        >
          <History size={14} />
        </button>
      </div>
    );
  } else {
    saveStatusNode = (
      <div
        className={`${baseIndicatorClass} border-[color:var(--color-neutral-gray-700)] bg-[color:var(--color-neutral-gray-900)]/80 text-[color:var(--color-neutral-gray-300)]`}
      >
        <Clock size={14} className="text-[color:var(--color-neutral-gray-400)]" />
        <span>Not saved yet</span>
        <button
          type="button"
          data-testid={selectors.header.buttons.versionHistory}
          onClick={(event) => {
            event.stopPropagation();
            void handleHistoryButtonClick();
          }}
          disabled={historyButtonDisabled}
          className="inline-flex h-7 w-7 items-center justify-center rounded-full border border-[color:var(--color-neutral-gray-600)] bg-[color:var(--color-neutral-gray-800)]/80 text-[color:var(--color-neutral-gray-200)] transition-colors hover:bg-[color:var(--color-neutral-gray-700)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-400)]/60 focus:ring-offset-2 focus:ring-offset-gray-900 disabled:cursor-not-allowed disabled:opacity-50"
          title="Open version history"
          aria-label="Open version history"
        >
          <History size={14} />
        </button>
      </div>
    );
  }

  const autosaveIndicator = (
    <div
      role="button"
      tabIndex={0}
      aria-label="Open version history"
      onClick={handleAutosaveIndicatorClick}
      onKeyDown={handleAutosaveIndicatorKeyDown}
      className="inline-flex rounded-lg focus:outline-none focus-visible:ring-2 focus-visible:ring-flow-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-gray-900 cursor-pointer"
      data-testid={selectors.header.saveStatus.indicator}
    >
      {saveStatusNode}
    </div>
  );


  const handleDebug = () => {
    if (!currentWorkflow) {
      toast.error("No workflow loaded to edit");
      return;
    }
    setShowAIEditModal(true);
  };

  const handleStartEditTitle = () => {
    if (!displayWorkflow) return;
    setEditTitle(displayWorkflow.name);
    setIsEditingTitle(true);
  };

  const handleSaveTitle = async () => {
    if (!displayWorkflow || !editTitle.trim()) {
      setIsEditingTitle(false);
      return;
    }

    try {
      await updateWorkflow({ ...displayWorkflow, name: editTitle.trim() });
      setIsEditingTitle(false);
      toast.success("Workflow title updated");
    } catch (_error) {
      toast.error("Failed to update workflow title");
    }
  };

  const handleCancelEditTitle = () => {
    setIsEditingTitle(false);
    setEditTitle("");
  };

  const handleTitleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") {
      handleSaveTitle();
    } else if (e.key === "Escape") {
      handleCancelEditTitle();
    }
  };

  // Focus input when editing starts
  useEffect(() => {
    if (isEditingTitle && titleInputRef.current) {
      titleInputRef.current.focus();
      titleInputRef.current.select();
    }
  }, [isEditingTitle]);

  useEffect(() => {
    if (!showWorkflowInfo) {
      return;
    }

    const handleClickOutside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        infoPopoverRef.current &&
        !infoPopoverRef.current.contains(target) &&
        infoButtonRef.current &&
        !infoButtonRef.current.contains(target)
      ) {
        setShowWorkflowInfo(false);
      }
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setShowWorkflowInfo(false);
      }
    };

    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);

    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [showWorkflowInfo]);

  useEffect(() => {
    setShowWorkflowInfo(false);
  }, [displayWorkflow?.id, currentProject?.id]);

  useEffect(() => {
    if (!currentWorkflowId) {
      setShowVersionHistory(false);
    }
  }, [currentWorkflowId]);

  return (
    <>
      <ConfirmDialog state={dialogState} onClose={close} />
      <header
        className="bg-flow-node border-b border-[color:var(--color-neutral-gray-800)] px-4 py-3"
        data-testid={selectors.header.root}
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-4">
            <div className="flex items-center gap-2">
              {/* Breadcrumbs navigation with integrated workflow title */}
              {(onBackToDashboard || currentProject || displayWorkflow) && (
                <Breadcrumbs
                  items={[
                    ...(onBackToDashboard
                      ? [{ label: "Dashboard", onClick: onBackToDashboard }]
                      : []),
                    ...(currentProject && (showBackToProject || displayWorkflow)
                      ? [{
                          label: currentProject.name,
                          onClick: onBackToProject,
                          current: !displayWorkflow,
                          testId: selectors.header.buttons.backToProject,
                        }]
                      : []),
                    ...(displayWorkflow
                      ? [{
                          label: displayWorkflow.name,
                          current: true,
                        }]
                      : []),
                  ].filter(Boolean)}
                  className="mr-2"
                  showHomeIcon={true}
                />
              )}

              {/* Editable workflow title (shown inline when workflow is selected) */}
              {displayWorkflow && (
                <div className="flex items-center gap-1 ml-1">
                  {isEditingTitle ? (
                    <div className="flex items-center gap-2">
                      <input
                        ref={titleInputRef}
                        type="text"
                        value={editTitle}
                        onChange={(e) => setEditTitle(e.target.value)}
                        onKeyDown={handleTitleKeyDown}
                        onBlur={handleSaveTitle}
                        className="bg-[color:var(--color-neutral-gray-800)] text-surface px-2 py-1 rounded border border-[color:var(--color-neutral-gray-600)] focus:border-flow-accent focus:outline-none text-sm"
                        placeholder="Workflow name..."
                        data-testid={selectors.header.title.input}
                      />
                      <button
                        onClick={handleSaveTitle}
                        className="text-[color:var(--color-success-green-400)] hover:text-[color:var(--color-success-green-300)] p-1"
                        title="Save title"
                        data-testid={selectors.header.title.saveButton}
                      >
                        <Check size={14} />
                      </button>
                      <button
                        onClick={handleCancelEditTitle}
                        className="text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)] p-1"
                        title="Cancel editing"
                        data-testid={selectors.header.title.cancelButton}
                      >
                        <X size={14} />
                      </button>
                    </div>
                  ) : (
                    <button
                      onClick={handleStartEditTitle}
                      className="text-subtle hover:text-surface transition-colors p-1 rounded hover:bg-[color:var(--color-neutral-gray-700)]"
                      title="Edit workflow name"
                      data-testid={selectors.header.title.editButton}
                    >
                      <Edit2 size={14} />
                    </button>
                  )}
                </div>
              )}

              {/* Application title (only shown when no workflow or project context) */}
              {!displayWorkflow && !currentProject && (
                <h1 className="text-xl font-bold text-surface">
                  Vrooli Ascension
                </h1>
              )}
              {(currentProject || displayWorkflow) && (
                <div className="relative">
                  <button
                    ref={infoButtonRef}
                    type="button"
                    onClick={() => setShowWorkflowInfo((prev) => !prev)}
                    className="p-1.5 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-full transition-colors"
                    title="Workflow details"
                    aria-label="Workflow details"
                    aria-expanded={showWorkflowInfo}
                    data-testid={selectors.header.buttons.info}
                  >
                    <Info size={16} />
                  </button>
                  {showWorkflowInfo && (
                    <div
                      ref={infoPopoverRef}
                      style={workflowInfoStyles}
                      className="z-30 w-80 max-h-96 overflow-y-auto rounded-lg border border-[color:var(--color-neutral-gray-700)] bg-flow-node p-4 shadow-lg"
                      data-testid={selectors.header.info.popover}
                    >
                      <div className="flex items-center justify-between mb-3">
                        <h3 className="text-sm font-semibold text-surface">
                          Workflow Details
                        </h3>
                        <button
                          type="button"
                          onClick={() => setShowWorkflowInfo(false)}
                          className="p-1 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-full transition-colors"
                          aria-label="Close workflow details"
                          data-testid={selectors.header.buttons.infoClose}
                        >
                          <X size={14} />
                        </button>
                      </div>

                      {displayWorkflow && (
                        <div className="mb-4 pb-4 border-b border-[color:var(--color-neutral-gray-700)]">
                          <h4 className="text-xs font-semibold uppercase tracking-wide text-[color:var(--color-neutral-gray-500)] mb-2">
                            Workflow
                          </h4>
                          <dl className="space-y-2 text-sm text-[color:var(--color-neutral-gray-300)]">
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">Name</dt>
                              <dd className="text-sm font-medium text-surface">
                                {displayWorkflow.name}
                              </dd>
                            </div>
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">
                                Description
                              </dt>
                              <dd className="text-sm text-[color:var(--color-neutral-gray-300)]">
                                {workflowDescription ||
                                  "No description provided"}
                              </dd>
                            </div>
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">Folder</dt>
                              <dd className="text-sm text-[color:var(--color-neutral-gray-300)] font-mono break-all">
                                {displayWorkflow.folderPath || "/"}
                              </dd>
                            </div>
                            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                              <div>
                                <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">
                                  Created
                                </dt>
                                <dd className="text-xs text-[color:var(--color-neutral-gray-300)]">
                                  {formatDetailDate(displayWorkflow.createdAt)}
                                </dd>
                              </div>
                              <div>
                                <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">
                                  Last Updated
                                </dt>
                                <dd className="text-xs text-[color:var(--color-neutral-gray-300)]">
                                  {formatDetailDate(displayWorkflow.updatedAt)}
                                </dd>
                              </div>
                            </div>
                          </dl>
                        </div>
                      )}

                      {currentProject && (
                        <div className="space-y-2 text-sm text-[color:var(--color-neutral-gray-300)]">
                          <h4 className="text-xs font-semibold uppercase tracking-wide text-[color:var(--color-neutral-gray-500)]">
                            Project
                          </h4>
                          <dl className="space-y-2">
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">Name</dt>
                              <dd className="text-sm font-medium text-surface">
                                {currentProject.name}
                              </dd>
                            </div>
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">
                                Description
                              </dt>
                              <dd className="text-sm text-[color:var(--color-neutral-gray-300)]">
                                {currentProject.description?.trim() ||
                                  "No description provided"}
                              </dd>
                            </div>
                            <div>
                              <dt className="text-xs text-[color:var(--color-neutral-gray-500)]">
                                Save Path
                              </dt>
                              <dd className="text-sm text-[color:var(--color-neutral-gray-300)] font-mono break-all">
                                {currentProject.folder_path}
                              </dd>
                            </div>
                          </dl>
                        </div>
                      )}

                      <div className="mt-4 pt-4 border-t border-[color:var(--color-neutral-gray-800)] space-y-2 text-sm text-[color:var(--color-neutral-gray-300)]">
                        <h4 className="text-xs font-semibold uppercase tracking-wide text-[color:var(--color-neutral-gray-500)]">
                          Connection
                        </h4>
                        <p
                          className={
                            isConnected
                              ? "text-xs text-[color:var(--color-success-green-300)]"
                              : "text-xs text-[color:var(--color-danger-rose-300)]"
                          }
                        >
                          {isConnected
                            ? "Connected to project services"
                            : error
                              ? `Disconnected: ${error}`
                              : "Disconnected from project services"}
                        </p>
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>

            <div className="flex flex-col sm:flex-row sm:items-center sm:gap-3">
              <div className="mt-1 sm:mt-0 flex items-center gap-2">
                {autosaveIndicator}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-1 sm:gap-2">
            {entitlementsEnabled && entitlement ? (
              <SubscriptionBadge
                plan={entitlement.tier}
                status={entitlement.status}
                credits={entitlement.ai_credits_remaining}
                onClick={onOpenSettings}
              />
            ) : null}
            {onOpenHelp && (
              <button
                onClick={onOpenHelp}
                className="toolbar-button flex items-center gap-0 sm:gap-2"
                title="Help"
                aria-label="Open help"
              >
                <HelpCircle size={16} />
              </button>
            )}
            <button
              onClick={handleDebug}
              className="toolbar-button flex items-center gap-0 sm:gap-2"
              title="Edit with AI"
              aria-label="Edit with AI"
              data-testid={selectors.header.buttons.debug}
            >
              <Bug size={16} />
              <span className="hidden text-sm sm:inline">Debug</span>
            </button>

            <button
              onClick={() => {
                if (onExecuteWorkflow) {
                  onExecuteWorkflow();
                  return;
                }
                window.dispatchEvent(new CustomEvent('execute-workflow'));
              }}
              className="bg-flow-accent hover:bg-app-primary text-[color:var(--color-contrast-light)] px-3 sm:px-4 py-2 rounded-lg flex items-center gap-0 sm:gap-2 transition-colors"
              title="Execute Workflow"
              aria-label="Execute Workflow"
              data-testid={selectors.header.buttons.execute}
            >
              <Play size={16} />
              <span className="hidden text-sm font-medium sm:inline">Execute</span>
            </button>
          </div>
        </div>
      </header>

      {showAIEditModal && (
        <AIEditModal onClose={() => setShowAIEditModal(false)} />
      )}

      <ResponsiveDialog
        isOpen={showSaveErrorDetails && Boolean(lastSaveError)}
        onDismiss={() => setShowSaveErrorDetails(false)}
        ariaLabel="Autosave error details"
        data-testid={selectors.header.saveError.dialog}
      >
        <div className="flex items-center justify-between mb-4">
          <h2 className="text-lg font-semibold text-surface">Autosave error</h2>
          <button
            type="button"
            onClick={() => setShowSaveErrorDetails(false)}
            className="p-1 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-full transition-colors"
            data-testid={selectors.header.saveError.dialogCloseButton}
          >
            <X size={16} />
          </button>
        </div>
        <div className="space-y-3 text-sm text-[color:var(--color-neutral-gray-200)]">
          <p>
            {lastSaveError?.message ?? "Unknown error occurred while saving."}
          </p>
          {typeof lastSaveError?.status === "number" && (
            <p className="text-xs text-[color:var(--color-neutral-gray-400)]">
              HTTP status: {lastSaveError.status}
            </p>
          )}
          <p className="text-xs text-[color:var(--color-neutral-gray-400)]">
            Retry the save or dismiss the error once resolved. Autosave will
            resume automatically once the issue clears.
          </p>
        </div>
      </ResponsiveDialog>

      <ResponsiveDialog
        isOpen={showVersionHistory}
        onDismiss={() => setShowVersionHistory(false)}
        ariaLabel="Workflow Versions"
        size="wide"
        data-testid={selectors.header.versionHistory.dialog}
      >
        <div className="flex items-center justify-between mb-4">
          <h2 className="text-lg font-semibold text-surface">
            Workflow Versions
          </h2>
          <button
            type="button"
            onClick={() => setShowVersionHistory(false)}
            className="p-1 text-subtle hover:text-surface hover:bg-[color:var(--color-neutral-gray-700)] rounded-full transition-colors"
            data-testid={selectors.header.versionHistory.closeButton}
          >
            <X size={16} />
          </button>
        </div>

        {hasVersionConflict && currentWorkflow && (
          <div className="mb-5 space-y-4 rounded-lg border border-[color:var(--color-warning-amber-500)]/40 bg-[color:var(--color-warning-amber-500)]/10 p-4">
            <div>
              <h3 className="text-sm font-semibold text-[color:var(--color-warning-amber-100)]">
                Resolve version conflict
              </h3>
              <p className="mt-1 text-xs text-[color:var(--color-warning-amber-200)]">
                The server copy ({remoteVersionLabel}) differs from your draft.
                Review both snapshots and choose how to proceed.
              </p>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="rounded-lg border border-[color:var(--color-neutral-gray-800)] bg-[color:var(--color-neutral-gray-900)]/70 p-3">
                <h4 className="text-sm font-semibold text-surface">
                  Local draft
                </h4>
                <ul className="mt-2 space-y-1 text-xs text-[color:var(--color-neutral-gray-300)]">
                  <li>Version {currentWorkflow.version}</li>
                  <li>Nodes: {currentWorkflow.nodes?.length ?? 0}</li>
                  <li>Edges: {currentWorkflow.edges?.length ?? 0}</li>
                  {currentWorkflow.lastChangeDescription && (
                    <li>Change: {currentWorkflow.lastChangeDescription}</li>
                  )}
                </ul>
              </div>
              <div className="rounded-lg border border-[color:var(--color-warning-amber-500)]/60 bg-[color:var(--color-neutral-gray-900)]/70 p-3">
                <h4 className="text-sm font-semibold text-[color:var(--color-warning-amber-100)]">
                  Server snapshot
                </h4>
                <ul className="mt-2 space-y-1 text-xs text-[color:var(--color-warning-amber-200)]">
                  <li>{remoteVersionLabel}</li>
                  {remoteSavedLabel && <li>Saved {remoteSavedLabel}</li>}
                  <li>Source: {remoteSourceLabel}</li>
                  <li>
                    Nodes:{" "}
                    {conflictMetadata?.nodeCount ??
                      conflictWorkflow?.nodes?.length ??
                      0}
                  </li>
                  <li>
                    Edges:{" "}
                    {conflictMetadata?.edgeCount ??
                      conflictWorkflow?.edges?.length ??
                      0}
                  </li>
                  {conflictMetadata?.changeDescription && (
                    <li>Change: {conflictMetadata.changeDescription}</li>
                  )}
                </ul>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => void handleRefreshConflict()}
                className="rounded border border-[color:var(--color-warning-amber-400)]/40 bg-[color:var(--color-warning-amber-500)]/10 px-3 py-1.5 text-xs text-[color:var(--color-warning-amber-100)] transition-colors hover:bg-[color:var(--color-warning-amber-500)]/20"
                data-testid={selectors.header.buttons.versionConflictRefresh}
              >
                Refresh snapshot
              </button>
              <button
                type="button"
                onClick={() => void handleReloadWorkflow()}
                className="rounded border border-[color:var(--color-warning-amber-400)]/60 bg-[color:var(--color-warning-amber-500)]/10 px-3 py-1.5 text-xs text-[color:var(--color-warning-amber-100)] transition-colors hover:bg-[color:var(--color-warning-amber-500)]/25"
                data-testid={selectors.header.buttons.versionConflictReload}
              >
                Reload remote
              </button>
              <button
                type="button"
                onClick={() => void handleForceSave()}
                disabled={isSaving}
                className="rounded bg-[color:var(--color-warning-amber-500)]/20 px-3 py-1.5 text-xs text-[color:var(--color-warning-amber-50)] transition-colors hover:bg-[color:var(--color-warning-amber-500)]/30 disabled:cursor-not-allowed disabled:opacity-60"
                data-testid={selectors.header.buttons.versionConflictForceSave}
              >
                Force save local
              </button>
            </div>
          </div>
        )}

        {!currentWorkflow ? (
          <div className="text-sm text-[color:var(--color-neutral-gray-400)]">
            Load a workflow to view version history.
          </div>
        ) : isVersionHistoryLoading ? (
          <div className="flex items-center gap-2 text-sm text-[color:var(--color-neutral-gray-300)]">
            <Loader2 size={16} className="animate-spin" />
            Loading version history…
          </div>
        ) : versionHistory.length === 0 ? (
          <div className="text-sm text-[color:var(--color-neutral-gray-400)]">
            No saved versions yet. Save a workflow to create history.
          </div>
        ) : (
          <div className="space-y-3">
            {versionHistory.map((version) => {
              const isCurrent = currentWorkflow?.version === version.version;
              const createdLabel = formatDistanceToNow(version.createdAt, {
                addSuffix: true,
              });
              return (
                <div
                  key={version.version}
                  data-testid={selectors.header.versionHistory.item({
                    version: version.version.toString(),
                  })}
                  className={`rounded-lg border p-4 bg-[color:var(--color-neutral-gray-900)]/70 ${
                    isCurrent
                      ? "border-[color:var(--color-primary-blue-500)]/60 shadow-inner shadow-[color:var(--color-primary-blue-500)]/20"
                      : "border-[color:var(--color-neutral-gray-800)]"
                  }`}
                >
                  <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
                    <div>
                      <div className="flex items-center gap-2 text-sm font-semibold text-surface">
                        Version {version.version}
                        {isCurrent && (
                          <span className="text-xs text-[color:var(--color-primary-blue-300)] uppercase tracking-wide">
                            Current
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-[color:var(--color-neutral-gray-400)] mt-1">
                        Saved {createdLabel} by {version.createdBy || "Unknown"}
                      </div>
                    </div>
                    <div className="flex items-center gap-3 text-xs text-[color:var(--color-neutral-gray-400)]">
                      <span>Nodes: {version.nodeCount}</span>
                      <span>Edges: {version.edgeCount}</span>
                      <span className="hidden sm:inline text-[color:var(--color-neutral-gray-500)]">
                        Hash
                      </span>
                      <span className="font-mono text-[color:var(--color-neutral-gray-500)] sm:text-xs break-all">
                        {version.definitionHash
                          ? version.definitionHash.slice(0, 12)
                          : "—"}
                      </span>
                    </div>
                  </div>
                  {version.changeDescription && (
                    <div className="mt-3 text-sm text-[color:var(--color-neutral-gray-300)]">
                      {version.changeDescription}
                    </div>
                  )}
                  <div className="mt-3 flex items-center justify-end gap-2">
                    <button
                      type="button"
                      data-testid={selectors.header.versionHistory.restoreButton({
                        version: version.version.toString(),
                      })}
                      onClick={() => handleRestoreVersion(version.version)}
                      disabled={
                        isCurrent || restoringVersion === version.version
                      }
                      className="px-3 py-1.5 text-xs bg-[color:var(--color-neutral-gray-800)] hover:bg-[color:var(--color-neutral-gray-700)] rounded disabled:opacity-50 disabled:cursor-not-allowed flex items-center gap-2"
                    >
                      {restoringVersion === version.version ? (
                        <Loader2 size={14} className="animate-spin" />
                      ) : (
                        <History size={14} />
                      )}
                      Restore
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}

        {versionHistoryError && (
          <div className="mt-4 text-xs text-[color:var(--color-danger-rose-300)]">
            {versionHistoryError}
          </div>
        )}
      </ResponsiveDialog>

    </>
  );
}

export default Header;
