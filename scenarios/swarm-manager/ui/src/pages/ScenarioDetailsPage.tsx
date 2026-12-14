/**
 * Scenario Details Page
 *
 * Displays detailed information about a single scenario including:
 * - Scenario metadata (name, description, status, priority, tags)
 * - Editable metadata toggle (greenfield)
 * - Deletion with confirmation dialog and archive option
 * - Navigation back to the scenarios list
 *
 * Experience Architecture (Phase 29):
 * - Enhanced breadcrumb navigation shows current location context
 * - Reduces cognitive load for returning users navigating hierarchies
 *
 * [REQ:REQ-P0-007] Scenario Metadata Management UI
 * [REQ:REQ-P0-008] Scenario Deletion Workflow with Safeguards
 */

import { useState, useEffect } from "react";
import { useParams } from "react-router-dom";

import { Circle, ClipboardList, LayoutDashboard, Play, RefreshCw, Settings2, ShieldCheck, Square } from "lucide-react";
import { BottomSheet } from "../components/ui/bottom-sheet";
import type { ActionMenuItem } from "../components/ui/action-menu";
import { ErrorState } from "../components/ui/error-state";
import { PageLoadingState } from "../components/ui/loading-states";
import type { FileSelectionResult } from "../components/scenarios/file-selection-dialog";
import { ScenarioDeleteDialog } from "../components/scenarios/ScenarioDeleteDialog";
import { ScenarioOverviewSection } from "../components/scenarios/ScenarioOverviewSection";
import { ScenarioCoverageSection } from "../components/scenarios/ScenarioCoverageSection";
import { ScenarioHealthSection } from "../components/scenarios/ScenarioHealthSection";
import { ScenarioSettingsSection } from "../components/scenarios/ScenarioSettingsSection";
import { ScenarioCliHints } from "../components/scenarios/ScenarioCliHints";
import { ScenarioDangerZone } from "../components/scenarios/ScenarioDangerZone";
import { ScenarioLifecycleActions } from "../components/scenarios/ScenarioLifecycleActions";
import { ScenarioMobileView, type ScenarioDetailTab } from "../components/scenarios/ScenarioMobileView";
import { CompactTabBar, type CompactTabItem } from "../components/ui/compact-tab-bar";
import { selectors } from "../consts/selectors";
import { SCENARIO_STATUS_ICONS } from "../types";
import { DetailPageHeader } from "../components/detail/DetailPageHeader";
import { DetailPageLayout } from "../components/detail/DetailPageLayout";
import { SCENARIO_LENSES } from "../components/detail/lens-options";
import { useScenarioDetailData } from "../hooks/useScenarioDetailData";
import { useRuntimeConfig } from "../hooks/useRuntimeConfig";
import { useArchivePreferences } from "../hooks/useArchivePreferences";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { routeTargetToNodeId } from "../app/routes/route-paths";
import { useAppBack } from "../app/routes/useAppBack";
import { useAttachToSessionAction } from "../components/session/context/useAttachToSessionAction";
import { scenarioOption } from "../components/session/context/session-context-refs";

