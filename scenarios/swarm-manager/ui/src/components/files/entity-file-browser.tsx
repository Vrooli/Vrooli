/**
 * EntityFileBrowser
 *
 * File tree browser with search, upload toggle, context menu, and file
 * action dialogs (rename/move/copy/delete). Entity-agnostic — it reads the
 * active file service from FileServiceContext, so backlog items and goals
 * share it.
 *
 * Owns its own horizontal padding so it renders identically in the desktop
 * split pane and the mobile files sheet; containers must not add their own.
 */

import { useState, useCallback, useEffect, useMemo, useRef, type MouseEvent, type ReactNode } from "react";
import { Upload } from "lucide-react";
import { Popover } from "../ui/popover";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorState } from "../ui/error-state";
import { InlineLoadingIndicator } from "../ui/loading-states";
import { FileTree, type TreeFile } from "../ui/file-tree";
import { FileUpload } from "../ui/file-upload";
import { collectMatchingFiles, getBaseName, getParentPath, joinPath, normalizeDestinationPath } from "../../lib/file-path-utils";
import { selectors } from "../../consts/selectors";
import type { BacklogFile } from "../../types";
import { FileActionDialogs } from "./file-action-dialogs";
import { useRuntimeConfig } from "../../hooks/useRuntimeConfig";
import { useFileActionMenuRenderer } from "./file-action-menu";
import { FileSearchInput, FileSearchResultsList, RecentFilesList } from "./file-search-results";

export type FileActionType = "rename" | "move" | "copy" | "delete";

interface FileActionTarget {
  action: FileActionType;
  target: BacklogFile;
}

interface FileActionMenuState {
  x: number;
  y: number;
  target: BacklogFile;
}

const RECENT_FILES_LIMIT = 5;

export interface EntityFileBrowserProps {
  files: BacklogFile[] | undefined;
  isLoadingFiles: boolean;
  filesError: Error | null;
  selectedFile: BacklogFile | null;
  isLocked: boolean;
  onFileSelect: (file: BacklogFile) => void;
  onRefetchFiles: () => void;
  onUploadComplete: () => void;
  fileActionPending: boolean;
  onFileAction: (action: FileActionType, target: BacklogFile, destinationPath?: string) => void;
  /**
   * Callback that receives internal state needed to build header action
   * buttons (file actions menu, context menu items).
   * Called via useEffect when the relevant state changes.
   */
  onHeaderSlotChange?: (props: HeaderSlotProps) => void;
}

export interface HeaderSlotProps {
  showFileActionsMenu: boolean;
  handleOpenHeaderMenu: (event: MouseEvent<HTMLButtonElement>) => void;
  renderFileActionItems: (target: BacklogFile, closeMenu: () => void) => ReactNode;
  headerFileActionsRef: React.RefObject<HTMLDivElement | null>;
}

