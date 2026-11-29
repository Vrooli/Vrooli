import { useDeferredValue, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useResizeObserver } from "@vrooli/react-component-library/useResizeObserver";
import { CopyIconButton } from "@vrooli/react-component-library/CopyIconButton";
import { ArrowDown, ArrowLeft, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight, Code2, Search } from "lucide-react";
import { useFileViewerText } from "../../i18n/context.js";
import { strings } from "../../i18n/strings.js";
import { selectors } from "../../selectors.js";
import { copyText } from "../../lib/clipboard.js";
import { VIEW_PREFERENCE_KEYS } from "../../lib/viewPreferences.js";
import { formatBytes, parseDelimitedDetailed } from "../format.js";
import { columnWidth, filterAndSortRows, MAX_TABLE_COLUMNS, nextTableSort, prepareTable, TABLE_PAGE_SIZE, type TableRow, type TableSort } from "../tableData.js";
import { usePreviewClipboard } from "../usePreviewClipboard.js";
import { useViewPreference } from "../useViewPreference.js";
import type { PreviewRendererProps } from "../types.js";
import { ArtifactFooter, ArtifactFrame, InspectionOptions, InspectionSetting, PreviewButton, previewSelectClass } from "./ArtifactChrome.js";
import { viewerFieldClass, viewerSelectClass } from "./ViewerControls.js";
import { CodeLinePreview } from "./CodeLinePreview.js";
import { PreviewNotice } from "./shared.js";

export function CsvPreview(props: PreviewRendererProps) {
  return <TableInspector key={props.model.previewId} {...props} />;
}