export function ScenarioDetailsPage() {
  const { name } = useParams<{ name: string }>();
  const nodeId = routeTargetToNodeId({ entityType: "scenario", name });
  const closeDetail = useAppBack();
  const isCompactLayout = useMediaQuery("(max-width: 1023px)");

  const {
    scenario,
    isLoading,
    error,
    refetch,
    localGreenfield,
    handleGreenfieldToggle,
    updateMutation,
    actionMutation,
    deleteMutationInternal,
    specSyncPhase,
    specSyncError,
    isSpecSyncInProgress,
    triggerSpecSyncArchive,
    handleSpecSyncCancel,
    resetSpecSync,
    scenarioFiles,
    filesLoading,
    loadScenarioFiles,
  } = useScenarioDetailData(name, closeDetail);
  const attachToSession = useAttachToSessionAction(scenario ? scenarioOption(scenario) : null);

  // Delete dialog state
  const [showDeleteDialog, setShowDeleteDialog] = useState(false);
  const { getDeleteConfirmLevel } = useRuntimeConfig();
  const scenarioDeleteLevel = getDeleteConfirmLevel("scenario");
  const [archiveOnDelete, setArchiveOnDelete] = useState(true);
  const [showActionsSheet, setShowActionsSheet] = useState(false);
  const [showFileSelectionDialog, setShowFileSelectionDialog] = useState(false);
  const [activeTab, setActiveTab] = useState<ScenarioDetailTab>("overview");

  const {
    archivePreset,
    setArchivePreset,
    archiveMode: _archiveMode,
    setArchiveMode,
    customPaths,
    setCustomPaths,
    specSyncEnabled,
    setSpecSyncEnabled,
    fileTreeLoaded: _fileTreeLoaded,
    setFileTreeLoaded,
    effectiveArchiveMode,
    previewPaths,
    previewList,
  } = useArchivePreferences(scenarioFiles, archiveOnDelete);

  useEffect(() => {
    setShowActionsSheet(false);
    setActiveTab("overview");
  }, [name]);

  // --- Delete handlers ---
  const handleDeleteClick = () => {
    // Level "none" skips the confirmation dialog entirely, deleting with the
    // current archive preferences (no interactive spec-sync flow).
    if (scenarioDeleteLevel === "none") {
      deleteMutationInternal.mutate({ archiveOnDelete, effectiveArchiveMode, customPaths, archivePreset });
      return;
    }
    setShowDeleteDialog(true);
    setFileTreeLoaded(false);
    resetSpecSync();
    void loadScenarioFiles().finally(() => setFileTreeLoaded(true));
  };

  const handleDeleteConfirm = () => {
    if (archiveOnDelete && specSyncEnabled) {
      triggerSpecSyncArchive(effectiveArchiveMode, customPaths, archivePreset);
    } else {
      deleteMutationInternal.mutate({ archiveOnDelete, effectiveArchiveMode, customPaths, archivePreset });
    }
  };

  const handleSpecSyncRetry = () => {
    resetSpecSync();
    handleDeleteConfirm();
  };

  const handleArchiveWithoutSync = () => {
    resetSpecSync();
    setSpecSyncEnabled(false);
    deleteMutationInternal.mutate({ archiveOnDelete, effectiveArchiveMode, customPaths, archivePreset });
  };

  const handleDeleteCancel = () => {
    if (specSyncPhase === "syncing") {
      handleSpecSyncCancel();
      setShowDeleteDialog(false);
      setArchiveOnDelete(true);
      return;
    }
    setShowDeleteDialog(false);
    setArchiveOnDelete(true);
    resetSpecSync();
  };

  const handleCustomizeFilesClick = () => {
    void loadScenarioFiles().finally(() => setFileTreeLoaded(true));
    setShowFileSelectionDialog(true);
  };

  const handleFileSelectionConfirm = (selection: FileSelectionResult) => {
    setArchiveMode(selection.preset ? "preset" : "custom");
    if (selection.preset) {
      setArchivePreset(selection.preset);
      setCustomPaths([]);
    } else {
      setCustomPaths(selection.paths);
    }
    setShowFileSelectionDialog(false);
  };

  const handleFileSelectionCancel = () => {
    setShowFileSelectionDialog(false);
  };

  // --- Derived ---
  const StatusIcon = scenario ? (SCENARIO_STATUS_ICONS[scenario.status] || Circle) : Circle;
  const isPageLoading = isLoading && !scenario;
  const isRunning = scenario?.status === "running";
  const isStopped = scenario?.status === "stopped";
  const actionInFlight = actionMutation.isPending ? actionMutation.variables : null;
  const actionError = actionMutation.isError
    ? `Failed to ${actionMutation.variables ?? "run action"}. Please try again.`
    : null;

  if (!name) {
    return (
      <div className="space-y-6" data-testid={selectors.scenarioDetails.page}>
        <ErrorState
          error={new Error("Scenario name is required")}
          title="Invalid URL"
        />
      </div>
    );
  }

  const lifecycleActions = scenario ? (
    <ScenarioLifecycleActions
      isRunning={isRunning}
      isStopped={isStopped}
      actionPending={actionMutation.isPending}
      actionInFlight={actionInFlight}
      onAction={(action) => actionMutation.mutate(action)}
    />
  ) : undefined;

  const menuActions: ActionMenuItem[] = scenario ? [
    attachToSession.actionItem,
    {
      label: "Start",
      icon: <Play />,
      loading: actionInFlight === "start",
      disabled: actionMutation.isPending || isRunning,
      onSelect: () => actionMutation.mutate("start"),
    },
    {
      label: "Stop",
      icon: <Square />,
      loading: actionInFlight === "stop",
      disabled: actionMutation.isPending || isStopped,
      onSelect: () => actionMutation.mutate("stop"),
    },
    {
      label: "Restart",
      icon: <RefreshCw />,
      loading: actionInFlight === "restart",
      disabled: actionMutation.isPending,
      onSelect: () => actionMutation.mutate("restart"),
    },
  ] : [];

  const detailTabs: CompactTabItem<ScenarioDetailTab>[] = [
    { value: "overview", label: "Overview", icon: LayoutDashboard },
    { value: "work", label: "Work", icon: ClipboardList },
    { value: "quality", label: "Quality", icon: ShieldCheck },
    { value: "manage", label: "Settings", icon: Settings2 },
  ];

  return (
    <DetailPageLayout
      header={
        <div className="hidden lg:block">
          <DetailPageHeader
            entityType="Scenario"
            title={scenario?.displayName || name || "Unknown"}
            status={scenario?.status}
            nodeId={nodeId}
            lenses={SCENARIO_LENSES}
            menuActions={menuActions}
            tabBar={
              <CompactTabBar
                items={detailTabs}
                activeValue={activeTab}
                onValueChange={setActiveTab}
                aria-label="Scenario detail sections"
                className="w-full flex-nowrap justify-start gap-1 overflow-x-auto rounded-none bg-transparent px-3"
                tabTestIdPrefix="scenario-detail-tab"
              />
            }
          />
        </div>
      }
      bodyClassName="px-0 py-0 lg:px-6 lg:py-6"
    >
    {attachToSession.sheet}
    <div className="space-y-6 lg:mx-auto lg:max-w-4xl" data-testid={selectors.scenarioDetails.page}>
      {isPageLoading && (
        <PageLoadingState
          label="Loading scenario details..."
          variant="detail"
          testId="scenario-details-loading-state"
        />
      )}

      {error && (
        <ErrorState
          error={error}
          title="Unable to load scenario"
          onRetry={() => refetch()}
        />
      )}

      {scenario && !error && (
        <>
          <ScenarioMobileView
            scenario={scenario}
            name={name}
            StatusIcon={StatusIcon}
            localGreenfield={localGreenfield}
            onClose={closeDetail}
            onShowActionsSheet={() => setShowActionsSheet(true)}
            actionError={actionError}
            onGreenfieldToggle={handleGreenfieldToggle}
            updatePending={updateMutation.isPending}
            updateError={updateMutation.isError}
            onDeleteClick={handleDeleteClick}
            deletePending={deleteMutationInternal.isPending}
            deleteError={deleteMutationInternal.isError}
            workContent={isCompactLayout ? <ScenarioCoverageSection scenarioName={name} /> : undefined}
            qualityContent={isCompactLayout ? <ScenarioHealthSection scenarioName={scenario.name} health={scenario.health} /> : undefined}
            activeTab={activeTab}
            onTabChange={setActiveTab}
          />

          <div className="hidden space-y-0 lg:block">
            <div className={activeTab === "overview" ? undefined : "hidden"} aria-hidden={activeTab !== "overview"}>
              <ScenarioOverviewSection
                scenario={scenario}
                StatusIcon={StatusIcon}
                localGreenfield={localGreenfield}
                actionButtons={lifecycleActions}
                actionError={actionError}
                onOpenWork={() => setActiveTab("work")}
                onOpenQuality={() => setActiveTab("quality")}
                evidenceState={scenario.health?.evidenceState}
              />
            </div>

            <div className={activeTab === "work" ? undefined : "hidden"} aria-hidden={activeTab !== "work"}>
              <ScenarioCoverageSection scenarioName={name} />
            </div>

            <div className={activeTab === "quality" ? undefined : "hidden"} aria-hidden={activeTab !== "quality"}>
              <ScenarioHealthSection scenarioName={scenario.name} health={scenario.health} />
            </div>

            <div className={activeTab === "manage" ? undefined : "hidden"} aria-hidden={activeTab !== "manage"}>
              <ScenarioSettingsSection
                localGreenfield={localGreenfield}
                onGreenfieldToggle={handleGreenfieldToggle}
                updatePending={updateMutation.isPending}
                updateError={updateMutation.isError}
              />

              <ScenarioCliHints name={name} variant="desktop" />

              <ScenarioDangerZone
                onDeleteClick={handleDeleteClick}
                deletePending={deleteMutationInternal.isPending}
                deleteError={deleteMutationInternal.isError}
              />
            </div>
          </div>

          <BottomSheet
            isOpen={showActionsSheet}
            onClose={() => setShowActionsSheet(false)}
            title="Scenario Actions"
            description="Manage scenario lifecycle"
            data-testid="scenario-mobile-actions-sheet"
          >
            <ScenarioLifecycleActions
              isRunning={isRunning}
              isStopped={isStopped}
              actionPending={actionMutation.isPending}
              actionInFlight={actionInFlight}
              onAction={(action) => actionMutation.mutate(action)}
              mobile
              onCloseSheet={() => setShowActionsSheet(false)}
            />
          </BottomSheet>
        </>
      )}

      <ScenarioDeleteDialog
        isOpen={showDeleteDialog}
        requireNameConfirmation={scenarioDeleteLevel === "strong"}
        scenarioDisplayName={scenario?.displayName || name || ""}
        scenarioName={scenario?.name}
        isDeleteLoading={deleteMutationInternal.isPending}
        archiveOnDelete={archiveOnDelete}
        onArchiveOnDeleteChange={(checked) => {
          setArchiveOnDelete(checked);
          if (checked) {
            void loadScenarioFiles().finally(() => setFileTreeLoaded(true));
          }
        }}
        archivePreset={archivePreset}
        onArchivePresetChange={setArchivePreset}
        effectiveArchiveMode={effectiveArchiveMode}
        customPaths={customPaths}
        onCustomPathsChange={setCustomPaths}
        onArchiveModeChange={setArchiveMode}
        previewPaths={previewPaths}
        previewList={previewList}
        filesLoading={filesLoading}
        specSyncEnabled={specSyncEnabled}
        onSpecSyncEnabledChange={setSpecSyncEnabled}
        specSyncPhase={specSyncPhase}
        specSyncError={specSyncError}
        isSpecSyncInProgress={isSpecSyncInProgress}
        onSpecSyncRetry={handleSpecSyncRetry}
        onArchiveWithoutSync={handleArchiveWithoutSync}
        onSpecSyncCancel={handleSpecSyncCancel}
        showFileSelectionDialog={showFileSelectionDialog}
        onCustomizeFilesClick={handleCustomizeFilesClick}
        onFileSelectionConfirm={handleFileSelectionConfirm}
        onFileSelectionCancel={handleFileSelectionCancel}
        scenarioFiles={scenarioFiles}
        onClose={handleDeleteCancel}
        onConfirm={handleDeleteConfirm}
      />
    </div>
    </DetailPageLayout>
  );
}