export function EntityFileBrowser({
  files,
  isLoadingFiles,
  filesError,
  selectedFile,
  isLocked,
  onFileSelect,
  onRefetchFiles,
  onUploadComplete,
  fileActionPending,
  onFileAction,
  onHeaderSlotChange,
}: EntityFileBrowserProps) {
  const { getDeleteConfirmLevel } = useRuntimeConfig();
  const [fileSearch, setFileSearch] = useState("");
  const [recentFiles, setRecentFiles] = useState<BacklogFile[]>([]);
  const [showUpload, setShowUpload] = useState(false);
  const [showFileActionsMenu, setShowFileActionsMenu] = useState(false);
  const [fileContextMenu, setFileContextMenu] = useState<FileActionMenuState | null>(null);
  const [activeFileAction, setActiveFileAction] = useState<FileActionTarget | null>(null);
  const [fileActionInput, setFileActionInput] = useState("");
  const [fileActionError, setFileActionError] = useState<string | null>(null);
  const headerFileActionsRef = useRef<HTMLDivElement | null>(null);

  const searchResults = useMemo(
    () => collectMatchingFiles(files ?? [], fileSearch),
    [files, fileSearch],
  );

  // Close header actions menu on outside click
  useEffect(() => {
    if (!showFileActionsMenu) return;
    const onMouseDown = (event: globalThis.MouseEvent) => {
      if (headerFileActionsRef.current && !headerFileActionsRef.current.contains(event.target as Node)) {
        setShowFileActionsMenu(false);
      }
    };
    document.addEventListener("mousedown", onMouseDown);
    return () => document.removeEventListener("mousedown", onMouseDown);
  }, [showFileActionsMenu]);

  // Reset action state when file selection changes
  useEffect(() => {
    setShowFileActionsMenu(false);
    setFileContextMenu(null);
    setActiveFileAction(null);
    setFileActionInput("");
    setFileActionError(null);
  }, [selectedFile?.path]);

  const openFileActionDialog = useCallback((action: FileActionType, target: BacklogFile) => {
    // Level "none" deletes immediately without a confirmation dialog.
    if (action === "delete" && getDeleteConfirmLevel("backlogFile") === "none") {
      onFileAction(action, target);
      return;
    }
    setActiveFileAction({ action, target });
    setFileActionError(null);
    if (action === "rename") {
      setFileActionInput(getBaseName(target.path));
      return;
    }
    if (action === "move") {
      setFileActionInput(target.path);
      return;
    }
    if (action === "copy") {
      const suffix = "-copy";
      setFileActionInput(joinPath(getParentPath(target.path), `${getBaseName(target.path)}${suffix}`));
      return;
    }
    setFileActionInput("");
  }, [getDeleteConfirmLevel, onFileAction]);

  const handleFileContextMenu = useCallback((file: TreeFile, event: MouseEvent<HTMLButtonElement>) => {
    event.preventDefault();
    setShowFileActionsMenu(false);
    setFileContextMenu({
      x: event.clientX,
      y: event.clientY,
      target: file as BacklogFile,
    });
  }, []);

  const handleOpenHeaderMenu = useCallback((event: MouseEvent<HTMLButtonElement>) => {
    event.preventDefault();
    setFileContextMenu(null);
    setShowFileActionsMenu((prev) => !prev);
  }, []);

  const handleFileActionConfirm = useCallback(() => {
    if (!activeFileAction) return;
    const { action, target } = activeFileAction;
    if (action === "delete") {
      onFileAction(action, target);
      setActiveFileAction(null);
      setFileActionError(null);
      return;
    }

    if (action === "rename") {
      const nextName = fileActionInput.trim();
      if (!nextName || nextName.includes("/")) {
        setFileActionError("Rename requires a file or folder name without slashes.");
        return;
      }
      const destinationPath = joinPath(getParentPath(target.path), nextName);
      onFileAction(action, target, destinationPath);
      setActiveFileAction(null);
      setFileActionError(null);
      return;
    }

    const destinationPath = normalizeDestinationPath(fileActionInput);
    if (!destinationPath) {
      setFileActionError("Destination path is required.");
      return;
    }
    onFileAction(action, target, destinationPath);
    setActiveFileAction(null);
    setFileActionError(null);
  }, [activeFileAction, fileActionInput, onFileAction]);

  const handleFileSelect = useCallback((file: BacklogFile) => {
    if (file.type === "file") {
      onFileSelect(file);
      setRecentFiles((prev) => {
        const next = [file, ...prev.filter((entry) => entry.path !== file.path)];
        return next.slice(0, RECENT_FILES_LIMIT);
      });
    }
  }, [onFileSelect]);

  const renderFileActionItems = useFileActionMenuRenderer({
    onOpenActionDialog: openFileActionDialog,
  });

  // Notify the parent when header-relevant state changes so the workspace
  // can compose the header bar with the file actions menu.
  useEffect(() => {
    onHeaderSlotChange?.({
      showFileActionsMenu,
      handleOpenHeaderMenu,
      renderFileActionItems,
      headerFileActionsRef,
    });
  }, [showFileActionsMenu, onHeaderSlotChange, handleOpenHeaderMenu, renderFileActionItems, headerFileActionsRef]);

  const handleDialogClose = useCallback(() => {
    setActiveFileAction(null);
    setFileActionError(null);
  }, []);

  return (
    <>
      <div className="flex h-full min-h-0 flex-col">
        {/* Search is the primary action here, so it owns the row; upload is a
            secondary icon affordance rather than a dedicated full-width row. */}
        <div className="flex shrink-0 items-center gap-2 border-b border-white/10 px-3 py-2">
          <div className="min-w-0 flex-1">
            <FileSearchInput fileSearch={fileSearch} onFileSearchChange={setFileSearch} />
          </div>
          <Button
            variant={showUpload ? "primary" : "ghost"} data-swarm-outline={!showUpload || undefined}
            size="icon"
            className="h-8 w-8 shrink-0"
            onClick={() => setShowUpload(!showUpload)}
            disabled={isLocked}
            aria-label={showUpload ? "Hide upload" : "Upload files"}
            aria-pressed={showUpload}
            title={showUpload ? "Hide upload" : "Upload files"}
            data-testid="toggle-upload"
          >
            <Upload className="h-4 w-4" />
          </Button>
        </div>
        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto px-3 py-3">
          {showUpload && (
            <FileUpload
              onUploadComplete={onUploadComplete}
              data-testid={selectors.backlogDetails.fileUpload}
            />
          )}

          {fileSearch.trim().length === 0 && (
            <RecentFilesList recentFiles={recentFiles} onFileSelect={handleFileSelect} />
          )}

          {isLoadingFiles ? (
            <div className="rounded-lg border border-white/10 bg-app-surface-muted/30 p-6 text-center">
              <InlineLoadingIndicator
                label="Loading files..."
                className="border-transparent bg-transparent px-0 text-app-muted-foreground"
                testId="backlog-files-loading"
              />
            </div>
          ) : filesError ? (
            <ErrorState
              error={filesError}
              title="Unable to load files"
              message="Try again to reload the file tree."
              onRetry={() => {
                onRefetchFiles();
              }}
            />
          ) : fileSearch.trim().length > 0 ? (
            <FileSearchResultsList
              searchResults={searchResults}
              fileSearch={fileSearch}
              onFileSelect={handleFileSelect}
            />
          ) : (
            <FileTree
              files={files ?? []}
              onFileSelect={handleFileSelect}
              onItemContextMenu={handleFileContextMenu}
              selectedPath={selectedFile?.path}
              className="lg:rounded-none lg:border-0 lg:bg-transparent lg:py-0"
              data-testid={selectors.backlogDetails.fileTree}
            />
          )}
          <Popover
            isOpen={Boolean(fileContextMenu)}
            onClose={() => setFileContextMenu(null)}
            x={fileContextMenu?.x}
            y={fileContextMenu?.y}
            delayClickOutside
            testId="file-tree-context-popover"
          >
            {fileContextMenu
              ? renderFileActionItems(fileContextMenu.target, () => setFileContextMenu(null))
              : null}
          </Popover>
        </div>
      </div>

      <FileActionDialogs
        activeAction={activeFileAction}
        deleteRequiresName={getDeleteConfirmLevel("backlogFile") === "strong"}
        fileActionInput={fileActionInput}
        fileActionError={fileActionError}
        fileActionPending={fileActionPending}
        onInputChange={setFileActionInput}
        onConfirm={handleFileActionConfirm}
        onClose={handleDialogClose}
      />
    </>
  );
}