function TableInspector({ model, text }: PreviewRendererProps) {
  const { t, locale, dir } = useFileViewerText();
  const c = strings.artifactPreview;
  const content = text?.content ?? "";
  const { ref, rect } = useResizeObserver<HTMLDivElement>();
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);
  const [sort, setSort] = useState<TableSort | null>(null);
  const [page, setPage] = useState(0);
  const [view, setView] = useViewPreference(VIEW_PREFERENCE_KEYS.csvView, "auto", (value): value is string => value === "auto" || value === "table" || value === "records");
  const [header, setHeader] = useState(true);
  const [source, setSource] = useState(false);
  const [selected, setSelected] = useState<TableRow | null>(null);
  const [widths, setWidths] = useState<Record<number, number>>({});
  const [activeCell, setActiveCell] = useState({ row: 0, column: 0 });
  const resize = useRef<{ column: number; x: number; width: number } | null>(null);
  const clipboard = usePreviewClipboard();
  const parsed = useMemo(() => parseDelimitedDetailed(content, model.resolvedPath.toLowerCase().endsWith(".tsv") ? "\t" : ","), [content, model.resolvedPath]);
  const data = useMemo(() => prepareTable(parsed.rows, header), [parsed, header]);
  const rows = useMemo(() => filterAndSortRows(data.rows, deferredQuery, sort, locale), [data, deferredQuery, sort, locale]);
  const pages = Math.max(1, Math.ceil(rows.length / TABLE_PAGE_SIZE));
  const currentPage = Math.min(page, pages - 1);
  const visibleRows = rows.slice(currentPage * TABLE_PAGE_SIZE, (currentPage + 1) * TABLE_PAGE_SIZE);
  const records = view === "records" || (view === "auto" && (rect?.width ?? window.innerWidth) < 560);
  const tooWide = data.columns > MAX_TABLE_COLUMNS;
  const showSource = source || parsed.malformed || tooWide;
  const columns = Array.from({ length: Math.min(MAX_TABLE_COLUMNS, data.columns) }, (_, index) => ({ index, label: data.header[index] || t(c.column, { number: index + 1 }), width: widths[index] ?? 180 }));
  const sortColumn = (index: number) => { setSort((current) => nextTableSort(current, index)); setPage(0); };
  const count = t(c.tableCount, { loaded: data.rows.length, columns: data.columns });
  const moveCell = (event: KeyboardEvent<HTMLButtonElement>, row: number, column: number) => {
    let nextRow = row, nextColumn = column;
    if (event.key === "ArrowDown") nextRow++;
    else if (event.key === "ArrowUp") nextRow--;
    else if (event.key === "ArrowRight") nextColumn += dir === "rtl" ? -1 : 1;
    else if (event.key === "ArrowLeft") nextColumn += dir === "rtl" ? 1 : -1;
    else if (event.key === "Home") { nextColumn = 0; if (event.ctrlKey || event.metaKey) nextRow = 0; }
    else if (event.key === "End") { nextColumn = columns.length - 1; if (event.ctrlKey || event.metaKey) nextRow = visibleRows.length - 1; }
    else return;
    event.preventDefault(); event.stopPropagation();
    nextRow = Math.max(0, Math.min(visibleRows.length - 1, nextRow));
    nextColumn = Math.max(0, Math.min(columns.length - 1, nextColumn));
    event.currentTarget.closest("table")?.querySelector<HTMLButtonElement>(`[data-cell-row="${String(nextRow)}"][data-cell-column="${String(nextColumn)}"]`)?.focus();
  };

  if (!content.trim()) return <ArtifactFrame testId="file-preview-empty"><div className="flex flex-1 items-center justify-center p-4 text-sm text-fv-text-muted">{t(strings.viewer.emptyFile)}</div><ArtifactFooter model={model} metadata={formatBytes(model.sizeBytes)} /></ArtifactFrame>;

  return <ArtifactFrame testId="file-preview-csv">
    <div ref={ref} className="flex min-h-0 flex-1 flex-col">
      <div role="group" aria-label={t(c.tableOptions)} data-testid="csv-toolbar" data-fv-chrome-row="tool" className="flex min-h-11 shrink-0 items-center gap-2 border-b border-fv-default bg-fv-surface-raised px-2 py-1 sm:px-3">
        <label className="relative min-w-0 flex-1"><Search className="pointer-events-none absolute start-2.5 top-2.5 h-4 w-4 text-fv-text-muted" />
          <input type="search" aria-label={t(c.filterRows)} placeholder={t(c.filterRows)} value={query} disabled={showSource} onChange={(event) => { setQuery(event.target.value); setPage(0); setSelected(null); }}
            onKeyDown={(event) => { if (event.key === "Escape" && query) { event.stopPropagation(); setQuery(""); } }}
            className={`${viewerFieldClass} w-full ps-9`} />
        </label>
        <span className="hidden shrink-0 text-[11px] text-fv-text-muted lg:inline">{count}</span>
        <select aria-label={t(c.tableView)} value={view} disabled={showSource} onChange={(event) => { setView(event.target.value); setSelected(null); }} className={`${viewerSelectClass} w-24 shrink-0`}>
          <option value="auto">{t(c.autoView)}</option><option value="table">{t(c.tableViewLabel)}</option><option value="records">{t(c.recordsView)}</option>
        </select>
        <PreviewButton label={t(source ? c.viewTable : c.viewSource)} pressed={source} onClick={() => { setSource(!source); setSelected(null); }}><Code2 /></PreviewButton>
        <InspectionOptions label={t(c.tableOptions)}>{() => <>
          <InspectionSetting label={t(c.tableOptions)}><label className="flex min-h-12 items-center gap-3 rounded-xl border border-fv-default px-3 py-2 text-sm"><input type="checkbox" checked={header} onChange={(event) => { setHeader(event.target.checked); setSort(null); setPage(0); setSelected(null); }} />{t(c.firstRowHeader)}</label></InspectionSetting>
          {records && !showSource && <InspectionSetting label={t(c.sortRows)}>
            <select aria-label={t(c.sortRows)} value={sort?.column ?? "none"} onChange={(event) => { setSort(event.target.value === "none" ? null : { column: Number(event.target.value), direction: "asc" }); setPage(0); }} className={`${previewSelectClass} w-full`}>
              <option value="none">{t(c.originalOrder)}</option>{columns.map((column) => <option key={column.index} value={column.index}>{column.label}</option>)}
            </select>
            <PreviewButton label={t(sort?.direction === "desc" ? c.sortAscending : c.sortDescending)} disabled={!sort} onClick={() => { if (sort) setSort({ ...sort, direction: sort.direction === "asc" ? "desc" : "asc" }); }}>{sort?.direction === "desc" ? <ArrowDown /> : <ArrowUp />}</PreviewButton>
          </InspectionSetting>}
        </>}</InspectionOptions>
      </div>
      {(data.truncated || text?.truncated) && <PreviewNotice message={t(c.loadedRowsOnly)} tone="info" />}
      {parsed.malformed && <PreviewNotice message={t(c.malformedCsv)} />}
      {tooWide && <PreviewNotice message={t(c.tooManyColumns, { count: MAX_TABLE_COLUMNS })} tone="info" />}
      {showSource ? <div className="min-h-0 flex-1"><CodeLinePreview content={content} path={model.resolvedPath} highlightLine={null} truncated={text?.truncated} /></div>
        : records ? selected ? <div className="min-h-0 flex-1 overflow-auto p-3" data-testid={selectors.artifactPreview.tableRecord}>
          <button type="button" onClick={() => { setSelected(null); }} className="mb-3 inline-flex min-h-11 items-center gap-2 rounded-lg px-2 text-sm text-fv-text-secondary outline-none hover:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-fv-accent"><ArrowLeft className="h-4 w-4" />{t(c.backToRows)}</button>
          <h3 className="mb-3 text-base font-semibold">{t(c.rowNumber, { number: selected.index + 1 })}</h3>
          <dl className="divide-y divide-fv-default rounded-xl border border-fv-default bg-fv-surface-raised px-3">
            {columns.map((column) => <div key={column.index} className="flex items-start justify-between gap-2 py-3">
              <div className="min-w-0 flex-1"><dt className="mb-1 break-words text-xs text-fv-text-muted">{column.label}</dt><dd className="whitespace-pre-wrap break-words text-sm">{selected.cells[column.index] || "—"}</dd></div>
              <CopyIconButton value={selected.cells[column.index] ?? ""} writeText={copyText} aria-label={t(c.copyCell, { column: column.label, row: selected.index + 1 })} copiedLabel={t(strings.viewer.copied)} failedLabel={t(c.copyFailed)} />
            </div>)}
          </dl>
        </div> : <div className="min-h-0 flex-1 overflow-auto p-3" data-testid={selectors.artifactPreview.tableRecords}>
          {visibleRows.length ? <ol className="space-y-2">{visibleRows.map((row) => <li key={row.index}>
            <button type="button" onClick={() => { setSelected(row); }} className="flex min-h-20 w-full items-center justify-between gap-2 rounded-xl border border-fv-default bg-fv-surface-raised p-3 text-left outline-none hover:border-fv-hover focus-visible:ring-2 focus-visible:ring-fv-accent" aria-label={t(c.openRow, { number: row.index + 1 })}>
              <span className="min-w-0 flex-1"><span className="mb-1 block text-[11px] text-fv-text-muted">{t(c.rowNumber, { number: row.index + 1 })}</span><span className="block truncate text-sm font-medium">{row.cells[0] || "—"}</span><span className="mt-1 block truncate text-xs text-fv-text-muted">{columns.slice(1, 3).map((column) => `${column.label}: ${row.cells[column.index] || "—"}`).join(" · ")}</span></span><ChevronRight className="h-4 w-4 shrink-0 text-fv-text-muted" />
            </button>
          </li>)}</ol> : <p role="status" className="p-6 text-center text-sm text-fv-text-muted">{t(c.noMatchingRows)}</p>}
        </div> : <div className="min-h-0 flex-1 overflow-auto" data-testid={selectors.artifactPreview.tableGrid}>
          <table className="table-fixed border-separate border-spacing-0 text-left text-xs" style={{ width: 48 + columns.reduce((sum, column) => sum + column.width, 0) }}>
            <caption className="sr-only">{model.basename}</caption>
            <colgroup><col style={{ width: 48 }} />{columns.map((column) => <col key={column.index} style={{ width: column.width }} />)}</colgroup>
            <thead className="sticky top-0 z-fv-chrome"><tr>
              <th scope="col" className="border-b border-r border-fv-default bg-fv-surface-raised p-2 text-center font-normal text-fv-text-muted">#</th>
              {columns.map((column) => <th key={column.index} scope="col" aria-sort={sort?.column === column.index ? sort.direction === "asc" ? "ascending" : "descending" : "none"} className="relative border-b border-r border-fv-default bg-fv-surface-raised pr-5">
                <button type="button" onClick={() => { sortColumn(column.index); }} className="flex min-h-11 w-full items-center gap-2 px-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent" title={t(c.sortColumn, { column: column.label })}><span className="min-w-0 flex-1 truncate">{column.label}</span>{sort?.column === column.index ? sort.direction === "asc" ? <ArrowUp className="h-3.5 w-3.5 shrink-0" /> : <ArrowDown className="h-3.5 w-3.5 shrink-0" /> : <ArrowUpDown className="h-3 w-3 shrink-0 text-fv-text-muted" />}</button>
                <div role="separator" aria-orientation="vertical" aria-label={t(c.resizeColumn, { column: column.label })} aria-valuemin={100} aria-valuemax={640} aria-valuenow={column.width} tabIndex={0}
                  className="absolute right-0 top-0 h-full w-5 cursor-col-resize border-r-2 border-transparent outline-none hover:border-fv-accent focus-visible:border-fv-accent" style={{ touchAction: "none" }}
                  onPointerDown={(event) => { event.preventDefault(); event.currentTarget.setPointerCapture(event.pointerId); resize.current = { column: column.index, x: event.clientX, width: column.width }; }}
                  onPointerMove={(event) => { const start = resize.current; if (start?.column === column.index) setWidths((current) => ({ ...current, [column.index]: columnWidth(start.width + event.clientX - start.x) })); }}
                  onPointerUp={() => { resize.current = null; }} onPointerCancel={() => { resize.current = null; }} onLostPointerCapture={() => { resize.current = null; }}
                  onKeyDown={(event) => { if (event.key === "ArrowLeft" || event.key === "ArrowRight") { event.preventDefault(); event.stopPropagation(); setWidths((current) => ({ ...current, [column.index]: columnWidth(column.width + (event.key === "ArrowRight" ? 16 : -16)) })); } }} />
              </th>)}
            </tr></thead>
            <tbody>{visibleRows.map((row, rowIndex) => <tr key={row.index} className="odd:bg-fv-surface-input/20 hover:bg-fv-surface-input/60">
              <th scope="row" className="border-b border-r border-fv-default px-2 text-center font-mono font-normal text-fv-text-muted">{row.index + 1}</th>
              {columns.map((column) => <td key={column.index} className="border-b border-r border-fv-default">
                <button type="button" onClick={() => { void clipboard.copy(row.cells[column.index] ?? ""); }} title={row.cells[column.index] ?? ""} aria-label={t(c.copyCell, { column: column.label, row: row.index + 1 })}
                  data-cell-row={rowIndex} data-cell-column={column.index}
                  tabIndex={rowIndex === Math.min(activeCell.row, visibleRows.length - 1) && column.index === Math.min(activeCell.column, columns.length - 1) ? 0 : -1}
                  onFocus={() => { setActiveCell({ row: rowIndex, column: column.index }); }} onKeyDown={(event) => { moveCell(event, rowIndex, column.index); }}
                  className="block min-h-11 w-full truncate px-3 text-left outline-none hover:bg-fv-accent/10 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-fv-accent">{row.cells[column.index] || "—"}</button>
              </td>)}
            </tr>)}</tbody>
          </table>
          {!visibleRows.length && <p role="status" className="p-6 text-sm text-fv-text-muted">{t(c.noMatchingRows)}</p>}
        </div>}
      {!showSource && !selected && <div className="flex shrink-0 flex-wrap items-center justify-between gap-1 border-t border-fv-default px-3 text-xs text-fv-text-muted">
        <span role="status" title={!records ? t(c.cellNavigation) : undefined}>{clipboard.status ? t(clipboard.status === "copied" ? strings.viewer.copied : c.copyFailed) : t(c.matchingRows, { count: rows.length })}</span>
        <div className="flex items-center"><PreviewButton label={t(c.previousPage)} disabled={currentPage <= 0} onClick={() => { setPage(currentPage - 1); }}><ChevronLeft /></PreviewButton><span className="whitespace-nowrap">{t(c.tablePage, { page: currentPage + 1, total: pages })}</span><PreviewButton label={t(c.nextPage)} disabled={currentPage >= pages - 1} onClick={() => { setPage(currentPage + 1); }}><ChevronRight /></PreviewButton></div>
      </div>}
    </div>
    <ArtifactFooter model={model} metadata={`${model.resolvedPath.toLowerCase().endsWith(".tsv") ? "TSV" : "CSV"} · ${formatBytes(model.sizeBytes)}`} />
  </ArtifactFrame>;
}
