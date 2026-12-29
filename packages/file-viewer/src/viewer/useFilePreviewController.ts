import { useCallback, useLayoutEffect, useRef, useState } from "react";

import { useFileViewerHost } from "../i18n/context.js";
import { useFileViewerText } from "../i18n/context.js";
import { strings } from "../i18n/strings.js";
import { splitHtmlFileReference } from "../lib/fileReferences.js";
import { readViewPreference, VIEW_PREFERENCE_KEYS } from "../lib/viewPreferences.js";
import { archiveStatusKey } from "../preview/archiveData.js";
import { DEFAULT_ARCHIVE_VIEW, type ArchiveView } from "../preview/types.js";
import {
  supportsArchives,
  type ArchiveSource,
  type DirectorySort,
  type PreviewListing,
  type PreviewModel,
  type PreviewSource,
  type PreviewSourceContext,
  type PreviewWriteFailureCode,
} from "../source/types.js";
import { IDLE_PREVIEW_STATE, type PreviewFrame, type PreviewSearch, type PreviewState } from "./state.js";
import { basename as pathBasename, joinPath } from "../lib/paths.js";

// MAX_STACK_DEPTH bounds the navigation history. A long walk keeps working;
// the oldest frame is dropped rather than growing without limit.
const MAX_STACK_DEPTH = 32;

const DEFAULT_SORT: DirectorySort = "dirs_first_name";

function isDirectorySort(value: unknown): value is DirectorySort {
  return value === "dirs_first_name" || value === "name" || value === "size_desc" || value === "mtime_desc";
}

function persistedDirectoryView(preferences: Parameters<typeof readViewPreference>[0], fallback?: Pick<PreviewListing, "sort" | "showHidden">) {
  const sort = readViewPreference(preferences, VIEW_PREFERENCE_KEYS.directorySort, fallback?.sort ?? DEFAULT_SORT, isDirectorySort);
  const showHidden = readViewPreference(preferences, VIEW_PREFERENCE_KEYS.directoryShowHidden, fallback?.showHidden ?? false, (value): value is boolean => typeof value === "boolean");
  return { sort, showHidden };
}

function rememberedArchiveView(preferences: Parameters<typeof readViewPreference>[0], view = DEFAULT_ARCHIVE_VIEW): ArchiveView {
  const sort = readViewPreference(preferences, VIEW_PREFERENCE_KEYS.archiveSort, view.sort, (value): value is ArchiveView["sort"] => value === "name" || value === "size");
  const showHidden = readViewPreference(preferences, VIEW_PREFERENCE_KEYS.archiveShowHidden, view.showHidden, (value): value is boolean => typeof value === "boolean");
  return sort === view.sort && showHidden === view.showHidden ? view : { ...view, sort, showHidden, page: 1 };
}

function hasUnsavedChanges(state: PreviewState): boolean {
  return Boolean(state.edit && state.edit.content !== state.edit.baseline);
}

function writeFailureCode(err: unknown): PreviewWriteFailureCode | "unknown" {
  if (err && typeof err === "object" && "code" in err) {
    const code = (err as { code?: unknown }).code;
    if (code === "conflict" || code === "permission" || code === "not_found" || code === "too_large" || code === "invalid" || code === "unsupported") return code;
  }
  return "unknown";
}

function canEditModel(source: PreviewSource, model: PreviewModel | null, text: PreviewState["text"]): boolean {
  return Boolean(source.capabilities.edit && source.writeText && model?.canEdit && text && !text.truncated && model.kind !== "directory" && model.kind !== "archive" && !model.archiveMember);
}

