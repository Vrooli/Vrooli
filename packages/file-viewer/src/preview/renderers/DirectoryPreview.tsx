import type { TranslateParams } from "../../i18n/translate.js";
import { useCallback, useDeferredValue, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { useResizeObserver } from "@vrooli/react-component-library/useResizeObserver";
import { EmptyState as RclEmptyState } from "@vrooli/react-component-library/EmptyState/1";
import {
  AlertTriangle,
  ArrowUp,
  Boxes,
  Check,
  BookOpen,
  ChevronRight,
  Eye,
  ScanEye,
  File as FileIcon,
  FileCode,
  FileImage,
  FileText,
  FileVideo,
  Folder,
  Link2,
  Link2Off,
  Loader2,
  Music,
  Presentation,
  Search,
  Table,
  Type,
  Database,
  X,
} from "lucide-react";
import { ArtifactFrame, InspectionOptions, InspectionSetting, PreviewLoading, previewSelectClass, previewTextButtonClass } from "./ArtifactChrome.js";
import { ViewerIconButton, viewerSelectClass, viewerSearchFieldClass } from "./ViewerControls.js";
import { useFileViewerHost, useFileViewerText } from "../../i18n/context.js";

import { strings } from "../../i18n/strings.js";
import { cn } from "../../lib/classnames.js";
import { joinPath } from "../../lib/paths.js";
import { writeViewPreference, VIEW_PREFERENCE_KEYS } from "../../lib/viewPreferences.js";
import { formatBytes, formatFileTimestamp, type FormattedFileTimestamp } from "../format.js";
import { PreviewNotice } from "./shared.js";
import { supportsThumbnails, type DirectoryEntry, type DirectorySort, type PreviewKind } from "../../source/types.js";
import type { DirectorySelection, PreviewRendererProps } from "../types.js";

// SORT_OPTIONS is the ordering control. The two name sorts always work; the
// size and date sorts may be downgraded by the server on a large directory,
// which the toolbar reports rather than silently misrepresenting the order.
// `as const satisfies` keeps each label's literal key type — the string
// registry is a typed union, so widening to `string` would break t().
const SORT_OPTIONS = [
  { value: "dirs_first_name", label: strings.viewer.directorySortDirsFirst },
  { value: "name", label: strings.viewer.directorySortName },
  { value: "size_desc", label: strings.viewer.directorySortSize },
  { value: "mtime_desc", label: strings.viewer.directorySortMtime },
] as const satisfies ReadonlyArray<{ value: DirectorySort; label: string }>;

// DirectoryPreview renders a directory as a navigable list. Every clickable
// row calls the same onNavigate — files and directories alike — so the row has
// no branch: the controller resolves the path and the resulting kind decides
// which renderer appears next.
export function DirectoryPreview(props: PreviewRendererProps) { return <FolderBrowser {...props} />; }
function FolderBrowser({ model, listing, onNavigate, onLoadMore, onListOptionsChange, loadingMore, listingRefreshing = false, selection, source }: PreviewRendererProps) {
  const { t, locale } = useFileViewerText(), c = strings.documentPreview;
  const { viewPreferences } = useFileViewerHost();
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);
  const filtering = query !== deferredQuery;
  // Relative labels stay honest while a folder sits open; one minute is the
  // smallest unit the labels print.
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => { const timer = window.setInterval(() => { setNow(Date.now()); }, 60_000); return () => { window.clearInterval(timer); }; }, []);
  const listRef = useRef<HTMLUListElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const { ref, rect } = useResizeObserver<HTMLDivElement>(), wide = (rect?.width ?? 0) >= 640;
  const entries = useMemo(() => listing?.entries ?? [], [listing?.entries]);
  const filtered = useMemo(() => {
    const needle = deferredQuery.trim().toLowerCase();
    return needle ? entries.filter(entry => entry.name.toLowerCase().includes(needle)) : entries;
  }, [entries, deferredQuery]);
  // A folder change is a new place: clear the local filter and start at the
  // top. The component itself stays mounted (no preview-id key) so the layout
  // and measured width survive navigation instead of flashing a spinner.
  const resolvedPath = listing?.resolvedPath ?? model.resolvedPath;
  useEffect(() => {
    setQuery("");
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
  }, [resolvedPath]);
  // One formatted timestamp per entry per minute, not per render.
  const modifiedTimes = useMemo(
    () => new Map(entries.map((entry) => [entry.name, formatFileTimestamp(entry.mtimeMs, locale, now)])),
    [entries, locale, now],
  );
  // One change path for every ordering/filter control, so the option a person
  // picked is written through even when the request later fails.
  const changeOptions = useCallback((options: { sort?: DirectorySort; showHidden?: boolean }) => {
    if (options.sort) writeViewPreference(viewPreferences, VIEW_PREFERENCE_KEYS.directorySort, options.sort);
    if (options.showHidden !== undefined) writeViewPreference(viewPreferences, VIEW_PREFERENCE_KEYS.directoryShowHidden, options.showHidden);
    onListOptionsChange(options);
  }, [onListOptionsChange, viewPreferences]);
  // Rows are one roving group. Arrow keys move between them, Home/End jump to
  // the ends, and Enter opens. Pick mode adds its checkbox to the same group,
  // so an arrow key pressed on a checkbox moves to a neighbour instead of
  // jumping back to the first row.
  const moveRowFocus = useCallback((event: ReactKeyboardEvent<HTMLUListElement>) => {
    const rows = Array.from(listRef.current?.querySelectorAll<HTMLElement>("[data-directory-row]:not(:disabled)") ?? []);
    if (rows.length === 0) return;
    const index = rows.indexOf(document.activeElement as HTMLElement);
    let next = index;
    if (event.key === "ArrowDown") next = index < 0 ? 0 : Math.min(rows.length - 1, index + 1);
    else if (event.key === "ArrowUp") next = index < 0 ? rows.length - 1 : Math.max(0, index - 1);
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = rows.length - 1;
    else if (event.key === "Enter" && index < 0) next = 0;
    else if (event.key === "Escape" && query) { setQuery(""); return; }
    else return;
    event.preventDefault();
    rows[next]?.focus();
  }, [query]);
  if (!listing) return <PreviewLoading label={t(strings.viewer.loadingPreview)} />;
  const thumbnails = supportsThumbnails(source);
  const sortDowngraded = listing.effectiveSort !== listing.sort;
  return <ArtifactFrame testId="file-preview-directory" frameRef={ref}>
    <div role="group" aria-label={t(c.folderOptions)} data-testid="directory-toolbar" data-fv-chrome-row="tool" className="flex min-h-11 shrink-0 items-center gap-1.5 border-b border-fv-default bg-fv-surface-raised px-2 py-1 sm:px-3">
      <span data-testid="directory-count" title={listing.nextPageToken ? t(c.loadedOnly, { count: entries.length }) : undefined} className="hidden shrink-0 text-[11px] font-medium text-fv-text-muted sm:inline">{query.trim() ? t(c.results, { count: filtered.length }) : t(strings.viewer.directoryEntryCount, { loaded: entries.length, total: listing.totalEntries })}</span>
      <span role="status" className="sr-only">{query.trim() ? t(c.results, { count: filtered.length }) : `${t(strings.viewer.directoryEntryCount, { loaded: entries.length, total: listing.totalEntries })}${listing.nextPageToken ? ` · ${t(c.loadedOnly, { count: entries.length })}` : ""}`}</span>
      <ViewerIconButton type="button" disabled={!listing.parentPath || listing.parentPath === listing.resolvedPath} aria-label={t(c.up)} title={t(c.up)} data-testid="directory-up" onClick={() => { if (listing.parentPath) onNavigate(listing.parentPath); }}><ArrowUp /></ViewerIconButton>
      <label className="relative flex min-w-0 flex-1 items-center">
        <Search aria-hidden="true" className="pointer-events-none absolute start-2.5 h-3.5 w-3.5 text-fv-text-muted" />
        <input type="search" value={query} onChange={event => { setQuery(event.target.value); }} onKeyDown={event => { if (event.key === "Escape" && query) { event.stopPropagation(); setQuery(""); } }} aria-label={t(strings.viewer.directoryFilter)} placeholder={t(strings.viewer.directoryFilter)} data-testid="directory-filter"
          className={`${cn(viewerSearchFieldClass, "w-full pe-10")} text-fv-text-primary placeholder:text-fv-text-faint`} />
        {filtering && <Loader2 aria-hidden="true" className="pointer-events-none absolute end-9 top-2.5 h-3.5 w-3.5 animate-spin text-fv-text-muted" />}
        {query && <ViewerIconButton type="button" onClick={() => { setQuery(""); }} aria-label={t(strings.viewer.directoryFilterClear)} title={t(strings.viewer.directoryFilterClear)} data-testid="directory-filter-clear" className="absolute end-0 top-0"><X /></ViewerIconButton>}
      </label>
      <div className="hidden shrink-0 items-center gap-1.5 sm:flex">
        <select aria-disabled={listingRefreshing} value={listing.sort} onChange={event => { if (!listingRefreshing) changeOptions({ sort: event.target.value as DirectorySort }); }} aria-label={t(strings.viewer.directorySortLabel)} data-testid="directory-sort"
          className={`${viewerSelectClass} w-32 sm:w-40`}>
          {SORT_OPTIONS.map(option => <option key={option.value} value={option.value}>{t(option.label)}</option>)}
        </select>
        <ViewerIconButton type="button" aria-pressed={listing.showHidden} aria-disabled={listingRefreshing} aria-label={t(c.showHidden)} title={t(c.showHidden)} disabled={listingRefreshing} onClick={() => { changeOptions({ showHidden: !listing.showHidden }); }} data-testid="directory-toggle-hidden"><Eye /></ViewerIconButton>
      </div>
      <div className="shrink-0 sm:hidden">
        <InspectionOptions label={t(c.folderOptions)}>{() => <>
          <InspectionSetting label={t(strings.viewer.directorySortLabel)}>
            <select aria-label={t(strings.viewer.directorySortLabel)} data-testid="directory-sort-options" value={listing.sort} disabled={listingRefreshing}
              onChange={event => { if (!listingRefreshing) changeOptions({ sort: event.target.value as DirectorySort }); }}
              className={`${previewSelectClass} w-full text-base`}>
              {SORT_OPTIONS.map(option => <option key={option.value} value={option.value}>{t(option.label)}</option>)}
            </select>
          </InspectionSetting>
          <button type="button" aria-pressed={listing.showHidden} disabled={listingRefreshing} onClick={() => { changeOptions({ showHidden: !listing.showHidden }); }} data-testid="directory-toggle-hidden-options"
            className="flex min-h-12 w-full items-center gap-3 rounded-xl border border-fv-default px-3 py-2 text-sm text-fv-text-secondary outline-none focus-visible:ring-2 focus-visible:ring-fv-accent disabled:opacity-40">
            <Eye aria-hidden="true" className="h-4 w-4 text-fv-text-muted" /><span className="flex-1 text-start">{t(c.showHidden)}</span>
            <span aria-hidden="true" className={cn("fv-inspection-toggle", listing.showHidden && "fv-inspection-toggle-on")} />
          </button>
        </>}</InspectionOptions>
      </div>
    </div>
    <div ref={scrollRef} className="min-h-0 flex-1 overflow-auto overscroll-contain" aria-busy={listingRefreshing || filtering}>
      {sortDowngraded && <PreviewNotice message={t(strings.viewer.directorySortDowngraded)} tone="info" />}
      {listing.truncated && <PreviewNotice message={t(strings.viewer.directoryTruncated)} tone="info" />}
      {wide && entries.length > 0 && <div aria-hidden="true" className={cn("fv-folder-columns sticky top-0 z-10 border-b border-fv-default bg-fv-surface-base px-5 py-1.5 text-[11px] font-medium text-fv-text-muted", selection?.onPreview && "pe-[4.25rem]")}><span>{t(c.name)}</span><span className="text-end">{t(c.size)}</span><span className="text-end">{t(c.modified)}</span><span /></div>}
      {entries.length === 0 ? <EmptyState showHidden={listing.showHidden} onShowHidden={() => { changeOptions({ showHidden: true }); }} /> : filtered.length === 0 ?
        <div className="flex flex-col items-center gap-3 px-5 py-12 text-center"><Search aria-hidden="true" className="h-7 w-7 text-fv-text-faint" /><p className="max-w-sm break-all text-sm text-fv-text-muted" data-testid="directory-filter-empty">{t(strings.viewer.directoryFilterEmpty, { query: query.trim() })}</p></div> :
        <ul ref={listRef} tabIndex={0} aria-label={t(c.folderTitle)} onKeyDown={moveRowFocus} className="outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent">{filtered.map(entry => { const path = joinPath(listing.resolvedPath || model.resolvedPath, entry.name);
          // The directory's own preview id is the capability for its children's
          // thumbnails, so a row costs one small image request and no resolve.
          const thumbnail = thumbnails && entry.canPreview && !entry.symlinkBroken && entry.entryType !== "directory"
            ? source?.thumbnailHref?.(model, { entry: entry.name, size: THUMBNAIL_PX }) : undefined;
          return <EntryRow key={entry.name} entry={entry} disabled={listingRefreshing} wide={wide} modified={modifiedTimes.get(entry.name) ?? { label: "—", title: "", dateTime: "" }} onOpen={() => { onNavigate(path); }} selection={selection} path={path} thumbnailHref={thumbnail} />; })}</ul>}
      {listing.nextPageToken && <div className="px-4 py-4"><button type="button" onClick={onLoadMore} disabled={loadingMore || listingRefreshing} data-testid="directory-load-more" className={`${previewTextButtonClass} w-full`}>
        {loadingMore && <Loader2 aria-hidden="true" className="h-4 w-4 animate-spin" />}{t(loadingMore ? strings.viewer.directoryLoadingMore : strings.viewer.directoryLoadMore)}
      </button></div>}
    </div>
  </ArtifactFrame>;
}

