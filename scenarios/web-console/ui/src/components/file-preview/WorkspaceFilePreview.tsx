import { CommandActions } from "../CommandActions";
import { ResizeHandle } from "@vrooli/react-component-library/ResizeHandle/1";
import { useResizablePanel } from "@vrooli/react-component-library/useResizablePanel/1";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { ARTIFACT_VIEWER_MIN_WIDTH, FileViewer, useFilePreviewController, type PreviewSourceContext, type ViewerActionContext } from "@vrooli/file-viewer";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FocusEvent, type RefObject } from "react";

import { sessionPreviewSource } from "../../api/filePreview";
import { FILE_PREVIEW_MAX_WIDTH, useFilePreviewStore, type RecentFilePreview } from "../../stores/useFilePreviewStore";
import { ViewerActions } from "./ViewerActions";
import { WorkspacePaneStateStatus, WorkspacePaneToolbar } from "../../features/desktop/WorkspaceSurface";
import { projectFilePreviewState, WorkspaceSurfaceHandoff, workspaceSurfacePresentationAttributes } from "../../features/desktop/workspaceSurfaceContract";

export interface WorkspaceFilePreviewRequest {
  sessionId: string;
  path: string;
  source: PreviewSourceContext;
}

interface WorkspaceFilePreviewProps {
  request: WorkspaceFilePreviewRequest | null;
  mobile: boolean;
  /** Fill the current pane rather than acting as its own resizable dock. */
  embedded?: boolean;
  width: number;
  maxWidth?: number;
  containerRef?: RefObject<HTMLElement | null>;
  focusMode: boolean;
  onWidthChange: (width: number) => void;
  onFocus: () => void;
  onRestore: () => void;
  onClose: () => void;
  /** Return to the host pane's options when there is no in-viewer history. */
  onBack?: () => void;
  /** The current resolved path, mirrored into the URL by the workspace. */
  onLocationChange?: (path: string) => void;
  onHandoff?: (sessionId: string, path: string) => void;
  /** Reports whether the current file can be handed off, and its resolved path. */
  onHandoffTargetChange?: (target: { sessionId: string; path: string } | null) => void;
  onRunCommand?: (sessionId: string, command: string) => void;
  onRun?: (sessionId: string, path: string, text: string) => void;
  recentFiles?: RecentFilePreview[];
  onOpenRecent?: (sessionId: string, path: string) => void;
}

const MAX_WIDTH = FILE_PREVIEW_MAX_WIDTH;

