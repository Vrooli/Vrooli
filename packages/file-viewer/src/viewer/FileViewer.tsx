import { Suspense, useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { AlertTriangle, ArrowLeft, Check, ChevronLeft, ChevronRight, FileText, FolderOpen, Loader2, LockKeyhole, MoreHorizontal, Maximize2, Minimize2, PanelRightOpen, PencilLine, RotateCw, Search } from "lucide-react";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Popover, PopoverParts } from "@vrooli/react-component-library/Popover/1";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";

import { useFileViewerHost, useFileViewerText } from "../i18n/context.js";
import { strings } from "../i18n/strings.js";
import { basename as pathBasename, dirname as pathDirname, pathCrumbs } from "../lib/paths.js";
import { ArchiveBreadcrumbs } from "../preview/renderers/ArchiveBreadcrumbs.js";
import { CompactPath, PathMenuButton, PathPill, type PathHistoryItem, type RecentViewerFile } from "./ViewerLocation.js";
import { FileDetailsTarget, previewTextButtonClass } from "../preview/renderers/ArtifactChrome.js";
import { isStructuredPath } from "../preview/structuredData.js";
import { DownloadOriginalAction, PreviewActions } from "../preview/renderers/shared.js";
import { rendererForKind } from "../preview/renderers/index.js";
import { ViewerButton, ViewerIconButton } from "../preview/renderers/ViewerControls.js";
import type { PreviewModel, PreviewSource, PreviewTextContent } from "../source/types.js";
import { FileEditor } from "./FileEditor.js";
import { textEditAccess } from "./state.js";
import type { FilePreviewController } from "./useFilePreviewController.js";

/** What a host's header actions can act on: the open target and its loaded text. */
export interface ViewerActionContext {
  /** The resolved path shown in the header (empty while resolving). */
  path: string;
  model: PreviewModel | null;
  text: PreviewTextContent | null;
}

export interface FileViewerProps {
  source: PreviewSource;
  /** From `useFilePreviewController(source)`; the viewer renders its state. */
  controller: FilePreviewController;
  /**
   * Extra buttons beside the title (a hand-off, a Run, a picker's Select).
   * Called on every render with the current target; return null for none.
   */
  renderHeaderActions?: (context: ViewerActionContext) => ReactNode;
  /**
   * Host actions that belong inside the viewer's own actions menu, so a file
   * shows one overflow button rather than a second row of buttons. Receives the
   * same context as `renderHeaderActions`. Return null for none.
   */
  renderMenuItems?: (context: ViewerActionContext) => ReactNode;
  /**
   * A host band under the preview: an attachment strip, a comment bar. It
   * does not scroll, sits above the bottom safe-area inset in the drawer, and
   * receives the open target so it can act on, or pin notes to, that file.
   * Return null for none.
   */
  renderFooter?: (context: ViewerActionContext) => ReactNode;
  onClose: () => void;
  /**
   * Where the location row's leading arrow goes when there is no in-viewer
   * navigation history. A host that shows the viewer inside a larger pane uses
   * this to return to that pane's own options instead of leaving the button
   * disabled at the root.
   */
  onBack?: () => void;
  /** "drawer" (default) is a full-page drawer; "dock" is a resizable side panel. */
  presentation?: "drawer" | "dock";
  focusMode?: boolean;
  /** Hosts that already own the pane's layout can hide the dock split toggle. */
  showFocusToggle?: boolean;
  onFocus?: () => void;
  onRestore?: () => void;
  onResizeStart?: (event: PointerEvent<HTMLDivElement>) => void;
  resizeValue?: { min: number; max: number; now: number };
  onResizeByKeyboard?: (width: number) => void;
  /** Show the location row (compact path or breadcrumbs). Default true. */
  showPath?: boolean;
  /**
   * Files this host remembers opening. The path menu offers them so a person
   * can jump back without retracing a folder tree.
   */
  recentFiles?: RecentViewerFile[];
}

/**
 * The viewer shell: one compact location row plus the open target's own single
 * tool row.
 *
 * The location row is the title. Files show a compact path whose name never
 * truncates; folders show breadcrumbs. Navigation and host actions share that
 * row, so there is no second band under a filename. Every renderer contributes
 * at most one tool row above its content, so the viewer never grows past two
 * rows of chrome.
 */