// EmptyState distinguishes a genuinely empty directory from one that only
// looks empty because the hidden filter is on — otherwise the pad reads as
// broken when it is merely filtered.
function EmptyState({ showHidden, onShowHidden }: { showHidden: boolean; onShowHidden: () => void }) {
  const { t } = useFileViewerText();
  return (
    <div data-testid="directory-empty" className="flex h-full items-center justify-center">
      <RclEmptyState
        density="compact"
        icon={<Eye aria-hidden="true" className="h-5 w-5" />}
        title={t(strings.viewer.directoryEmpty)}
        action={!showHidden ? (
          <button type="button" onClick={onShowHidden} data-testid="directory-empty-show-hidden" className={previewTextButtonClass}>
            <Eye className="h-3.5 w-3.5" aria-hidden="true" />
            {t(strings.viewer.directoryShowHidden)}
          </button>
        ) : undefined}
      />
    </div>
  );
}

function EntryRow({ entry, onOpen, wide, modified, disabled, selection, path, thumbnailHref }: { entry: DirectoryEntry; onOpen: () => void; wide: boolean; modified: FormattedFileTimestamp; disabled: boolean; selection?: DirectorySelection; path: string; thumbnailHref?: string }) {
  const { t } = useFileViewerText();
  const isDir = entry.entryType === "directory" || entry.kind === "directory";
  const described = entryDetail(entry), detail = "literal" in described ? described.literal : t(described.key, described.params);
  const type = isDir ? t(strings.documentPreview.folder) : entry.name.includes(".") ? entry.name.split(".").at(-1)?.toUpperCase() : t(strings.documentPreview.file);
  const identity = <><EntryTile entry={entry} isDir={isDir} thumbnailHref={thumbnailHref} />
    <span className="min-w-0 flex-1"><span className={cn("block truncate text-sm font-medium text-fv-text-primary", entry.symlinkBroken && "text-fv-error-text line-through")} dir="auto" title={entry.name}>{entry.name}</span>
      {entry.entryType === "symlink" && entry.symlinkTarget ? <span className="block truncate text-xs text-fv-text-muted" dir="auto">→ {entry.symlinkTarget}</span> :
        !wide && <span className="mt-0.5 block truncate text-xs text-fv-text-muted">{[type, detail].filter(Boolean).map((value, index) => <span key={index}>{index > 0 && <span aria-hidden="true"> · </span>}<bdi>{value}</bdi></span>)}{modified.label !== "—" && <><span aria-hidden="true"> · </span><time dateTime={modified.dateTime || undefined} title={modified.title || undefined}><bdi>{modified.label}</bdi></time></>}</span>}
      {!wide && entry.entryType === "symlink" && <span className="block truncate text-xs text-fv-text-muted"><bdi>{detail}</bdi></span>}
    </span></>;
  // lead puts a pick-mode checkbox inside the name column, so a row keeps the
  // folder-columns grid shape the header is laid out against.
  const contentWith = (lead?: React.ReactNode) => wide ? <><span className="flex min-w-0 items-center gap-3">{lead}{identity}</span><span className="text-end text-xs tabular-nums text-fv-text-muted"><bdi>{detail}</bdi></span><time dateTime={modified.dateTime || undefined} title={modified.title} className="text-end text-xs tabular-nums text-fv-text-muted"><bdi>{modified.label}</bdi></time></> : <>{lead}{identity}</>;
  const body = <>
    {contentWith()}
    <ChevronRight aria-hidden="true" className={cn("h-4 w-4 shrink-0 text-fv-text-faint rtl:rotate-180", !entry.canPreview && "invisible")} />
  </>;
  const rowClass = cn("min-h-14 w-full gap-3 border-b border-fv-default px-4 py-2.5 text-start [contain-intrinsic-size:auto_3.5rem] [content-visibility:auto] sm:px-5", wide ? "fv-folder-columns" : "flex items-center");
  if (selection) return <SelectableEntryRow entry={entry} isDir={isDir} body={body} contentWith={contentWith} wide={wide} rowClass={rowClass} onOpen={onOpen} disabled={disabled} selection={selection} path={path} />;
  return <li>{entry.canPreview ? <button type="button" data-directory-row tabIndex={-1} aria-disabled={disabled || undefined} onClick={() => { if (!disabled) onOpen(); }} title={modified.title || detail} data-testid="directory-entry" className={cn(rowClass, "outline-none transition hover:bg-fv-surface-raised focus-visible:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent aria-disabled:opacity-60")}>{body}</button> :
    <div data-testid="directory-entry" title={detail} className={cn(rowClass, "opacity-70")}>{body}</div>}</li>;
}