export default function WorkspaceFilePreview({
  request,
  mobile,
  embedded = false,
  width,
  maxWidth = MAX_WIDTH,
  containerRef,
  focusMode,
  onWidthChange,
  onFocus,
  onRestore,
  onClose,
  onBack,
  onLocationChange,
  onHandoff,
  onHandoffTargetChange,
  onRunCommand,
  onRun,
  recentFiles,
  onOpenRecent,
}: WorkspaceFilePreviewProps) {
  const sessionId = request?.sessionId ?? "";
  const source = useMemo(() => sessionPreviewSource(sessionId), [sessionId]);
  const controller = useFilePreviewController(source);
  const handoff = useMemo(() => new WorkspaceSurfaceHandoff("file-preview", sessionId || "closed"), [sessionId]);
  const paneState = projectFilePreviewState(Boolean(request), controller.state.status);
  const { t } = useTranslation();
  const panelRef = useRef<HTMLDivElement>(null);
  const resize = useResizablePanel({
    containerRef: containerRef ?? panelRef, panelRef, edge: "start",
    min: ARTIFACT_VIEWER_MIN_WIDTH, max: maxWidth, defaultSize: width,
    step: 24, coarseStep: 96, onCommit: onWidthChange, disabled: mobile || focusMode,
    label: t(strings.workspace.filePreviewLabel),
  });
  const surfaceRootRef = useRef<HTMLDivElement>(null);
  const snapDragRef = useRef<{ pointerId: number } | null>(null);
  const fullscreenDragRef = useRef<{ pointerId: number; right: number; available: number } | null>(null);
  const [unsnapWidth, setUnsnapWidth] = useState<number | null>(null);
  const unsnapWidthRef = useRef<number | null>(null);
  const rememberRecent = useFilePreviewStore((state) => state.rememberRecent);
  const availableStageWidth = useCallback(() => {
    const container = containerRef?.current?.getBoundingClientRect();
    if (container && container.width > 0) return container;
    const parent = panelRef.current?.parentElement?.getBoundingClientRect();
    if (parent && parent.width > 0) return parent;
    const panel = panelRef.current?.getBoundingClientRect();
    if (panel && panel.width > 0) return panel;
    return null;
  }, [containerRef]);
  const dockSeparatorProps = useMemo(() => {
    const base = resize.separatorProps;
    if (mobile || focusMode) return base;
    return {
      ...base,
      onPointerDown: (event: React.PointerEvent<HTMLElement>) => {
        base.onPointerDown(event);
        snapDragRef.current = { pointerId: event.pointerId };
      },
      onPointerMove: (event: React.PointerEvent<HTMLElement>) => {
        base.onPointerMove(event);
        if (!snapDragRef.current || snapDragRef.current.pointerId !== event.pointerId) return;
        const rect = availableStageWidth();
        if (!rect) return;
        const rawWidth = rect.right - event.clientX;
        const threshold = Math.min(rect.width - 24, maxWidth + Math.max(80, rect.width * 0.08));
        if (rawWidth >= threshold) {
          snapDragRef.current = null;
          base.onPointerCancel(event);
          onFocus();
        }
      },
      onPointerUp: (event: React.PointerEvent<HTMLElement>) => {
        snapDragRef.current = null;
        base.onPointerUp(event);
      },
      onPointerCancel: (event: React.PointerEvent<HTMLElement>) => {
        snapDragRef.current = null;
        base.onPointerCancel(event);
      },
    };
  }, [availableStageWidth, focusMode, maxWidth, mobile, onFocus, resize.separatorProps]);
  const finishUnsnapDrag = useCallback((event: React.PointerEvent<HTMLElement>) => {
    const drag = fullscreenDragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    fullscreenDragRef.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch { /* capture may already be released */ }
    const finalWidth = unsnapWidthRef.current;
    unsnapWidthRef.current = null;
    setUnsnapWidth(null);
    if (finalWidth !== null && finalWidth < drag.available - 24) {
      onWidthChange(finalWidth);
      onRestore();
    }
  }, [onRestore, onWidthChange]);
  const fullscreenSeparatorProps = useMemo(() => {
    const available = availableStageWidth()?.width ?? 1280;
    return {
      role: "separator" as const,
      "aria-orientation": "vertical" as const,
      "aria-label": t(strings.workspace.filePreviewLabel),
      "aria-controls": resize.separatorProps["aria-controls"],
      "aria-valuemin": ARTIFACT_VIEWER_MIN_WIDTH,
      "aria-valuemax": Math.round(available),
      "aria-valuenow": Math.round(unsnapWidth ?? available),
      "aria-valuetext": `${Math.round(unsnapWidth ?? available)}px`,
      tabIndex: 0,
      style: { touchAction: "none" as const },
      "data-axis": "inline" as const,
      "data-edge": "start" as const,
      "data-dragging": unsnapWidth !== null ? "true" as const : "false" as const,
      "data-snapped": "true" as const,
      "data-collapsed": "false" as const,
      onPointerDown: (event: React.PointerEvent<HTMLElement>) => {
        if (event.button !== 0) return;
        event.preventDefault();
        const stage = availableStageWidth();
        if (!stage) return;
        try { event.currentTarget.setPointerCapture(event.pointerId); } catch { /* optional */ }
        fullscreenDragRef.current = { pointerId: event.pointerId, right: stage.right, available: stage.width };
        unsnapWidthRef.current = stage.width;
        setUnsnapWidth(stage.width);
      },
      onPointerMove: (event: React.PointerEvent<HTMLElement>) => {
        const drag = fullscreenDragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        event.preventDefault();
        const next = Math.max(ARTIFACT_VIEWER_MIN_WIDTH, Math.min(drag.available, drag.right - event.clientX));
        unsnapWidthRef.current = next;
        setUnsnapWidth(next);
      },
      onPointerUp: finishUnsnapDrag,
      onPointerCancel: finishUnsnapDrag,
      onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => {
        if (event.key === "ArrowLeft" || event.key === "Home") {
          event.preventDefault();
          onRestore();
        }
      },
      onDoubleClick: onRestore,
    } as typeof resize.separatorProps;
  }, [availableStageWidth, finishUnsnapDrag, onRestore, resize.separatorProps, t, unsnapWidth]);

  const resolvedModel = controller.state.model;
  // A session change leaves the previous controller state on screen for one
  // render. Only a preview that reached ready after the current request began
  // may be recorded, or the old session's file would be filed under the new one.
  const requestKey = `${request?.sessionId ?? ""}\u0000${request?.path ?? ""}`;
  const canRememberRef = useRef(false);

  useLayoutEffect(() => {
    if (!request) {
      if (handoff.state.lifecycle !== "closed") {
        handoff.dispatch({ type: "request", operation: "close" });
        handoff.dispatch({ type: "owner-closed", owner: "file-preview" });
      }
      return;
    }
    handoff.dispatch({ type: "request", operation: "open" });
    void controller.openPreview(request.path, request.source);
    return () => {
      handoff.dispatch({ type: "request", operation: "close" });
      handoff.dispatch({ type: "owner-closed", owner: "file-preview" });
    };
  }, [controller.openPreview, handoff, request]);

  useEffect(() => {
    const status = controller.state.status;
    if (["ready", "choosing", "unsupported"].includes(status)) {
      handoff.dispatch({ type: "owner-opened", owner: "file-preview", canControl: false });
    } else if (status === "error") {
      handoff.dispatch({ type: "owner-failed", owner: "file-preview", message: controller.state.error ?? "File preview failed." });
      if (surfaceRootRef.current) surfaceRootRef.current.dataset.surfaceFocused = "false";
    }
  }, [controller.state.error, controller.state.status, handoff]);

  useEffect(() => { handoff.dispatch({ type: "focus", focused: focusMode }); }, [focusMode, handoff]);

  useEffect(() => { canRememberRef.current = false; }, [requestKey]);

  // Remember a resolved file once it is actually on screen. Directories and
  // archive members are skipped: neither reopens from a path the source can
  // resolve later without extra context.
  useEffect(() => {
    if (controller.state.status !== "ready") {
      canRememberRef.current = true;
      return;
    }
    if (!request || !resolvedModel) return;
    if (resolvedModel.kind === "directory" || resolvedModel.kind === "archive" || resolvedModel.archiveMember) {
      canRememberRef.current = false;
      return;
    }
    if (!canRememberRef.current) return;
    canRememberRef.current = false;
    rememberRecent({
      sessionId: request.sessionId,
      path: resolvedModel.resolvedPath,
      basename: resolvedModel.basename,
      kind: resolvedModel.kind,
    });
  }, [controller.state.status, resolvedModel?.resolvedPath, resolvedModel?.basename, resolvedModel?.kind, resolvedModel?.archiveMember, request?.sessionId, rememberRecent]);

  useEffect(() => {
    if (!request) return;
    const path = resolvedModel?.resolvedPath ?? request.path;
    if (path) onLocationChange?.(path);
  }, [onLocationChange, request, resolvedModel?.resolvedPath]);

  const resolvedPath = resolvedModel?.resolvedPath ?? "";
  const canHandoff = Boolean(request && controller.state.status === "ready" && resolvedModel
    && !resolvedModel.archiveMember && resolvedModel.kind !== "directory" && resolvedPath);
  useEffect(() => {
    if (!onHandoffTargetChange) return;
    onHandoffTargetChange(canHandoff && request ? { sessionId: request.sessionId, path: resolvedPath } : null);
  }, [canHandoff, onHandoffTargetChange, request?.sessionId, resolvedPath]);

  const closePreview = useCallback(() => {
    handoff.dispatch({ type: "request", operation: "close" });
    onClose();
  }, [handoff, onClose]);

  if (!request) return null;

  const parentOf = (value: string) => {
    const index = Math.max(value.lastIndexOf("/"), value.lastIndexOf("\\"));
    return index > 0 ? value.slice(0, index) : "";
  };
  const viewerRecentFiles = (recentFiles ?? [])
    .filter((item) => item.sessionId === request.sessionId)
    .slice(0, 8)
    .map((item) => ({
      id: `${item.sessionId}:${item.path}`,
      path: item.path,
      name: item.basename,
      meta: parentOf(item.path),
      active: item.path === resolvedModel?.resolvedPath,
      onSelect: () => { onOpenRecent?.(item.sessionId, item.path); },
    }));

  const viewerProps = {
    source,
    controller,
    recentFiles: viewerRecentFiles,
    onClose: closePreview,
    onBack: focusMode ? undefined : onBack,
    onFocus: () => { handoff.dispatch({ type: "focus", focused: true }); onFocus(); },
    onRestore: () => { handoff.dispatch({ type: "focus", focused: false }); onRestore(); },
    renderHeaderActions: () => (
      <WorkspacePaneToolbar label="File preview controls" state={paneState} nowrap>
        <WorkspacePaneStateStatus announceOnly state={paneState} label="File preview" />
      </WorkspacePaneToolbar>
    ),
    renderMenuItems: (context: ViewerActionContext) => (
      <ViewerActions
        context={context}
        onHandoff={onHandoff ? (path: string) => { onHandoff(request.sessionId, path); } : undefined}
        onRun={onRun ? (path: string, text: string) => { onRun(request.sessionId, path, text); } : undefined}
        onPaneOptions={focusMode ? undefined : onBack}
      />
    ),
  };

  const surfaceContractAttributes = {
    ...workspaceSurfacePresentationAttributes("file-preview", paneState, handoff.state.focused && controller.state.status !== "error"),
    "data-state": paneState,
  };
  const surfaceFocusHandlers = {
    onFocusCapture: (event: FocusEvent<HTMLDivElement>) => { handoff.dispatch({ type: "focus", focused: true }); event.currentTarget.dataset.surfaceFocused = "true"; },
    onBlurCapture: (event: FocusEvent<HTMLDivElement>) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) { handoff.dispatch({ type: "focus", focused: false }); event.currentTarget.dataset.surfaceFocused = "false"; } },
  };

  if (embedded) return (
    <div ref={surfaceRootRef} {...surfaceContractAttributes} {...surfaceFocusHandlers} className="contents">
      <div ref={panelRef} className="relative flex h-full min-h-0 w-full min-w-0 flex-col bg-wc-surface-base">
        <CommandActions sessionId={request.sessionId} onRun={onRunCommand}>
          <FileViewer {...viewerProps} presentation="dock" focusMode={false} showFocusToggle={false} />
        </CommandActions>
      </div>
    </div>
  );

  if (mobile) return <div ref={surfaceRootRef} {...surfaceContractAttributes} {...surfaceFocusHandlers} className="contents"><CommandActions sessionId={request.sessionId} onRun={onRunCommand}><FileViewer {...viewerProps} /></CommandActions></div>;

  return (
    <div ref={surfaceRootRef} {...surfaceContractAttributes} {...surfaceFocusHandlers} className="contents">
      <div ref={panelRef} {...resize.panelProps}
        className={focusMode ? "absolute inset-0 z-wc-chrome-raised" : "relative h-full shrink-0"}
        style={focusMode
          ? unsnapWidth !== null ? { left: "auto", right: 0, width: unsnapWidth } : undefined
          : resize.panelProps.style}>
        <ResizeHandle
          separatorProps={focusMode ? fullscreenSeparatorProps : dockSeparatorProps}
          testId="file-preview-resize"
        />
        <CommandActions sessionId={request.sessionId} onRun={onRunCommand}><FileViewer {...viewerProps} presentation="dock" focusMode={focusMode} /></CommandActions>
      </div>
    </div>
  );
}