export function FileViewer({
  source,
  controller,
  renderHeaderActions,
  renderMenuItems,
  renderFooter,
  onClose,
  onBack,
  presentation = "drawer",
  focusMode = false,
  showFocusToggle = true,
  onFocus,
  onRestore,
  onResizeStart,
  resizeValue,
  onResizeByKeyboard,
  showPath = true,
  recentFiles,
}: FileViewerProps) {
  const {
    state,
    reopen: onReopen,
    reportError: onRendererError,
    navigateTo: onNavigate,
    navigateBack: onNavigateBack,
    loadMore: onLoadMore,
    setListOptions: onListOptionsChange,
    chooseCandidate: onChooseCandidate,
    openFoundMatch: onOpenFoundMatch,
    cancelSearch: onCancelSearch,
    navigateArchiveFolder: onArchiveFolder,
    navigateArchiveEntry: onArchiveEntry,
    setArchiveView: onArchiveViewChange,
    navigateSibling: onNavigateSibling,
    siblings,
    beginEdit: onBeginEdit,
    setEditContent: onEditContentChange,
    saveEdit: onSaveEdit,
    cancelEdit: onCancelEdit,
    reloadEdit: onReloadEdit,
    confirmDiscard,
    cancelDiscard,
    guardDiscard,
  } = controller;
  const { t, dir } = useFileViewerText();
  const { open, status, model, text, listing, error, requestedPath, stack, loadingMore } = state;
  const editState = state.edit ?? null;
  const editing = Boolean(editState);
  // basisLabel names the base a candidate resolved against, for the ambiguity
  // picker. Bases the package does not know fall through to the raw value.
  const basisLabel = (basis: string): string => {
    switch (basis) {
      case "session_cwd": return t(strings.viewer.basisWorkingDirectory);
      case "project_root": return t(strings.viewer.basisProjectRoot);
      case "absolute": return t(strings.viewer.basisAbsolute);
      default: return basis;
    }
  };

  const displayPath = model?.resolvedPath ?? requestedPath ?? "";
  const basename = useMemo(() => {
    const fullPath = model?.resolvedPath ?? requestedPath ?? "";
    if (!fullPath) return t(strings.viewer.filePreviewFallback);
    return pathBasename(fullPath) || fullPath;
  }, [model?.resolvedPath, requestedPath, t]);

  // Breadcrumbs only for a directory: a file's path is already shown directly
  // under its name, so a second path rendering would be noise rather than
  // navigation.
  const crumbs = useMemo(
    () => (model?.kind === "directory" && model.resolvedPath ? pathCrumbs(model.resolvedPath) : []),
    [model?.kind, model?.resolvedPath],
  );

  const listingRefreshing = status === "loadingListing" && Boolean(listing);
  // Stale-while-revalidate: when the previous preview is still on screen, the
  // new target loads behind it. `navigating` keeps the renderer mounted so the
  // toolbar, column header and scroll position never collapse into a spinner.
  const busy = status === "resolving" || status === "loadingText" || status === "loadingListing";
  const navigating = busy && Boolean(model);
  const isLoading = status === "idle" || (busy && !navigating);
  const paneState = !open ? "closed" : status === "error" ? "error" : isLoading ? "loading" : status === "choosing" ? "blocked" : status === "unsupported" ? "unsupported" : "ready";
  const Renderer = model ? rendererForKind(model.kind) : null;
  const editAccess = editing ? null : textEditAccess(source, state);
  const canGoBack = stack.length > 0;
  const navigationRef = useRef<HTMLDivElement>(null), backFocusPending = useRef(false);

  const directory = model?.kind === "directory";
  const archive = model?.kind === "archive";
  const archiveFolder = state.archiveView?.folder;
  const parentDir = directory
    ? (listing?.parentPath || pathDirname(displayPath))
    : source.capabilities.parentFolders && model && !model.archiveMember ? pathDirname(displayPath) : null;
  const historyItems = useMemo<PathHistoryItem[]>(
    () => stack.slice().reverse().map((frame) => ({
      path: frame.model.resolvedPath,
      label: pathBasename(frame.model.resolvedPath) || undefined,
      isDirectory: frame.model.kind === "directory",
    })),
    [stack],
  );

  const showBack = Boolean(canGoBack || onBack || model?.kind === "directory" || model?.kind === "archive");
  const backButton = showBack ? (
    <ViewerIconButton type="button" onClick={() => { if (canGoBack) { backFocusPending.current = true; onNavigateBack(); } else { onBack?.(); } }} disabled={!canGoBack && !onBack} data-testid="file-preview-back" aria-label={t(strings.documentPreview.back)} title={t(strings.documentPreview.back)}><ArrowLeft className="rtl:rotate-180" /></ViewerIconButton>
  ) : null;

  // Step between files that sit beside this one in the folder it opened from.
  // The controls only appear when the open target has siblings.
  const siblingControls = siblings ? (
    <>
      <ViewerIconButton type="button" data-testid="file-preview-previous" disabled={!siblings.hasPrevious} onClick={() => { onNavigateSibling(-1); }} aria-label={t(strings.viewer.previousFile)} title={t(strings.viewer.previousFile)}><ChevronLeft className="rtl:rotate-180" /></ViewerIconButton>
      <ViewerIconButton type="button" data-testid="file-preview-next" disabled={!siblings.hasNext} onClick={() => { onNavigateSibling(1); }} aria-label={t(strings.viewer.nextFile)} title={t(strings.viewer.nextFile)}><ChevronRight className="rtl:rotate-180" /></ViewerIconButton>
    </>
  ) : null;

  const fileLocation = showPath && displayPath ? (
    <CompactPath path={displayPath} recentFiles={recentFiles} />
  ) : (
    <span className="min-w-0 flex-1 truncate text-sm font-semibold tracking-tight text-fv-text-primary" title={displayPath || basename}>{basename}</span>
  );

  const loadingLocation = (
    <div data-testid="file-preview-location-pill" className="flex min-h-9 min-w-0 flex-1 items-center gap-0.5 rounded-full border border-fv-default bg-fv-surface-input/45 pe-1 ps-1">
      <span aria-hidden="true" className="inline-flex size-7 shrink-0 items-center justify-center text-fv-text-muted/70">
        <Search className="h-3.5 w-3.5" />
      </span>
      <span aria-hidden="true" className="h-3 w-1/2 max-w-40 min-w-16 rounded bg-fv-surface-raised/80 motion-safe:animate-pulse" />
      <span aria-hidden="true" className="size-7 shrink-0" />
    </div>
  );
  const location = isLoading ? loadingLocation : archive ? (
    <div data-testid="file-preview-location-pill" className="flex min-h-9 min-w-0 flex-1 items-center gap-0.5 rounded-full border border-fv-default bg-fv-surface-input/45 pe-1 ps-1">
      <div className="min-w-0 flex-1 overflow-hidden px-1">
        <ArchiveBreadcrumbs folder={archiveFolder ?? ""} onNavigate={onArchiveFolder} />
      </div>
      <PathMenuButton path={displayPath} recentFiles={recentFiles} testId="file-preview-archive-menu" compact />
    </div>
  ) : directory ? (
    <PathPill
      path={displayPath}
      directory
      crumbs={crumbs}
      listing={listing}
      recentFiles={recentFiles}
      history={historyItems}
      parentPath={parentDir && parentDir !== displayPath ? parentDir : null}
      onNavigate={onNavigate}
      pathMenuTestId="file-preview-directory-menu"
    />
  ) : showPath && displayPath ? (
    <PathPill
      path={displayPath}
      directory={false}
      crumbs={crumbs}
      recentFiles={recentFiles}
      history={historyItems}
      parentPath={parentDir}
      onNavigate={onNavigate}
    />
  ) : fileLocation;

  const locationRow = (
    <div
      ref={navigationRef}
      tabIndex={showBack ? -1 : undefined}
      data-testid={showBack ? "file-preview-navigation" : "file-preview-heading"}
      className="flex min-w-0 flex-1 items-center gap-1 outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent"
    >
      {backButton}
      {location}
    </div>
  );

  const actionContext: ViewerActionContext = { path: displayPath, model, text };
  const extraActions = renderHeaderActions?.(actionContext);
  const menuItems = renderMenuItems?.(actionContext);
  const footerContent = renderFooter?.(actionContext);
  const footer = footerContent ? <div className="min-w-0 flex-1" data-testid="file-preview-footer">{footerContent}</div> : null;

  const requestClose = () => { guardDiscard(onClose); };
  const editReturnFocusRef = useRef(false);
  const editButtonRef = useRef<HTMLButtonElement>(null);
  const wasEditingRef = useRef(editing);
  useEffect(() => {
    const wasEditing = wasEditingRef.current;
    wasEditingRef.current = editing;
    if (wasEditing && !editing && editReturnFocusRef.current) {
      editReturnFocusRef.current = false;
      const frame = requestAnimationFrame(() => { editButtonRef.current?.focus(); });
      return () => { cancelAnimationFrame(frame); };
    }
    return undefined;
  }, [editing]);
  useEffect(() => {
    if (!editing || !editState || editState.content === editState.baseline) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ""; };
    window.addEventListener("beforeunload", warn);
    return () => { window.removeEventListener("beforeunload", warn); };
  }, [editing, editState?.content, editState?.baseline]);

  useEffect(() => {
    if (!backFocusPending.current || isLoading || navigating) return;
    backFocusPending.current = false;
    const back = navigationRef.current?.querySelector<HTMLButtonElement>("[data-testid=file-preview-back]");
    if (back && !back.disabled) back.focus(); else navigationRef.current?.focus();
  }, [displayPath, isLoading, navigating, state.archiveView?.folder]);

  const [detailsTarget, setDetailsTarget] = useState<HTMLDivElement | null>(null);
  const fileInfo = useFileViewerHost().fileInfo;
  const showDetails = fileInfo !== "host" && model && status === "ready" && model.kind !== "directory";
  const rendererCopiesSource = model?.kind === "markdown" || model?.kind === "diff" || (model?.kind === "code" && isStructuredPath(displayPath));
  const genericSourceText = rendererCopiesSource ? null : text;
  const showActionsMenu = Boolean(model && (showDetails || menuItems || (showFocusToggle && (onFocus || onRestore))));
  // Download original belongs to the viewer chrome, not any one renderer, so a
  // ZIP listing, a text preview and every other kind share one gated action.
  // It stays bound to the current model across child navigation and while an
  // editor has unsaved changes: it downloads the saved original, never a draft.
  const downloadOriginal = fileInfo !== "host" && model && status !== "choosing" && status !== "error"
    ? <DownloadOriginalAction model={model} />
    : null;
  const actions = editing ? <>{downloadOriginal}{extraActions}</> : <>
    {siblingControls}
    {extraActions}
    {downloadOriginal}
    {editAccess === "read-only" && (
      <span data-testid="file-preview-readonly" title={t(strings.editor.readOnly)} className="inline-flex size-9 shrink-0 items-center justify-center text-fv-text-faint">
        <LockKeyhole className="h-3.5 w-3.5" aria-hidden="true" />
        <span className="sr-only">{t(strings.editor.readOnly)}</span>
      </span>
    )}
    {editAccess === "editable" && (
      <ViewerIconButton
        ref={editButtonRef}
        type="button"
        data-testid="file-preview-edit"
        aria-label={t(strings.editor.editFile)}
        title={t(strings.editor.editFile)}
        onClick={() => { editReturnFocusRef.current = true; onBeginEdit(); }}
      >
        <PencilLine />
      </ViewerIconButton>
    )}
    {showActionsMenu && model && <Popover key={model.previewId} placement="bottom-end">
      <PopoverParts.Trigger asChild>
        <ViewerIconButton aria-label={t(strings.artifactPreview.actions)} title={t(strings.artifactPreview.actions)} data-testid="file-preview-actions">
          <MoreHorizontal />
        </ViewerIconButton>
      </PopoverParts.Trigger>
      <PopoverParts.Content role="dialog" aria-label={t(strings.artifactPreview.actions)} className="fv-viewer w-[min(17rem,calc(100vw-2rem))] space-y-1 p-1.5">
        {showDetails && <PreviewActions menu model={model} text={genericSourceText} copyPath={!showPath && model.kind !== "archive"} />}
        {menuItems}
        {showFocusToggle && (onFocus || onRestore) && (
          <button
            type="button"
            onClick={() => { if (focusMode) onRestore?.(); else onFocus?.(); }}
            className="fv-menu-link flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-start text-sm"
          >
            <span data-testid="file-preview-focus-toggle" className="flex items-center gap-2">
              {focusMode ? <Minimize2 className="h-3.5 w-3.5" /> : <Maximize2 className="h-3.5 w-3.5" />}
              {focusMode ? t(strings.viewer.restoreSplit) : t(strings.viewer.focusViewer)}
            </span>
          </button>
        )}
        <div ref={setDetailsTarget} className="flex flex-col gap-0.5 empty:hidden" />
      </PopoverParts.Content>
    </Popover>}
  </>;

  const content = (
    <FileDetailsTarget.Provider value={detailsTarget}>
      {isLoading && <LoadingPreview />}

      {!isLoading && status === "error" && (
        <div className="h-full overflow-auto px-4 py-4">
          <div className="mx-auto max-w-2xl rounded-xl border border-fv-error-detail/30 bg-fv-error-detail/10 p-4 text-sm text-fv-error-text">
            <div className="mb-2 flex items-center gap-2 font-medium"><AlertTriangle className="h-4 w-4" /><span>{t(strings.viewer.unavailable)}</span></div>
            <p>{error}</p>
            {requestedPath && <p className="mt-2 break-all text-xs text-fv-error-text/80">{t(strings.viewer.requestedPrefix, { path: requestedPath })}</p>}
            <div className="mt-3 flex flex-wrap gap-2">
              {requestedPath && <ViewerButton type="button" variant="secondary" onClick={onReopen} data-testid="file-preview-reopen"><RotateCw className="h-3.5 w-3.5" />{t(strings.viewer.reopen)}</ViewerButton>}
              {model?.canDownload && model.blobHref && <a href={model.blobHref} download={model.basename} data-testid="file-preview-error-download" className={previewTextButtonClass}>{t(strings.viewer.download)}</a>}
              {canGoBack && <ViewerButton type="button" variant="secondary" onClick={onNavigateBack} data-testid="file-preview-error-back"><ArrowLeft className="h-3.5 w-3.5" />{t(strings.viewer.directoryBack)}</ViewerButton>}
            </div>
          </div>
        </div>
      )}

      {!isLoading && status === "choosing" && (
        <div className="h-full overflow-auto px-4 py-6">
          <div className="mx-auto flex w-full max-w-xl flex-col gap-3">
            <div className="flex items-start gap-3">
              <span aria-hidden="true" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-fv-accent/20 bg-fv-accent/10 text-fv-accent">
                <FolderOpen className="h-5 w-5" />
              </span>
              <div className="min-w-0">
                <h3 className="m-0 text-sm font-semibold tracking-tight text-fv-text-primary">{t(strings.viewer.candidatesTitle)}</h3>
                <p className="mt-1 mb-0 text-xs leading-relaxed text-fv-text-muted">{t(strings.viewer.candidatesHint)}</p>
                {requestedPath && <p className="mt-1 mb-0 break-all font-mono text-[11px] text-fv-text-faint" dir="auto">{requestedPath}</p>}
              </div>
            </div>
            <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
              {(state.candidates ?? []).map((candidate) => {
                const name = candidate.basename || pathBasename(candidate.resolvedPath);
                const parent = pathDirname(candidate.resolvedPath) ?? "";
                const folder = candidate.kind === "directory";
                return (
                  <li key={candidate.resolvedPath}>
                    <button
                      type="button"
                      onClick={() => { onChooseCandidate?.(candidate.resolvedPath); }}
                      data-testid="file-preview-candidate"
                      className="group flex w-full min-w-0 items-center gap-3 rounded-xl border border-fv-default bg-fv-surface-raised px-3 py-2.5 text-start outline-none transition hover:border-fv-accent/40 hover:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-fv-accent"
                    >
                      <span aria-hidden="true" className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-fv-surface-input text-fv-text-muted group-hover:text-fv-accent">
                        {folder ? <FolderOpen className="h-4 w-4" /> : <FileText className="h-4 w-4" />}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-sm font-medium text-fv-text-primary" dir="auto">{name}</span>
                        <span className="block truncate font-mono text-[11px] text-fv-text-muted" dir="auto">{parent}</span>
                      </span>
                      <span className="shrink-0 rounded-full border border-fv-default px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-fv-text-faint">{basisLabel(candidate.resolutionBasis)}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        </div>
      )}

      {!isLoading && (status === "ready" || status === "unsupported" || listingRefreshing || navigating) && model && Renderer && (
        <div aria-busy={navigating} className="relative flex h-full min-h-0 flex-col">
          {navigating && <div data-testid="file-preview-progress" aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 z-30 h-0.5 overflow-hidden bg-fv-accent/15"><div className="h-full w-full animate-pulse bg-fv-accent/70 motion-reduce:animate-none" /></div>}
          {state.search && (status === "ready" || listingRefreshing) && (
            <div className="absolute start-2 end-2 top-2 z-20 flex items-center gap-2 rounded-lg border border-fv-default bg-fv-surface-raised px-3 py-1.5 text-xs shadow-lg" data-testid="file-preview-search-banner">
              {state.search.foundPath ? <>
                <Check className="h-4 w-4 shrink-0 text-fv-success" />
                <span className="min-w-0 flex-1 truncate text-fv-text-primary" dir="auto"><span className="font-medium">{state.search.relPath}</span> {t(strings.viewer.searchFound)}</span>
                <ViewerButton type="button" onClick={onOpenFoundMatch} data-testid="file-preview-open-found">{t(strings.viewer.searchOpen)}</ViewerButton>
              </> : <>
                <Search className="h-4 w-4 shrink-0 text-fv-text-muted" />
                <span className="min-w-0 flex-1 truncate text-fv-text-muted" dir="auto">{t(strings.viewer.searchBrowse)} <span className="font-medium text-fv-text-secondary">{state.search.relPath}</span></span>
                <ViewerButton type="button" variant="secondary" onClick={onCancelSearch} data-testid="file-preview-cancel-search">{t(strings.viewer.searchDismiss)}</ViewerButton>
              </>}
            </div>
          )}
          <div className="min-h-0 flex-1 overflow-hidden">
            {editState ? (
              <FileEditor
                key={model.previewId}
                model={model}
                edit={editState}
                onContentChange={onEditContentChange}
                onSave={() => { void onSaveEdit(); }}
                onCancel={onCancelEdit}
                onReload={onReloadEdit}
              />
            ) : (
              <Suspense fallback={<LoadingPreview />}>
                <Renderer parentNavigationInHeader archive={state.archive} archiveView={state.archiveView} onArchiveFolder={onArchiveFolder} onArchiveEntry={onArchiveEntry} onArchiveViewChange={onArchiveViewChange} model={model} text={text} listing={listing} listingRefreshing={listingRefreshing} onReopen={onReopen} onError={onRendererError} onNavigate={onNavigate} onLoadMore={onLoadMore} onListOptionsChange={onListOptionsChange} loadingMore={loadingMore} source={source} anchor={state.anchor} />
              </Suspense>
            )}
          </div>
        </div>
      )}
    </FileDetailsTarget.Provider>
  );

  const discardPrompt = state.discard ?? null;
  const discardDialog = (
    <AlertDialog
      open={Boolean(discardPrompt)}
      title={t(discardPrompt === "reload" ? strings.editor.reloadTitle : strings.editor.discardTitle)}
      description={t(discardPrompt === "reload" ? strings.editor.reloadDescription : strings.editor.discardDescription, { name: basename })}
      cancelLabel={t(discardPrompt === "reload" ? strings.editor.reloadCancel : strings.editor.discardCancel)}
      confirmLabel={t(discardPrompt === "reload" ? strings.editor.reloadConfirm : strings.editor.discardConfirm)}
      destructive={discardPrompt !== "reload"}
      closeLabel={t(discardPrompt === "reload" ? strings.editor.reloadTitle : strings.editor.discardTitle)}
      onCancel={cancelDiscard}
      onConfirm={confirmDiscard}
      testIdPrefix={discardPrompt === "reload" ? "file-editor-reload" : "file-editor-discard"}
    />
  );

  if (presentation === "dock") {
    return (
      <>
      <aside aria-label={basename} data-testid="file-preview-dock" data-fv-viewer data-state={paneState} data-focus-mode={focusMode ? "true" : "false"} className="fv-viewer relative flex h-full min-h-0 min-w-0 flex-col border-s border-fv-default bg-fv-surface-base"
        onKeyDown={(event) => {
          if (!siblings || event.defaultPrevented) return;
          // Image and other media stages swallow their own arrow keys (panning),
          // so a handled event never reaches this handler.
          if (event.key === "ArrowLeft" && siblings.hasPrevious) { event.preventDefault(); onNavigateSibling(-1); }
          else if (event.key === "ArrowRight" && siblings.hasNext) { event.preventDefault(); onNavigateSibling(1); }
        }}>
        {(onResizeStart || resizeValue) && <div
          role="separator"
          aria-orientation="vertical"
          aria-label={t(strings.viewer.resizeViewer)}
          aria-valuemin={resizeValue?.min}
          aria-valuemax={resizeValue?.max}
          aria-valuenow={resizeValue?.now}
          aria-valuetext={resizeValue ? `${resizeValue.now}px` : undefined}
          tabIndex={!focusMode && resizeValue && onResizeByKeyboard ? 0 : -1}
          aria-disabled={focusMode || !resizeValue || !onResizeByKeyboard}
          onPointerDown={onResizeStart}
          onKeyDown={(event) => {
            if (focusMode || !resizeValue || !onResizeByKeyboard) return;
            const direction = event.key === "ArrowRight" || event.key === "ArrowDown" ? 1
              : event.key === "ArrowLeft" || event.key === "ArrowUp" ? -1 : 0;
            if (!direction) return;
            event.preventDefault();
            const step = event.shiftKey ? 96 : 24;
            const width = Math.min(resizeValue.max, Math.max(resizeValue.min, resizeValue.now + direction * step * (dir === "rtl" ? -1 : 1)));
            if (width !== resizeValue.now) onResizeByKeyboard(width);
          }}
          className="absolute -start-1.5 top-0 z-10 h-full w-3 cursor-col-resize touch-none hover:bg-fv-accent/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-fv-accent"
        />}
        <div className="flex min-h-0 flex-1 flex-col">
          <header data-testid="file-preview-header" data-fv-chrome-row="header" className="flex min-h-11 shrink-0 items-center gap-1 border-b border-fv-default bg-fv-surface-raised px-2">
            <h2 data-testid="file-preview-title" className="sr-only">{basename}</h2>
            {locationRow}
            <div data-testid="file-preview-header-actions" className="flex shrink-0 items-center gap-1 ps-1.5">
              {actions}
              <ViewerIconButton onClick={requestClose} data-testid="file-preview-dock-close" aria-label={t(strings.viewer.closeAriaLabel)} title={t(strings.viewer.closeAriaLabel)}><PanelRightOpen /></ViewerIconButton>
            </div>
          </header>
          <div className="min-h-0 flex-1 overflow-hidden">{content}</div>
          {footer && <div className="shrink-0 border-t border-fv-default">{footer}</div>}
        </div>
      </aside>
      {discardDialog}
      </>
    );
  }

  return (
    <>
    <FullPageDrawer
      // Sized to the app's viewport like every overlay. No text entry, so the
      // keyboard never moves it.
      avoidKeyboard
      dismissAffordance="close"
      open={open}
      onClose={requestClose}
      closeLabel={t(strings.viewer.closeAriaLabel)}
      ariaLabel={basename}
      title={<span className="sr-only">{basename}</span>}
      headerExtra={<div data-fv-viewer className="fv-viewer min-w-0">{locationRow}</div>}
      headerActions={actions}
      footer={footer}
      className="fv-viewer"
      panelClassName="fv-drawer-panel"
      testId="messages-file-viewer-panel"
    >
      <div data-fv-viewer className="fv-viewer flex h-full min-h-0 min-w-0 flex-col">{content}</div>
    </FullPageDrawer>
    {discardDialog}
    </>
  );
}


function LoadingPreview() {
  const { t } = useFileViewerText();
  return (
    <div role="status" data-testid="file-preview-loading" className="flex h-full min-h-0 flex-col gap-3 p-4">
      <div className="flex shrink-0 items-center gap-2 text-xs text-fv-text-muted">
        <Loader2 className="h-3.5 w-3.5 animate-spin motion-reduce:animate-none" aria-hidden="true" />
        <span>{t(strings.viewer.loadingPreview)}</span>
      </div>
      <div aria-hidden="true" className="flex min-h-0 flex-1 flex-col gap-2.5">
        <div className="h-5 w-2/5 rounded-md bg-fv-surface-raised motion-safe:animate-pulse" />
        <div className="h-3 w-11/12 rounded bg-fv-surface-raised/75 motion-safe:animate-pulse" />
        <div className="h-3 w-full rounded bg-fv-surface-raised/75 motion-safe:animate-pulse" />
        <div className="h-3 w-4/5 rounded bg-fv-surface-raised/75 motion-safe:animate-pulse" />
        <div className="mt-2 h-28 w-full rounded-lg bg-fv-surface-raised/55 motion-safe:animate-pulse" />
        <div className="h-3 w-10/12 rounded bg-fv-surface-raised/75 motion-safe:animate-pulse" />
        <div className="h-3 w-2/3 rounded bg-fv-surface-raised/75 motion-safe:animate-pulse" />
      </div>
    </div>
  );
}

export { PreviewBreadcrumbs } from "./ViewerLocation.js";
export type { RecentViewerFile } from "./ViewerLocation.js";