// SelectableEntryRow is a row in pick mode. Only readable entries can be
// picked: an unreadable or broken one would hand the agent a path it cannot
// open. A folder keeps its open-on-tap row beside the checkbox; a file row is
// the checkbox, with a separate Preview button so the operator can check what
// a file is before picking it.
function SelectableEntryRow({ entry, isDir, body, contentWith, wide, rowClass, onOpen, disabled, selection, path }: { entry: DirectoryEntry; isDir: boolean; body: React.JSX.Element; contentWith: (lead?: React.ReactNode) => React.JSX.Element; wide: boolean; rowClass: string; onOpen: () => void; disabled: boolean; selection: DirectorySelection; path: string }) {
  const selectable = entry.canPreview && !entry.symlinkBroken && entry.entryType !== "other";
  const checked = selectable && selection.isSelected(path);
  const toggle = () => { selection.onToggle(path, entry); };
  const box = <span aria-hidden="true" className={cn("flex h-5 w-5 shrink-0 items-center justify-center rounded border", checked ? "border-fv-accent bg-fv-accent text-white" : "border-fv-text-muted bg-fv-surface-input", !selectable && "opacity-40")}>{checked && <Check className="h-3.5 w-3.5" />}</span>;
  const focusRing = "outline-none transition focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent";
  const selectedTone = checked && "bg-fv-accent/10";
  const { onPreview, previewLabel } = selection;
  if (!isDir) return <li className={cn("flex items-stretch border-b border-fv-default", selectedTone)}>
    <button type="button" role="checkbox" aria-checked={checked} aria-label={selection.toggleLabel(entry.name)} aria-disabled={disabled || !selectable || undefined} onClick={() => { if (!disabled && selectable) toggle(); }} data-testid="directory-entry" data-selected={checked ? "true" : "false"} data-directory-row tabIndex={-1}
      className={cn(rowClass, "min-w-0 flex-1 border-b-0 ps-3 sm:ps-3 hover:bg-fv-surface-raised aria-disabled:cursor-default", focusRing)}>{contentWith(box)}{wide && <span />}</button>
    {onPreview && (selectable ? <button type="button" aria-disabled={disabled || undefined} onClick={() => { if (!disabled) onPreview(path); }} aria-label={previewLabel?.(entry.name) ?? entry.name} title={previewLabel?.(entry.name)} data-testid="directory-entry-preview"
      className={cn("flex w-12 shrink-0 items-center justify-center text-fv-text-muted hover:bg-fv-surface-raised hover:text-fv-text-primary", focusRing)}><ScanEye aria-hidden="true" className="h-5 w-5" /></button> : <span aria-hidden="true" className="w-12 shrink-0" />)}
  </li>;
  return <li className={cn("flex items-stretch border-b border-fv-default", selectedTone)}>
    <button type="button" role="checkbox" aria-checked={checked} aria-label={selection.toggleLabel(entry.name)} aria-disabled={disabled || !selectable || undefined} onClick={() => { if (!disabled && selectable) toggle(); }} data-testid="directory-entry-select" data-directory-row tabIndex={-1} className={cn("flex min-h-16 w-12 shrink-0 items-center justify-center hover:bg-fv-surface-raised aria-disabled:cursor-default", focusRing)}>{box}</button>
    <button type="button" aria-disabled={disabled || !entry.canPreview || undefined} onClick={() => { if (!disabled && entry.canPreview) onOpen(); }} data-testid="directory-entry" data-directory-row tabIndex={-1} className={cn(rowClass, "min-w-0 flex-1 border-b-0 ps-1 sm:ps-1 hover:bg-fv-surface-raised aria-disabled:opacity-60", focusRing)}>{body}</button>
    {onPreview && <span aria-hidden="true" className="w-12 shrink-0" />}
  </li>;
}