// useFilePreviewController owns the file-preview viewer's state machine over a
// PreviewSource. It is the single seam a host calls to open a path; the viewer
// component only renders the returned state.
//
// Every async landing is guarded by a request id. A navigation issued while a
// resolve, a text fetch, or a page fetch is in flight invalidates that
// response rather than letting it land in the wrong frame — which is what
// makes directory walking safe to drive from rapid clicks.
export interface OpenPreviewOptions {
  /**
   * A heading to scroll to once the document is open, by GitHub-style slug
   * (`plan`, `plan-1` for a second "Plan"). Applies to Markdown and Word
   * documents, or a URL fragment for an HTML preview.
   */
  anchor?: string;
}

export function useFilePreviewController(source: PreviewSource) {
  const { t } = useFileViewerText();
  const { viewPreferences } = useFileViewerHost();
  const viewPreferencesRef = useRef(viewPreferences);
  viewPreferencesRef.current = viewPreferences;
  // Callbacks read the latest source through a ref so a host may build a new
  // source object per render; only a different scope resets the viewer.
  const sourceRef = useRef(source);
  sourceRef.current = source;
  const scope = source.scope;
  const [state, setState] = useState<PreviewState>(IDLE_PREVIEW_STATE);
  const reqIdRef = useRef(0);
  const requestAbortRef = useRef<AbortController | null>(null);
  const editSaveSeqRef = useRef(0);
  const pendingDiscardRef = useRef<(() => void | Promise<void>) | null>(null);

  const cancelRequest = useCallback(() => { requestAbortRef.current?.abort(); reqIdRef.current++; }, []);
  const initialScopeRef = useRef(scope);

  // A host can keep the viewer mounted while the thing it browses changes (a
  // pane repinned to another session, another decision opened). Reset when the
  // scope changes so a previous scope's preview can never flash in the next.
  // The initial mount is left alone: a host opening a request synchronously
  // (layout effect) must not have that request wiped by a passive reset.
  useLayoutEffect(() => {
    if (initialScopeRef.current === scope) return;
    initialScopeRef.current = scope;
    requestAbortRef.current?.abort();
    reqIdRef.current++;
    stateRef.current = IDLE_PREVIEW_STATE;
    setState(IDLE_PREVIEW_STATE);
    return cancelRequest;
  }, [scope, cancelRequest]);

  // stateRef mirrors the latest state so event handlers can read it without
  // doing work inside a setState updater — updaters must stay pure, since
  // React may invoke them more than once for a single update.
  const stateRef = useRef<PreviewState>(IDLE_PREVIEW_STATE);
  const apply = useCallback((next: PreviewState | ((prev: PreviewState) => PreviewState)) => {
    const value = typeof next === "function" ? next(stateRef.current) : next;
    stateRef.current = value;
    setState(value);
  }, []);

  const messageFromError = useCallback(
    (err: unknown): string => {
      if (err instanceof Error && err.message) return err.message;
      return t(strings.viewer.openFailed);
    },
    [t],
  );

  // probeMatch asks whether `dir` contains the relative path the user is trying
  // to locate, returning the resolved absolute path when it does. It drives the
  // "Found <relpath> → Open" affordance as the operator browses folders.
  const probeMatch = useCallback(
    async (dir: string, relPath: string): Promise<string | null> => {
      const joined = `${dir.replace(/\/+$/, "")}/${relPath.replace(/^[.]?\/+/, "")}`;
      try {
        const result = await sourceRef.current.resolve(joined);
        return result.outcome === "resolved" ? result.model.resolvedPath : null;
      } catch {
        return null;
      }
    },
    [],
  );

  // load resolves `path` and fetches whatever its kind needs. `stack` is the
  // history the new target should sit on top of, so the same routine serves a
  // fresh open (empty stack), a navigation (current frame pushed), and a Back
  // that had to re-resolve (frame popped).
  const load = useCallback(
    async (
      path: string,
      stack: PreviewFrame[],
      { context, listOptions, archiveSource, archiveView, searchCtx, anchor }: {
        context?: PreviewSourceContext;
        listOptions?: { sort: DirectorySort; showHidden: boolean };
        archiveSource?: ArchiveSource;
        archiveView?: ArchiveView;
        searchCtx?: { relPath: string } | null;
        anchor?: string;
      } = {},
    ) => {
      requestAbortRef.current?.abort();
      const request = new AbortController();
      requestAbortRef.current = request;
      const reqId = ++reqIdRef.current;
      // Keep the previous preview on screen while the next one resolves.
      // Dropping it here unmounts the renderer and collapses the whole pane to
      // a spinner, which is what made walking a folder tree jitter: toolbar,
      // column header, scroll position and measured width all disappeared and
      // came back a frame later. The shell shows a quiet progress bar instead
      // and swaps content atomically when the new listing/text is ready.
      const previous = stateRef.current;
      const keepPrevious = previous.open && previous.model !== null;
      apply({
        ...IDLE_PREVIEW_STATE,
        status: "resolving",
        open: true,
        requestedPath: path,
        stack, archiveSource, archiveView, anchor,
        ...(keepPrevious ? {
          model: previous.model,
          text: previous.text,
          listing: previous.listing,
          archive: previous.archive,
        } : {}),
      });

      const src = sourceRef.current;
      let resolvedModel: PreviewModel | null = null;
      try {
        let model: PreviewModel;
        if (archiveSource) {
          if (!supportsArchives(src)) throw new Error(t(strings.viewer.openFailed));
          const opened = await src.openArchiveEntry(archiveSource, request.signal);
          if (!opened.target) throw new Error(t(archiveStatusKey(opened.status)));
          model = opened.target;
        } else {
          let outcome = await src.resolve(path, { context, signal: request.signal });
          if (reqId !== reqIdRef.current) return;
          // Without the locate capability an ambiguous match opens its first
          // candidate and an unresolved path is simply unavailable.
          if (outcome.outcome === "ambiguous" && (searchCtx || !src.capabilities.locate) && outcome.candidates[0]) {
            outcome = await src.resolve(outcome.candidates[0].resolvedPath, { context, signal: request.signal });
            if (reqId !== reqIdRef.current) return;
          }
          if (outcome.outcome === "unresolved") {
            // A relative path that matched nowhere: drop into a folder browser
            // rooted at a base directory (prefer the project root) so the
            // operator can navigate to where the file actually lives.
            const bases = outcome.searchBases;
            const base = !searchCtx && src.capabilities.locate ? (bases.find((b) => b.resolutionBasis === "project_root") ?? bases[0]) : undefined;
            if (!base) {
              apply((s) => ({ ...s, status: "error", error: t(strings.viewer.openFailed) }));
              return;
            }
            void load(base.resolvedPath, [], { listOptions, searchCtx: { relPath: outcome.inputPath }, anchor });
            return;
          }
          if (outcome.outcome === "ambiguous") {
            // Several bases can name the same folder (a terminal at the repo
            // root matches both cwd and project root). Sources are expected to
            // dedupe, but a host may not: collapse identical targets before
            // asking the person to choose between what is really one file.
            const ambiguous = outcome;
            const unique = ambiguous.candidates.filter((candidate, index) =>
              ambiguous.candidates.findIndex((other) => other.resolvedPath === candidate.resolvedPath) === index);
            if (unique.length === 1 && unique[0]) {
              outcome = await src.resolve(unique[0].resolvedPath, { context, signal: request.signal });
              if (reqId !== reqIdRef.current) return;
              if (outcome.outcome === "ambiguous") {
                // A source that always reports several bases; keep the picker
                // rather than looping through resolve forever.
                apply((s) => ({ ...s, status: "choosing", candidates: unique, search: null }));
                return;
              }
            } else {
              // A relative path that matched more than one location: let the
              // user choose rather than silently picking the first.
              apply((s) => ({ ...s, status: "choosing", candidates: unique, search: null }));
              return;
            }
          }
          if (outcome.outcome !== "resolved") {
            apply((s) => ({ ...s, status: "error", error: t(strings.viewer.openFailed) }));
            return;
          }
          model = outcome.model;
        }
        if (reqId !== reqIdRef.current) return;
        resolvedModel = model;

        if (model.kind === "archive") {
          // A source that cannot open archives leaves them download-only.
          if (!supportsArchives(src)) {
            apply((s) => ({ ...s, status: "unsupported", model: { ...model, kind: "unsupported" } }));
            return;
          }
          apply(s => ({ ...s, status: "loadingListing" }));
          const archive = await src.listArchive(model, request.signal);
          if (reqId !== reqIdRef.current) return;
          apply(s => ({ ...s, status: "ready", model, archive, archiveView: rememberedArchiveView(viewPreferencesRef.current, archiveView) }));
          return;
        }
        if (model.listingAvailable) {
          apply((s) => ({ ...s, status: "loadingListing" }));
          const remembered = persistedDirectoryView(viewPreferencesRef.current);
          const sort = listOptions?.sort ?? remembered.sort;
          const showHidden = listOptions?.showHidden ?? remembered.showHidden;
          const listing = await src.listDirectory(model, { sort, showHidden, signal: request.signal });
          if (reqId !== reqIdRef.current) return;
          let search: PreviewSearch | null = null;
          if (searchCtx) {
            const foundPath = await probeMatch(model.resolvedPath, searchCtx.relPath);
            if (reqId !== reqIdRef.current) return;
            search = { relPath: searchCtx.relPath, foundPath };
          }
          apply((s) => ({ ...s, status: "ready", model, listing, search }));
          return;
        }

        if (!model.canPreview && !model.textContentAvailable) {
          // Resolvable but no dedicated renderer — show metadata + download.
          apply((s) => ({ ...s, status: "unsupported", model }));
          return;
        }

        if (model.textContentAvailable) {
          apply((s) => ({ ...s, status: "loadingText" }));
          const text = await src.readText(model, request.signal);
          if (reqId !== reqIdRef.current) return;
          apply((s) => ({ ...s, status: "ready", model, text }));
          return;
        }

        // Blob-rendered kind (svg/image/pdf/audio/video) — bytes load lazily in
        // the renderer via model.blobHref.
        apply((s) => ({
          ...s,
          status: model.canPreview ? "ready" : "unsupported",
          model,
          text: null,
        }));
      } catch (err) {
        if (reqId !== reqIdRef.current) return;
        // Keep the target that did resolve so the error card can still offer
        // the original download when only the listing/text fetch failed.
        apply((s) => ({ ...s, status: "error", error: messageFromError(err), model: resolvedModel }));
      }
    },
    [apply, messageFromError, probeMatch, t],
  );

  // guardThen runs an action immediately unless the editor has unsaved
  // changes. A dirty edit stores the action and surfaces one discard prompt in
  // the viewer; confirming clears the edit and runs the action, cancelling
  // leaves both the editor and its draft untouched.
  const guardThen = useCallback(
    (action: () => void | Promise<void>, kind: "discard" | "reload" = "discard"): void | Promise<void> => {
      if (hasUnsavedChanges(stateRef.current)) {
        pendingDiscardRef.current = () => {
          editSaveSeqRef.current++;
          return action();
        };
        apply((s) => ({ ...s, discard: kind }));
        return;
      }
      return action();
    },
    [apply],
  );

  const confirmDiscard = useCallback(() => {
    const action = pendingDiscardRef.current;
    pendingDiscardRef.current = null;
    editSaveSeqRef.current++;
    apply((s) => ({ ...s, edit: null, discard: null }));
    void action?.();
  }, [apply]);

  const cancelDiscard = useCallback(() => {
    pendingDiscardRef.current = null;
    apply((s) => ({ ...s, discard: null }));
  }, [apply]);

  const beginEdit = useCallback(() => {
    const current = stateRef.current;
    if (current.edit || current.status !== "ready") return;
    if (!canEditModel(sourceRef.current, current.model, current.text) || !current.text) return;
    editSaveSeqRef.current++;
    const content = current.text.content;
    apply((s) => ({
      ...s,
      discard: null,
      edit: {
        content,
        baseline: content,
        revision: current.text?.revision ?? "",
        saving: false,
        error: null,
        errorCode: null,
        savedAt: null,
      },
    }));
  }, [apply]);

  const setEditContent = useCallback((content: string) => {
    apply((s) => s.edit ? { ...s, edit: { ...s.edit, content, savedAt: null } } : s);
  }, [apply]);

  const saveEdit = useCallback(async (): Promise<boolean> => {
    const current = stateRef.current;
    const edit = current.edit;
    const model = current.model;
    const src = sourceRef.current;
    if (!edit || !model || !src.writeText || edit.saving) return false;
    if (edit.content === edit.baseline) return true;
    const seq = ++editSaveSeqRef.current;
    apply((s) => s.edit ? { ...s, edit: { ...s.edit, saving: true, error: null, errorCode: null } } : s);
    try {
      const result = await src.writeText(model, edit.content, { expectedRevision: edit.revision });
      if (seq !== editSaveSeqRef.current) return false;
      apply((s) => {
        if (!s.edit || !s.model) return s;
        const savedContent = s.edit.content;
        return {
          ...s,
          model: {
            ...s.model,
            resolvedPath: result.resolvedPath || s.model.resolvedPath,
            mimeType: result.mimeType || s.model.mimeType,
            sizeBytes: result.sizeBytes,
            canEdit: true,
          },
          text: s.text ? {
            ...s.text,
            resolvedPath: result.resolvedPath || s.text.resolvedPath,
            kind: result.kind ?? s.text.kind,
            mimeType: result.mimeType || s.text.mimeType,
            content: savedContent,
            truncated: false,
            revision: result.revision,
          } : s.text,
          edit: {
            ...s.edit,
            content: savedContent,
            baseline: savedContent,
            revision: result.revision,
            saving: false,
            error: null,
            errorCode: null,
            savedAt: Date.now(),
          },
        };
      });
      return true;
    } catch (err) {
      if (seq !== editSaveSeqRef.current) return false;
      const errorCode = writeFailureCode(err);
      const message = errorCode === "conflict" ? t(strings.editor.saveConflict)
        : errorCode === "permission" ? t(strings.editor.savePermission)
        : errorCode === "not_found" ? t(strings.editor.saveNotFound)
        : errorCode === "too_large" ? t(strings.editor.saveTooLarge)
        : errorCode === "invalid" ? t(strings.editor.saveInvalid)
        : errorCode === "unsupported" ? t(strings.editor.saveUnsupported)
        : err instanceof Error && err.message ? err.message : t(strings.editor.saveFailed);
      apply((s) => s.edit ? { ...s, edit: { ...s.edit, saving: false, error: message, errorCode } } : s);
      return false;
    }
  }, [apply, t]);

  const clearEdit = useCallback(() => {
    editSaveSeqRef.current++;
    apply((s) => ({ ...s, edit: null, discard: null }));
  }, [apply]);

  const cancelEdit = useCallback(() => {
    guardThen(clearEdit);
  }, [clearEdit, guardThen]);

  const reloadEditNow = useCallback(async () => {
    const current = stateRef.current;
    if (!current.requestedPath) return;
    const path = current.requestedPath;
    const stack = current.stack;
    const anchor = current.anchor;
    editSaveSeqRef.current++;
    apply((s) => ({ ...s, edit: null, discard: null }));
    await load(path, stack, { anchor });
    const after = stateRef.current;
    if (after.status !== "ready" || !canEditModel(sourceRef.current, after.model, after.text) || !after.model || !after.text) return;
    const content = after.text.content;
    editSaveSeqRef.current++;
    apply((s) => ({
      ...s,
      edit: {
        content,
        baseline: content,
        revision: after.text?.revision ?? "",
        saving: false,
        error: null,
        errorCode: null,
        savedAt: null,
      },
    }));
  }, [apply, load]);

  const reloadEdit = useCallback(() => {
    guardThen(() => reloadEditNow(), "reload");
  }, [guardThen, reloadEditNow]);

  // openPreview starts a fresh viewing session from a message link or chip,
  // optionally scrolled to a heading.
  // It clears any navigation history: the new target is the new root.
  const openPreview = useCallback(
    (path: string, source?: PreviewSourceContext, options?: OpenPreviewOptions) => {
      const target = source === "message_link" ? splitHtmlFileReference(path) : { path };
      return guardThen(() => load(target.path, [], { context: source, anchor: options?.anchor ?? target.anchor })) as Promise<void>;
    },
    [guardThen, load],
  );

  // navigateTo opens a path from inside the viewer (a directory row, or a
  // breadcrumb segment), pushing the current target onto the history.
  const navigateTo = useCallback(
    (path: string) => {
      void guardThen(() => {
        const current = stateRef.current;
        const frame = frameFrom(current);
        const stack = frame ? [...current.stack, frame].slice(-MAX_STACK_DEPTH) : current.stack;
        const searchCtx = current.search ? { relPath: current.search.relPath } : null;
        const target = splitHtmlFileReference(path);
        return load(target.path, stack, { searchCtx, anchor: searchCtx ? current.anchor : target.anchor });
      });
    },
    [guardThen, load],
  );

  // chooseCandidate opens one of the ambiguous matches the picker offered.
  const chooseCandidate = useCallback((path: string) => { void guardThen(() => load(path, [], { anchor: stateRef.current.anchor })); }, [guardThen, load]);

  // openFoundMatch opens the file located during a folder-browse search.
  const openFoundMatch = useCallback(() => {
    if (!stateRef.current.search?.foundPath) return;
    void guardThen(() => {
      const found = stateRef.current.search?.foundPath;
      if (found) return load(found, [], { anchor: stateRef.current.anchor });
    });
  }, [guardThen, load]);

  // cancelSearch keeps the folder browser open but dismisses the locate banner.
  const cancelSearch = useCallback(() => { apply((s) => ({ ...s, search: null })); }, [apply]);

  // navigateBack pops one frame. The restored frame is reused as-is while its
  // preview id is still live; once expired the path is re-resolved so Back
  // never lands on a dead blob href or a stale listing token.
  const navigateBack = useCallback(() => {
    void guardThen(() => {
      const current = stateRef.current;
      const previous = current.stack[current.stack.length - 1];
      if (!previous) return;
      const stack = current.stack.slice(0, -1);

      const listOptions = previous.listing ? persistedDirectoryView(viewPreferencesRef.current, previous.listing) : undefined;
      if (isExpired(previous.model) || (previous.listing && listOptions &&
        (previous.listing.sort !== listOptions.sort || previous.listing.showHidden !== listOptions.showHidden))) {
        return load(previous.requestedPath, stack, { ...previous, listOptions });
      }

      requestAbortRef.current?.abort();
      // Invalidate anything still in flight so it cannot land on the frame we
      // are restoring.
      reqIdRef.current++;
      apply({
        status: "ready",
        open: true,
        requestedPath: previous.requestedPath,
        anchor: previous.anchor,
        model: previous.model,
        text: previous.text,
        listing: previous.listing,
        archive: previous.archive,
        archiveView: previous.archiveView && rememberedArchiveView(viewPreferencesRef.current, previous.archiveView),
        archiveSource: previous.archiveSource,
        error: null,
        loadingMore: false,
        stack,
      });
    });
  }, [apply, guardThen, load]);

  // loadMore appends the next page of the open directory. It carries the
  // request id so a page that lands after the user has navigated away is
  // discarded instead of being appended to a different directory.
  const loadMore = useCallback(() => {
    const current = stateRef.current;
    if (current.loadingMore || !current.model || !current.listing) return;
    if (!current.listing.nextPageToken) return;

    const reqId = reqIdRef.current;
    const model = current.model;
    const listing = current.listing;
    apply((s) => ({ ...s, loadingMore: true }));

    void (async () => {
      try {
        const page = await sourceRef.current.listDirectory(model, {
          sort: listing.sort,
          showHidden: listing.showHidden,
          pageToken: listing.nextPageToken,
        });
        if (reqId !== reqIdRef.current) return;
        apply((s) =>
          s.listing
            ? {
              ...s,
              loadingMore: false,
              listing: { ...page, entries: [...s.listing.entries, ...page.entries] },
            }
            : { ...s, loadingMore: false },
        );
      } catch (err) {
        if (reqId !== reqIdRef.current) return;
        apply((s) => ({ ...s, loadingMore: false, status: "error", error: messageFromError(err) }));
      }
    })();
  }, [apply, messageFromError]);

  // setListOptions re-lists the open directory from page one. Sort and filter
  // changes cannot be applied to an in-progress paged read — the server binds
  // both into its continuation token — so this always restarts the listing.
  const setListOptions = useCallback(
    (options: { sort?: DirectorySort; showHidden?: boolean; }) => {
      const current = stateRef.current;
      if (!current.model || !current.listing) return;

      const reqId = ++reqIdRef.current;
      const model = current.model;
      const sort = options.sort ?? current.listing.sort;
      const showHidden = options.showHidden ?? current.listing.showHidden;
      // Clear loadingMore: a page fetch in flight right now will be discarded
      // by the request-id guard and never gets to clear the flag itself, which
      // would leave "Load more" disabled for good.
      apply((s) => ({ ...s, status: "loadingListing", loadingMore: false }));

      void (async () => {
        try {
          const listing = await sourceRef.current.listDirectory(model, { sort, showHidden });
          if (reqId !== reqIdRef.current) return;
          apply((s) => ({ ...s, status: "ready", listing }));
        } catch (err) {
          if (reqId !== reqIdRef.current) return;
          apply((s) => ({ ...s, status: "error", error: messageFromError(err) }));
        }
      })();
    },
    [apply, messageFromError],
  );

  // reopen re-runs the current target, preserving the history beneath it and
  // the directory's ordering. It is the recovery action for both an error card
  // and the "directory changed" notice.
  const reopen = useCallback(() => {
    void guardThen(() => {
      const current = stateRef.current;
      if (!current.requestedPath) return;
      return load(current.requestedPath, current.stack, { ...current, listOptions: listOptionsOf(current.listing) });
    });
  }, [guardThen, load]);


  const navigateArchiveFolder = useCallback((folder: string) => {
    void guardThen(() => {
      const current = stateRef.current, frame = frameFrom(current);
      if (!frame || !current.archive || !current.archiveView || current.archiveView.folder === folder) return;
      reqIdRef.current++;
      apply({ ...current, archiveView: { ...current.archiveView, folder, query: "", page: 1 }, stack: [...current.stack, frame].slice(-MAX_STACK_DEPTH) });
    });
  }, [apply, guardThen]);
  const navigateArchiveEntry = useCallback((entry: { id: string; name: string; }) => {
    void guardThen(() => {
      const current = stateRef.current, frame = frameFrom(current);
      if (!frame || !current.model || !current.archive) return;
      return load(`${current.model.resolvedPath}!/${entry.name}`, [...current.stack, frame].slice(-MAX_STACK_DEPTH), {
        archiveSource: { previewId: current.model.previewId, entryId: entry.id },
      });
    });
  }, [guardThen, load]);
  const setArchiveView = useCallback((view: Partial<ArchiveView>) => {
    apply(current => current.archiveView ? { ...current, archiveView: { ...current.archiveView, ...view } } : current);
  }, [apply]);

  const reportError = useCallback(
    (message: string) => {
      apply((s) => ({ ...s, status: "error", error: message }));
    },
    [apply],
  );

  const close = useCallback(() => {
    void guardThen(() => {
      requestAbortRef.current?.abort();
      reqIdRef.current++;
      apply(IDLE_PREVIEW_STATE);
    });
  }, [apply, guardThen]);

  // navigateSibling steps to the previous or next file that sits beside the
  // open target in the folder it was opened from. The history is untouched, so
  // Back still returns to that folder.
  const navigateSibling = useCallback((direction: -1 | 1) => {
    void guardThen(() => {
      const current = stateRef.current;
      const found = siblingFiles(current);
      if (!found) return;
      const target = found.files[found.index + direction];
      if (!target) return;
      return load(target, current.stack, {});
    });
  }, [guardThen, load]);

  const sibling = siblingFiles(state);
  const siblings = sibling ? { hasPrevious: sibling.index > 0, hasNext: sibling.index < sibling.files.length - 1 } : null;

  return {
    state,
    openPreview,
    navigateArchiveFolder, navigateArchiveEntry, setArchiveView,
    navigateTo,
    navigateBack,
    navigateSibling,
    siblings,
    loadMore,
    setListOptions,
    reopen,
    reportError,
    close,
    chooseCandidate,
    openFoundMatch,
    cancelSearch,
    guardDiscard: guardThen,
    beginEdit,
    setEditContent,
    saveEdit,
    cancelEdit,
    reloadEdit,
    confirmDiscard,
    cancelDiscard,
  };
}

