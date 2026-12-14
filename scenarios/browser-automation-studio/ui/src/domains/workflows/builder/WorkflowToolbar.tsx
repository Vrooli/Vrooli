import { useEffect, useMemo, useRef, useState } from "react";
import {
  ChevronDown,
  Copy,
  Lock,
  Maximize2,
  MonitorSmartphone,
  Redo,
  Trash2,
  Undo,
  Unlock,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import { useReactFlow } from "reactflow";
import { usePopoverPosition } from "@hooks/usePopoverPosition";
import type { ExecutionViewportSettings } from "@stores/workflowStore";
import { selectors } from "@constants/selectors";

const COMPACT_WIDTH_THRESHOLD = 560;
const menuButtonClass =
  "flex w-full items-center gap-2 rounded-md px-3 py-2 text-sm text-[color:var(--color-neutral-gray-200)] hover:bg-flow-node-hover transition-colors";

interface WorkflowToolbarProps {
  locked: boolean;
  onToggleLock: () => void;
  onUndo: () => void;
  onRedo: () => void;
  canUndo: boolean;
  canRedo: boolean;
  onDuplicate: () => void;
  onDelete: () => void;
  graphWidth: number;
  onConfigureViewport: () => void;
  executionViewport?: ExecutionViewportSettings;
}

function WorkflowToolbar({
  locked,
  onToggleLock,
  onUndo,
  onRedo,
  canUndo,
  canRedo,
  onDuplicate,
  onDelete,
  graphWidth,
  onConfigureViewport,
  executionViewport,
}: WorkflowToolbarProps) {
  const { zoomIn, zoomOut, fitView } = useReactFlow();
  const isCompact = graphWidth > 0 && graphWidth < COMPACT_WIDTH_THRESHOLD;

  const [showLayoutMenu, setShowLayoutMenu] = useState(false);
  const [showSelectionMenu, setShowSelectionMenu] = useState(false);

  const layoutButtonRef = useRef<HTMLButtonElement | null>(null);
  const layoutMenuRef = useRef<HTMLDivElement | null>(null);
  const selectionButtonRef = useRef<HTMLButtonElement | null>(null);
  const selectionMenuRef = useRef<HTMLDivElement | null>(null);

  const { floatingStyles: layoutMenuStyles } = usePopoverPosition(
    layoutButtonRef,
    layoutMenuRef,
    {
      isOpen: showLayoutMenu,
      placementPriority: ["bottom-start", "top-start", "bottom-end", "top-end"],
    },
  );
  const { floatingStyles: selectionMenuStyles } = usePopoverPosition(
    selectionButtonRef,
    selectionMenuRef,
    {
      isOpen: showSelectionMenu,
      placementPriority: ["bottom-start", "top-start", "bottom-end", "top-end"],
    },
  );

  useEffect(() => {
    const syncPopover = (element: HTMLDivElement | null, styles: typeof layoutMenuStyles) => {
      if (!element) return;
      element.style.setProperty("--popover-top", `${styles.top ?? 8}px`);
      element.style.setProperty("--popover-left", `${styles.left ?? 8}px`);
      element.style.setProperty("--popover-max-height", String(styles.maxHeight ?? "calc(100vh - 16px)"));
    };
    syncPopover(layoutMenuRef.current, layoutMenuStyles);
    syncPopover(selectionMenuRef.current, selectionMenuStyles);
  }, [layoutMenuStyles, selectionMenuStyles]);

  useEffect(() => {
    if (!showLayoutMenu && !showSelectionMenu) {
      return;
    }

    const handlePointer = (event: MouseEvent | TouchEvent) => {
      const target = event.target as Node | null;
      if (showLayoutMenu) {
        const inTrigger = layoutButtonRef.current?.contains(target as Node);
        const inMenu = layoutMenuRef.current?.contains(target as Node);
        if (!inTrigger && !inMenu) {
          setShowLayoutMenu(false);
        }
      }
      if (showSelectionMenu) {
        const inTrigger = selectionButtonRef.current?.contains(target as Node);
        const inMenu = selectionMenuRef.current?.contains(target as Node);
        if (!inTrigger && !inMenu) {
          setShowSelectionMenu(false);
        }
      }
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        if (showLayoutMenu) {
          setShowLayoutMenu(false);
        }
        if (showSelectionMenu) {
          setShowSelectionMenu(false);
        }
      }
    };

    document.addEventListener("mousedown", handlePointer);
    document.addEventListener("touchstart", handlePointer);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handlePointer);
      document.removeEventListener("touchstart", handlePointer);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [showLayoutMenu, showSelectionMenu]);

  useEffect(() => {
    if (!isCompact) {
      setShowLayoutMenu(false);
      setShowSelectionMenu(false);
    }
  }, [isCompact]);

  const viewportSummary = useMemo(() => {
    if (
      !executionViewport ||
      !Number.isFinite(executionViewport.width) ||
      !Number.isFinite(executionViewport.height)
    ) {
      return "";
    }
    return `${executionViewport.width} × ${executionViewport.height}`;
  }, [executionViewport]);

  const handleFitView = () => {
    fitView();
    setShowLayoutMenu(false);
  };

  const handleToggleLockClick = () => {
    onToggleLock();
    setShowLayoutMenu(false);
  };

  const handleConfigureViewportClick = () => {
    setShowLayoutMenu(false);
    onConfigureViewport();
  };

  const handleDuplicateClick = () => {
    onDuplicate();
    setShowSelectionMenu(false);
  };

  const handleDeleteClick = () => {
    onDelete();
    setShowSelectionMenu(false);
  };

  return (
    <div
      className="absolute top-4 left-4 z-10 workflow-toolbar"
      data-testid={selectors.toolbar.root}
    >
      <button
        type="button"
        onClick={() => zoomIn()}
        className="toolbar-button"
        title="Zoom in"
        data-testid={selectors.toolbar.zoomInButton}
      >
        <ZoomIn size={18} />
      </button>

      <button
        type="button"
        onClick={() => zoomOut()}
        className="toolbar-button"
        title="Zoom out"
        data-testid={selectors.toolbar.zoomOutButton}
      >
        <ZoomOut size={18} />
      </button>

      {isCompact ? (
        <>
          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />

          <button
            type="button"
            ref={layoutButtonRef}
            onClick={() => setShowLayoutMenu((prev) => !prev)}
            className="toolbar-button flex items-center gap-1"
            aria-haspopup="menu"
            aria-expanded={showLayoutMenu}
            title={`Canvas options${viewportSummary ? ` (${viewportSummary})` : ""}`}
            data-testid={selectors.toolbar.layoutMenuButton}
          >
            <Maximize2 size={16} />
            <ChevronDown size={14} className="text-[color:var(--color-neutral-gray-500)]" />
          </button>

          {showLayoutMenu && (
            <div
              ref={layoutMenuRef}
              className="fixed left-[var(--popover-left)] top-[var(--popover-top)] z-50 max-h-[var(--popover-max-height)] min-w-[200px] overflow-auto rounded-md border border-[color:var(--color-neutral-gray-700)] bg-flow-node p-1 shadow-xl"
              data-testid={selectors.toolbar.layoutMenu}
            >
              <button
                type="button"
                className={menuButtonClass}
                onClick={handleFitView}
                data-testid={selectors.toolbar.fitViewMenuItem}
              >
                <Maximize2 size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                <span>Fit to view</span>
              </button>
              <button
                type="button"
                className={`${menuButtonClass} flex-col items-start`}
                onClick={handleConfigureViewportClick}
                data-testid={selectors.toolbar.configureViewportMenuItem}
              >
                <span className="flex items-center gap-2 text-[color:var(--color-neutral-gray-200)]">
                  <MonitorSmartphone size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                  <span>Set dimensions</span>
                </span>
                {viewportSummary && (
                  <span className="mt-1 text-[11px] text-[color:var(--color-neutral-gray-400)]">
                    Current: {viewportSummary}
                  </span>
                )}
              </button>
              <button
                type="button"
                className={menuButtonClass}
                onClick={handleToggleLockClick}
                data-testid={selectors.toolbar.toggleLockMenuItem}
              >
                {locked ? (
                  <Lock size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                ) : (
                  <Unlock size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                )}
                <span>{locked ? "Unlock editing" : "Lock editing"}</span>
              </button>
            </div>
          )}

          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />
        </>
      ) : (
        <>
          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />

          <button
            type="button"
            onClick={handleFitView}
            className="toolbar-button"
            title="Fit view"
            data-testid={selectors.toolbar.fitViewButton}
          >
            <Maximize2 size={18} />
          </button>

          <button
            type="button"
            onClick={handleConfigureViewportClick}
            className="toolbar-button"
            title={`Set execution dimensions${viewportSummary ? ` (${viewportSummary})` : ""}`}
            data-testid={selectors.toolbar.configureViewportButton}
          >
            <MonitorSmartphone size={18} />
          </button>

          <button
            type="button"
            onClick={handleToggleLockClick}
            className="toolbar-button"
            title={locked ? "Unlock editing" : "Lock editing"}
            data-testid={
              locked ? selectors.toolbar.unlockButton : selectors.toolbar.lockButton
            }
          >
            {locked ? <Lock size={18} /> : <Unlock size={18} />}
          </button>

          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />
        </>
      )}

      <button
        type="button"
        onClick={onUndo}
        className={`toolbar-button ${!canUndo ? "opacity-50 cursor-not-allowed" : ""}`}
        title="Undo"
        disabled={!canUndo}
        data-testid={selectors.toolbar.undoButton}
      >
        <Undo size={18} />
      </button>

      <button
        type="button"
        onClick={onRedo}
        className={`toolbar-button ${!canRedo ? "opacity-50 cursor-not-allowed" : ""}`}
        title="Redo"
        disabled={!canRedo}
        data-testid={selectors.toolbar.redoButton}
      >
        <Redo size={18} />
      </button>

      {isCompact ? (
        <>
          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />
          <button
            type="button"
            ref={selectionButtonRef}
            onClick={() => setShowSelectionMenu((prev) => !prev)}
            className="toolbar-button flex items-center gap-1"
            aria-haspopup="menu"
            aria-expanded={showSelectionMenu}
            title="Selection actions"
            data-testid={selectors.toolbar.selectionMenuButton}
          >
            <Copy size={16} />
            <ChevronDown size={14} className="text-[color:var(--color-neutral-gray-500)]" />
          </button>
          {showSelectionMenu && (
            <div
              ref={selectionMenuRef}
              className="fixed left-[var(--popover-left)] top-[var(--popover-top)] z-50 max-h-[var(--popover-max-height)] min-w-[180px] overflow-auto rounded-md border border-[color:var(--color-neutral-gray-700)] bg-flow-node p-1 shadow-xl"
              data-testid={selectors.toolbar.selectionMenu}
            >
              <button
                type="button"
                className={menuButtonClass}
                onClick={handleDuplicateClick}
                data-testid={selectors.toolbar.selectionMenuDuplicate}
              >
                <Copy size={16} className="text-[color:var(--color-neutral-gray-400)]" />
                <span>Duplicate selected</span>
              </button>
              <button
                type="button"
                className={`${menuButtonClass} text-[color:var(--color-danger-red-300)] hover:bg-[color:var(--color-danger-red-500)]/10`}
                onClick={handleDeleteClick}
                data-testid={selectors.toolbar.selectionMenuDelete}
              >
                <Trash2 size={16} className="text-[color:var(--color-danger-red-300)]" />
                <span>Delete selected</span>
              </button>
            </div>
          )}
        </>
      ) : (
        <>
          <div className="w-px h-6 bg-[color:var(--color-neutral-gray-700)]" />

          <button
            type="button"
            onClick={onDuplicate}
            className="toolbar-button"
            title="Duplicate selected"
            data-testid={selectors.toolbar.duplicateButton}
          >
            <Copy size={18} />
          </button>

          <button
            type="button"
            onClick={onDelete}
            className="toolbar-button text-[color:var(--color-danger-red-400)] hover:text-[color:var(--color-danger-red-300)]"
            title="Delete selected"
            data-testid={selectors.toolbar.deleteButton}
          >
            <Trash2 size={18} />
          </button>
        </>
      )}
    </div>
  );
}

export default WorkflowToolbar;
