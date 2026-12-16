import { CommandActions } from "../CommandActions";
import { ResizeHandle } from "@vrooli/react-component-library/ResizeHandle/1";
import { useResizablePanel } from "@vrooli/react-component-library/useResizablePanel/1";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { ARTIFACT_VIEWER_MIN_WIDTH, FileViewer, useFilePreviewController, type PreviewSourceContext, type ViewerActionContext } from "@vrooli/file-viewer";
import { useCallback, useEffect, useMemo, useRef, type FocusEvent, type RefObject } from "react";

import { sessionPreviewSource } from "../../api/filePreview";
import { FILE_PREVIEW_MAX_WIDTH, useFilePreviewStore, type RecentFilePreview } from "../../stores/useFilePreviewStore";
import { ViewerActions } from "./ViewerActions";
import { projectFilePreviewState, WorkspacePaneStateStatus, WorkspacePaneToolbar } from "../../features/desktop/WorkspaceSurface";
import { WorkspaceSurfaceHandoff, workspaceSurfacePresentationAttributes } from "../../features/desktop/workspaceSurfaceContract";

export interface WorkspaceFilePreviewRequest {
  sessionId: string;
  path: string;
  source: PreviewSourceContext;
}

interface WorkspaceFilePreviewProps {
  request: WorkspaceFilePreviewRequest | null;
  mobile: boolean;
  width: number;
  maxWidth?: number;
  containerRef?: RefObject<HTMLElement | null>;
  focusMode: boolean;
  onWidthChange: (width: number) => void;
  onFocus: () => void;
  onRestore: () => void;
  onClose: () => void;
  onHandoff?: (sessionId: string, path: string) => void;
  onRunCommand?: (sessionId: string, command: string) => void;
  onRun?: (sessionId: string, path: string, text: string) => void;
  recentFiles?: RecentFilePreview[];
  onOpenRecent?: (sessionId: string, path: string) => void;
}

const MAX_WIDTH = FILE_PREVIEW_MAX_WIDTH;

export default function WorkspaceFilePreview({
  request,
  mobile,
  width,
  maxWidth = MAX_WIDTH,
  containerRef,
  focusMode,
  onWidthChange,
  onFocus,
  onRestore,
  onClose,
  onHandoff,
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
  const rememberRecent = useFilePreviewStore((state) => state.rememberRecent);
  const resolvedModel = controller.state.model;
  // A session change leaves the previous controller state on screen for one
  // render. Only a preview that reached ready after the current request began
  // may be recorded, or the old session's file would be filed under the new one.
  const requestKey = `${request?.sessionId ?? ""}\u0000${request?.path ?? ""}`;
  const canRememberRef = useRef(false);

  useEffect(() => {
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
    onFocus: () => { handoff.dispatch({ type: "focus", focused: true }); onFocus(); },
    onRestore: () => { handoff.dispatch({ type: "focus", focused: false }); onRestore(); },
    renderHeaderActions: (context: ViewerActionContext) => (
      <WorkspacePaneToolbar label="File preview controls" state={paneState} nowrap>
        <WorkspacePaneStateStatus state={paneState} label="File preview" />
        <ViewerActions
          context={context}
          onHandoff={onHandoff ? (path: string) => { onHandoff(request.sessionId, path); } : undefined}
          onRun={onRun ? (path: string, text: string) => { onRun(request.sessionId, path, text); } : undefined}
        />
      </WorkspacePaneToolbar>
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

  if (mobile) return <div ref={surfaceRootRef} {...surfaceContractAttributes} {...surfaceFocusHandlers} className="contents"><CommandActions sessionId={request.sessionId} onRun={onRunCommand}><FileViewer {...viewerProps} /></CommandActions></div>;

  return (
    <div ref={surfaceRootRef} {...surfaceContractAttributes} {...surfaceFocusHandlers} className="contents">
      <div ref={panelRef} {...resize.panelProps}
        className={focusMode ? "absolute inset-0 z-wc-chrome-raised" : "relative h-full shrink-0"}
        style={focusMode ? undefined : resize.panelProps.style}>
        {!focusMode && <ResizeHandle separatorProps={resize.separatorProps} testId="file-preview-resize" />}
        <CommandActions sessionId={request.sessionId} onRun={onRunCommand}><FileViewer {...viewerProps} presentation="dock" focusMode={focusMode} /></CommandActions>
      </div>
    </div>
  );
}