// siblingFiles lists the previewable files in the folder the current target was
// opened from, with the current file's index, so the viewer can step through
// them. It returns null unless there is a directory frame beneath the open file.
function siblingFiles(state: PreviewState): { files: string[]; index: number } | null {
  const model = state.model;
  if (!model || model.kind === "directory" || model.kind === "archive" || model.archiveMember) return null;
  const frame = state.stack[state.stack.length - 1];
  if (!frame || frame.model.kind !== "directory" || !frame.listing) return null;
  const base = pathBasename(model.resolvedPath);
  const files = frame.listing.entries
    .filter((entry) => entry.canPreview && entry.entryType !== "directory" && entry.kind !== "directory")
    .map((entry) => joinPath(frame.model.resolvedPath, entry.name));
  const index = files.findIndex((path) => pathBasename(path) === base);
  return index >= 0 ? { files, index } : null;
}

// frameFrom snapshots the current target as a history frame, or null when
// there is nothing worth returning to (an unresolved or errored view).
function frameFrom(state: PreviewState): PreviewFrame | null {
  if (!state.model || !state.requestedPath) return null;
  if (state.status !== "ready" && state.status !== "unsupported" && !(state.status === "loadingListing" && state.listing)) return null;
  return {
    requestedPath: state.requestedPath,
    anchor: state.anchor,
    model: state.model,
    text: state.text,
    listing: state.listing,
    archive: state.archive, archiveView: state.archiveView, archiveSource: state.archiveSource,
  };
}

// listOptionsOf carries a directory's ordering across a reload so reopening
// does not silently reset the view the operator chose.
function listOptionsOf(
  listing: PreviewListing | null,
): { sort: DirectorySort; showHidden: boolean; } | undefined {
  return listing ? { sort: listing.sort, showHidden: listing.showHidden } : undefined;
}

// isExpired reports whether a preview id has outlived its server-side TTL, in
// which case every handle it issued (blob href, listing token) is dead too.
function isExpired(model: PreviewModel): boolean {
  return model.expiresMs > 0 && model.expiresMs <= Date.now();
}
export type FilePreviewController = ReturnType<typeof useFilePreviewController>;