// EntryDetail describes the right-hand column: the fact that matters most for
// this entry type, rather than a byte count that means nothing for a
// directory. It is returned as a key plus params (never a translated string)
// so the helper stays pure and independent of the i18n runtime.
type EntryDetailKey =
  | typeof strings.viewer.directoryBrokenLink
  | typeof strings.viewer.directorySpecialFile
  | typeof strings.viewer.directoryUnreadable
  | typeof strings.viewer.directoryChildCount;

type EntryDetail =
  | { literal: string }
  | { key: EntryDetailKey; params?: TranslateParams };

function entryDetail(entry: DirectoryEntry): EntryDetail {
  if (entry.symlinkBroken) return { key: strings.viewer.directoryBrokenLink };
  if (entry.entryType === "other") return { key: strings.viewer.directorySpecialFile };
  if (!entry.canPreview) return { key: strings.viewer.directoryUnreadable };
  if (entry.entryType === "directory") {
    return entry.childCount === null
      ? { literal: "" }
      : { key: strings.viewer.directoryChildCount, params: { count: entry.childCount } };
  }
  return { literal: formatBytes(entry.sizeBytes) };
}

// THUMBNAIL_PX is the rendition edge asked of the host for a row's 36px tile:
// enough for a 2.5x screen without paying for detail nobody can see.
const THUMBNAIL_PX = 96;

