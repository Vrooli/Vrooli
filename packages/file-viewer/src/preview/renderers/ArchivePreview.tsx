import { useMemo } from "react";
import { Archive, ChevronRight, Eye, File, Folder, Search, ShieldAlert, X } from "lucide-react";
import { useFileViewerHost, useFileViewerText } from "../../i18n/context.js";
import { useResizeObserver } from "@vrooli/react-component-library/useResizeObserver";

import { strings } from "../../i18n/strings.js";
import { writeViewPreference, VIEW_PREFERENCE_KEYS } from "../../lib/viewPreferences.js";
import { DEFAULT_ARCHIVE_VIEW, type ArchiveView } from "../types.js";
import { archiveDisplayName, archiveRows, archiveStatusKey, type ArchiveRow } from "../archiveData.js";
import { formatBytes } from "../format.js";
import type { PreviewRendererProps } from "../types.js";
import { cn } from "../../lib/classnames.js";
import {
  ArtifactFrame, ArtifactFooter, InspectionOptions, InspectionSetting, PreviewLoading, previewSelectClass, previewTextButtonClass,
} from "./ArtifactChrome.js";
import { ViewerIconButton, viewerFieldClass, viewerSelectClass } from "./ViewerControls.js";

const columnClass = "grid grid-cols-[minmax(0,1fr)_5rem_9rem_1rem] items-center";

export function ArchivePreview({
  model, archive, archiveView = DEFAULT_ARCHIVE_VIEW,
  onArchiveFolder, onArchiveEntry, onArchiveViewChange, onReopen,
}: PreviewRendererProps) {
  const { t } = useFileViewerText(), c = strings.archivePreview, d = strings.documentPreview;
  const { viewPreferences } = useFileViewerHost();
  const { ref, rect } = useResizeObserver<HTMLDivElement>();
  const wide = (rect?.width ?? 0) >= 640;
  const rows = useMemo(() => archive ? archiveRows(archive, archiveView) : [], [archive, archiveView]);
  if (!archive) return <PreviewLoading label={t(strings.viewer.loadingPreview)} />;

  const ready = archive.status === "ready";
  const description = ready
    ? t(c.summary, { count: archive.entries.length, size: formatBytes(model.sizeBytes) })
    : formatBytes(model.sizeBytes);
  // Archive ordering and the hidden filter belong to the person, not to one
  // archive, so they are written through exactly like a folder's.
  const changeView = (value: Partial<ArchiveView>) => {
    if (value.sort) writeViewPreference(viewPreferences, VIEW_PREFERENCE_KEYS.archiveSort, value.sort);
    if (value.showHidden !== undefined) writeViewPreference(viewPreferences, VIEW_PREFERENCE_KEYS.archiveShowHidden, value.showHidden);
    onArchiveViewChange?.(value);
  };

  return (
    <ArtifactFrame testId="file-preview-archive" frameRef={ref}>
      <div role="group" aria-label={t(c.options)} data-testid="archive-toolbar" data-fv-chrome-row="tool" className="flex min-h-11 shrink-0 items-center gap-1.5 border-b border-fv-default bg-fv-surface-raised px-2 py-1 sm:px-3">
        <span className="hidden shrink-0 text-[11px] font-medium text-fv-text-muted lg:inline" title={description}>{description}</span>
        <label className="relative flex min-w-0 flex-1 items-center">
          <Search aria-hidden="true" className="pointer-events-none absolute start-2.5 h-3.5 w-3.5 text-fv-text-muted" />
          <input type="search" value={archiveView.query} onChange={event => { changeView({ query: event.target.value, page: 1 }); }}
            onKeyDown={event => { if (event.key === "Escape" && archiveView.query) { event.stopPropagation(); changeView({ query: "", page: 1 }); } }}
            aria-label={t(c.filter)} placeholder={t(c.filter)} data-testid="archive-filter" disabled={!ready}
            className={`${viewerFieldClass} w-full pe-10 ps-8 text-fv-text-primary placeholder:text-fv-text-faint`} />
          {archiveView.query && <ViewerIconButton type="button" aria-label={t(strings.viewer.directoryFilterClear)} title={t(strings.viewer.directoryFilterClear)} onClick={() => { changeView({ query: "", page: 1 }); }} data-testid="archive-filter-clear" className="absolute end-0 top-0"><X /></ViewerIconButton>}
        </label>
        <div className="hidden shrink-0 items-center gap-1.5 sm:flex">
          <select value={archiveView.sort} aria-label={t(strings.viewer.directorySortLabel)} disabled={!ready}
            onChange={event => { changeView({ sort: event.target.value as ArchiveView["sort"], page: 1 }); }}
            className={`${viewerSelectClass} w-32 sm:w-40`}>
            <option value="name">{t(d.name)}</option><option value="size">{t(strings.viewer.directorySortSize)}</option>
          </select>
          <ViewerIconButton type="button" aria-pressed={archiveView.showHidden} aria-disabled={!ready} aria-label={t(d.showHidden)} title={t(d.showHidden)} disabled={!ready}
            onClick={() => { changeView({ showHidden: !archiveView.showHidden, page: 1 }); }} data-testid="archive-toggle-hidden"><Eye /></ViewerIconButton>
        </div>
        <div className="shrink-0 sm:hidden">
          <InspectionOptions label={t(c.options)}>{() => <>
            <InspectionSetting label={t(strings.viewer.directorySortLabel)}>
              <select aria-label={t(strings.viewer.directorySortLabel)} value={archiveView.sort} disabled={!ready}
                onChange={event => { changeView({ sort: event.target.value as ArchiveView["sort"], page: 1 }); }}
                className={`${previewSelectClass} w-full text-base`}>
                <option value="name">{t(d.name)}</option><option value="size">{t(strings.viewer.directorySortSize)}</option>
              </select>
            </InspectionSetting>
            <button type="button" aria-pressed={archiveView.showHidden} disabled={!ready} onClick={() => { changeView({ showHidden: !archiveView.showHidden, page: 1 }); }}
              className="flex min-h-12 w-full items-center gap-3 rounded-xl border border-fv-default px-3 py-2 text-sm text-fv-text-secondary outline-none focus-visible:ring-2 focus-visible:ring-fv-accent disabled:opacity-40">
              <Eye aria-hidden="true" className="h-4 w-4 text-fv-text-muted" /><span className="flex-1 text-start">{t(d.showHidden)}</span>
              <span aria-hidden="true" className={cn("fv-inspection-toggle", archiveView.showHidden && "fv-inspection-toggle-on")} />
            </button>
          </>}</InspectionOptions>
        </div>
      </div>
      {ready ? (
        <>
          <div className="min-h-0 flex-1 overflow-auto overscroll-contain">
            {wide && rows.length > 0 && (
              <div aria-hidden="true" className={`${columnClass} sticky top-0 z-10 gap-3 border-b border-fv-default bg-fv-surface-base px-5 py-1.5 text-[11px] font-medium text-fv-text-muted`}>
                <span>{t(d.name)}</span><span className="text-end">{t(d.size)}</span><span className="text-end">{t(c.status)}</span><span />
              </div>
            )}
            {rows.length === 0 ? (
              <div className="flex flex-col items-center gap-3 px-5 py-12 text-center">
                <Search aria-hidden="true" className="h-7 w-7 text-fv-text-faint" />
                <p className="text-sm text-fv-text-muted">{t(archiveView.query.trim() ? c.noResults : c.empty)}</p>
                {!archiveView.showHidden && !archiveView.query.trim() && (
                  <button type="button" className={previewTextButtonClass} onClick={() => { changeView({ showHidden: true, page: 1 }); }}>{t(d.showHidden)}</button>
                )}
              </div>
            ) : (
              <ul>{rows.slice(0, archiveView.page * 100).map(row => (
                <ArchiveEntryRow key={row.id} row={row} wide={wide}
                  onOpen={() => {
                    if (row.folder) onArchiveFolder?.(row.folder);
                    else onArchiveEntry?.({ id: row.id, name: row.fullName });
                  }} />
              ))}</ul>
            )}
            {rows.length > archiveView.page * 100 && (
              <div className="p-4"><button type="button" className={`${previewTextButtonClass} w-full`} onClick={() => { onArchiveViewChange?.({ page: archiveView.page + 1 }); }}>
                {t(strings.viewer.directoryLoadMore)}
              </button></div>
            )}
          </div>
        </>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-4 overflow-auto px-6 py-10 text-center" role="status">
          <Archive aria-hidden="true" className="h-8 w-8 text-fv-text-faint" />
          <p className="max-w-sm text-sm leading-relaxed text-fv-text-secondary">{t(archiveStatusKey(archive.status))}</p>
          <button type="button" onClick={onReopen} className={previewTextButtonClass}>{t(strings.viewer.reopen)}</button>
        </div>
      )}
      <ArtifactFooter model={model} metadata={t(c.readOnly)} />
    </ArtifactFrame>
  );
}

