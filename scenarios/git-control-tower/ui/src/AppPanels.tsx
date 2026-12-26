import type { LayoutSection } from "./components/LayoutSettingsModal";
import type { GroupingRule } from "./components/FileList";
import type { ViewingCommit } from "./components/HistoryModeHeader";
import type { ViewMode, FileViewMode, RepoStatus, RepoHistoryResponse, RepoHistoryEntry, DiffResponse, SyncStatusResponse, SaveFileContentResponse } from "./lib/api";
import type { SelectionEntry, ViewingFileBlame } from "./App.types";
import type { ScenarioReviewState, DeepPartial } from "./hooks/useScenarioReviewState";

export interface PanelDeps {
  // Repo
  repoId: string | null;

  // Queries
  statusData: RepoStatus | undefined;
  statusIsLoading: boolean;
  statusError: Error | null;
  onRefreshStatus: () => void;
  onRetryFileStats?: () => void;
  diffData: DiffResponse | undefined;
  diffIsLoading: boolean;
  diffError: Error | null;
  historyData: RepoHistoryResponse | undefined;
  historyIsLoading: boolean;
  historyError: Error | null;
  historyIsFetching: boolean;
  syncStatusData: SyncStatusResponse | undefined;
  approvedChangesData: { available: boolean; committableFiles: number; suggestedMessage?: string; warning?: string; files?: Array<{ status: string; relativePath: string }> } | undefined;
  runIndex?: Map<string, import("./lib/runAttribution").RunAttribution>;

  // Selection state
  selectedFile: string | undefined;
  selectedFiles: SelectionEntry[];
  selectedKeySet: Set<string>;
  selectionKey: (entry: { path: string; staged: boolean }) => string;
  selectedIsStaged: boolean;
  selectedIsUntracked: boolean;
  approvedPendingSet: Set<string>;

  // View state
  viewMode: ViewMode;
  viewingCommit: ViewingCommit | null;
  isViewingAnyFile: boolean;
  fileViewMode: FileViewMode;
  groupingRules: GroupingRule[];
  groupingAvailable: boolean;
  changesCollapsed: boolean;
  historyCollapsed: boolean;
  commitCollapsed: boolean;
  showRelatedFiles: boolean;
  relatedFilesForPath: string | undefined;
  scrollToFile: string | undefined;
  viewingFileBlame: ViewingFileBlame | null;

  // History filters
  historySearch: string;
  historyScopeFilter: string | null;
  historyWorkingSetOnly: boolean;
  isHistoryFiltersOpen: boolean;
  historyHeight: number;
  historyLimit: number;
  historyMaxLimit: number;
  primaryPanel: LayoutSection;
  historyGrepPrefix: string | null;
  activeGroupFilter: { prefix: string; count: number } | null;
  workingSetPaths: string[];

  // Commit state
  commitMessage: string;
  commitError: string | undefined;
  canAmend: boolean;
  amendDisabledReason: string | undefined;
  pushTargetRef: string | undefined;
  pushSourceBranch: string | undefined;

  // Mutation pending flags
  isStaging: boolean;
  isDiscarding: boolean;
  isIgnoring: boolean;
  isCommitting: boolean;
  isPushing: boolean;
  isDeleting: boolean;
  isSavingFile: boolean;
  confirmingDiscard: string | null;
  confirmingIgnore: string | null;

  // Mobile
  mobileSelectionMode: boolean;

  // Review
  reviewScenarioSlug: string;
  scenarioReview: {
    state: ScenarioReviewState;
    update: (partial: DeepPartial<ScenarioReviewState>) => void;
    switchScenario: (from: string, to: string) => ScenarioReviewState;
  };

  // Handlers
  onSelectFile: (path: string, staged: boolean, event: React.MouseEvent<HTMLLIElement>) => void;
  onStageFile: (path: string) => void;
  onUnstageFile: (path: string) => void;
  onDiscardFile: (path: string, untracked: boolean) => void;
  onIgnoreFile: (path: string, level?: "project" | "group", groupDir?: string) => void;
  onStageAll: () => void;
  onUnstageAll: () => void;
  onStagePaths: (paths: string[]) => void;
  onQueueWorkAhead?: (paths: string[]) => void | Promise<void>;
  onDiscardPaths: (paths: string[], untracked: boolean) => void;
  onConfirmDiscard: (path: string | null) => void;
  onConfirmIgnore: (path: string | null) => void;
  onSelectHistoryFile: (path: string) => void;
  onSelectCommit: (entry: RepoHistoryEntry | null) => void;
  onContinueCommit: (message: string) => void;
  onCommit: (message: string, options: { conventional: boolean; amend: boolean; authorName?: string; authorEmail?: string }) => void;
  onCommitMessageChange: (msg: string) => void;
  onPush: () => void;
  onLoadMoreHistory: () => void;
  onViewModeChange: (mode: ViewMode) => void;
  onShowRelatedFiles: (path: string) => void;
  onBackFromRelatedFiles: () => void;
  onScrollComplete: () => void;
  onDeletePath: (path: string, isDir: boolean) => void;
  onBlameFile: (path: string) => void;
  onStageFilesWithSameName?: (path: string) => void;
  onRevealInTree?: (path: string) => void;
  onOpenRun?: (runId: string) => void;
  onExitBlameMode: () => void;
  onCycleViewMode: () => void;
  onSetChangesCollapsed: (fn: (prev: boolean) => boolean) => void;
  onSetHistoryCollapsed: (fn: (prev: boolean) => boolean) => void;
  onSetCommitCollapsed: (fn: (prev: boolean) => boolean) => void;
  onSetHistorySearch: (q: string) => void;
  onSetHistoryScopeFilter: (f: string | null) => void;
  onSetHistoryWorkingSetOnly: (v: boolean) => void;
  onOpenHistoryFilters: () => void;
  onCloseHistoryFilters: () => void;
  onFilterGroup: (prefix: string | null) => void;
  onClearGroupFilter: () => void;
  onOpenFileSearch: () => void;
  onSaveFileContent: (path: string, content: string, expectedHash?: string) => Promise<SaveFileContentResponse>;
  onSelectRelatedFile: (path: string) => void;
  onEnterSelectionMode: (path: string, staged: boolean) => void;
  onExitSelectionMode: () => void;
  onMobileSelectFile: (path: string, staged: boolean, mode: "toggle" | "range") => void;

  // Layout navigation (panel switching on select)
  onOpenReview: (slug?: string) => void;
  onSetPrimaryPanel: (panel: LayoutSection) => void;
  onSetMobileActivePanel: (panel: LayoutSection) => void;
  onSetReviewScenarioSlug: (slug: string) => void;
}