// EntryTile is the row's 36px identity tile. An image the host can render
// shows its thumbnail, loaded lazily as the row scrolls near; until it loads,
// and if it fails, the kind glyph stays.
function EntryTile({ entry, isDir, thumbnailHref }: { entry: DirectoryEntry; isDir: boolean; thumbnailHref?: string }) {
  const [state, setState] = useState<"loading" | "loaded" | "failed">("loading");
  const showThumb = Boolean(thumbnailHref) && state !== "failed";
  return <span aria-hidden="true" data-testid={showThumb ? "directory-entry-thumbnail" : undefined} className={cn("relative flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-lg", isDir ? "bg-fv-accent/10 text-fv-accent" : "bg-fv-surface-raised text-fv-text-muted")}>
    {state !== "loaded" && <EntryGlyph entry={entry} />}
    {showThumb && <img src={thumbnailHref} alt="" loading="lazy" decoding="async" draggable={false} onLoad={() => { setState("loaded"); }} onError={() => { setState("failed"); }}
      className={cn("absolute inset-0 h-full w-full object-cover", state !== "loaded" && "opacity-0")} />}
  </span>;
}

function EntryGlyph({ entry }: { entry: DirectoryEntry }) {
  const className = "h-4 w-4 shrink-0";
  if (entry.symlinkBroken) return <Link2Off className={cn(className, "text-amber-400")} />;
  if (entry.entryType === "symlink") return <Link2 className={cn(className, "text-fv-text-muted")} />;
  if (entry.entryType === "directory" || entry.kind === "directory") {
    return <Folder className={cn(className, "text-fv-accent")} />;
  }
  if (entry.entryType === "other") return <AlertTriangle className={cn(className, "text-fv-text-faint")} />;
  return <KindGlyph kind={entry.kind} className={cn(className, "text-fv-text-muted")} />;
}

// KindGlyph maps a classified kind onto an icon. A null kind is the honest
// "determined on open" case and gets the neutral file glyph.
function KindGlyph({ kind, className }: { kind: PreviewKind | null; className: string }) {
  switch (kind) {
    case "database":
      return <Database className={className} />;
    case "font":
      return <Type className={className} />;
    case "model3d":
      return <Boxes className={className} />;
    case "presentation":
      return <Presentation className={className} />;
    case "ebook":
      return <BookOpen className={className} />;
    case "document":
    case "markdown":
    case "text":
      return <FileText className={className} />;
    case "code":
      return <FileCode className={className} />;
    case "spreadsheet":
    case "csv":
      return <Table className={className} />;
    case "diff":
      return <FileCode className={className} />;
    case "image":
    case "svg":
      return <FileImage className={className} />;
    case "video":
      return <FileVideo className={className} />;
    case "audio":
      return <Music className={className} />;
    case "pdf":
      return <FileText className={className} />;
    default:
      return <FileIcon className={className} />;
  }
}