function ArchiveEntryRow({ row, wide, onOpen }: { row: ArchiveRow; wide: boolean; onOpen: () => void }) {
  const { t } = useFileViewerText(), c = strings.archivePreview;
  const enabled = Boolean(row.folder) || row.status === "ready";
  const status = t(row.status === "unsupported" ? c.methodUnsupported : archiveStatusKey(row.status));
  const name = archiveDisplayName(row.name);
  const detail = row.collisions > 1 ? t(c.duplicate, { count: row.collisions, index: row.collisionIndex }) : status;
  const identity = (
    <span className="flex min-w-0 items-center gap-3">
      <span aria-hidden="true" className={cn("flex h-9 w-9 shrink-0 items-center justify-center rounded-lg", row.folder ? "bg-fv-accent/10 text-fv-accent" : "bg-fv-surface-raised text-fv-text-muted")}>
        {row.folder ? <Folder className="h-4 w-4" /> : enabled ? <File className="h-4 w-4" /> : <ShieldAlert className="h-4 w-4" />}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium text-fv-text-primary" title={name} dir="auto">{name}</span>
        {!wide && <span className="mt-0.5 block truncate text-xs text-fv-text-muted">
          <bdi>{row.folder ? status : formatBytes(row.sizeBytes)}</bdi>{!row.folder && <> · <bdi>{detail}</bdi></>}
        </span>}
      </span>
    </span>
  );
  const body = <>
    {identity}
    {wide && <>
      <span className="text-end text-xs tabular-nums text-fv-text-muted"><bdi>{row.folder ? "—" : formatBytes(row.sizeBytes)}</bdi></span>
      <span className="truncate text-end text-xs text-fv-text-muted" title={detail}>{detail}</span>
    </>}
    <ChevronRight aria-hidden="true" className={cn("h-4 w-4 shrink-0 text-fv-text-faint rtl:rotate-180", !enabled && "invisible")} />
  </>;
  const rowClass = cn("min-h-16 w-full gap-3 border-b border-fv-default px-4 py-3 text-start sm:px-5", wide ? columnClass : "flex items-center [&>span:first-child]:flex-1");
  return <li>{enabled ? (
    <button type="button" data-testid="archive-entry" onClick={onOpen} className={cn(rowClass, "outline-none transition hover:bg-fv-surface-raised focus-visible:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent")}>{body}</button>
  ) : <div data-testid="archive-entry-blocked" className={rowClass}>{body}</div>}</li>;
}
