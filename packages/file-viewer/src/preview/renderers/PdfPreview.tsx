import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { ChevronLeft, ChevronRight, Minus, Plus, Search, X } from "lucide-react";
import { useFileViewerText } from "../../i18n/context.js";
import { strings } from "../../i18n/strings.js";
import { selectors } from "../../selectors.js";
import { VIEW_PREFERENCE_KEYS } from "../../lib/viewPreferences.js";
import { formatBytes } from "../format.js";
import { usePdfReader } from "../usePdfReader.js";
import { useViewPreference } from "../useViewPreference.js";
import type { PreviewRendererProps } from "../types.js";
import { ArtifactFooter, ArtifactFrame, PreviewButton, PreviewLoading, PreviewToolbar, previewTextButtonClass } from "./ArtifactChrome.js";
import { viewerFieldClass, viewerSelectClass } from "./ViewerControls.js";
import { PreviewNotice } from "./shared.js";

export function PdfPreview(props: PreviewRendererProps) {
  return <PdfReader key={`${props.model.previewId}:${props.model.blobHref}`} {...props} />;
}

function PdfReader({ model }: PreviewRendererProps) {
  const { t } = useFileViewerText();
  const c = strings.artifactPreview;
  const reader = usePdfReader(model.blobHref);
  const [pageInput, setPageInput] = useState("1");
  const [zoom, setZoom] = useViewPreference(VIEW_PREFERENCE_KEYS.pdfZoom, "page-width", (value): value is string => typeof value === "string" && (value === "page-width" || value === "page-fit" || (Number(value) >= 0.1 && Number(value) <= 4)));
  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [password, setPassword] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const find = useRef(reader.find);
  find.current = reader.find;
  useEffect(() => { setPageInput(String(reader.page)); }, [reader.page]);
  useEffect(() => {
    const timer = window.setTimeout(() => { find.current(query); }, 200);
    return () => { window.clearTimeout(timer); };
  }, [query, reader.pages]);
  useEffect(() => { if (searchOpen) inputRef.current?.focus(); }, [searchOpen]);
  const ready = reader.pages > 0 && !reader.failed;
  // Apply the remembered zoom once per document, after PDF.js knows its page
  // count. Later zoom choices are applied immediately by changeZoom.
  const appliedZoom = useRef(false);
  useEffect(() => {
    if (appliedZoom.current || !ready) return;
    appliedZoom.current = true;
    reader.zoom(zoom);
  }, [ready, reader, zoom]);
  const closeSearch = () => { setSearchOpen(false); setQuery(""); reader.find(""); };
  const changeZoom = (value: string) => { setZoom(value); reader.zoom(value); };
  const manualZoom = (factor: number) => { changeZoom(String(Math.max(0.1, Math.min(4, reader.scale * factor)))); };
  const zoomOptions = ["0.5", "0.75", "1", "1.25", "1.5", "2", "3", "4"];
  // Mouse/pen drag pans the rendered PDF. Touch keeps the browser's native
  // scroll gesture; links and form controls keep their own clicks. Panning is
  // incremental so it stays glued to the pointer even past a scroll edge.
  const panDrag = useRef<{ pointerId: number; x: number; y: number; left: number; top: number; moved: boolean } | null>(null);
  const suppressClick = useRef(false);
  const onPanDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.pointerType === "touch" || event.button !== 0) return;
    const target = event.target as Element | null;
    if (target?.closest("a, button, input, textarea, select, [contenteditable='true']")) return;
    const element = event.currentTarget;
    event.preventDefault();
    panDrag.current = {
      pointerId: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      left: element.scrollLeft,
      top: element.scrollTop,
      moved: false,
    };
    try { element.setPointerCapture(event.pointerId); } catch { /* optional */ }
  }, []);
  const onPanMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = panDrag.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    const dx = event.clientX - drag.x;
    const dy = event.clientY - drag.y;
    if (!drag.moved && Math.hypot(dx, dy) < 3) return;
    drag.moved = true;
    event.preventDefault();
    const element = event.currentTarget;
    element.scrollLeft = drag.left - dx;
    element.scrollTop = drag.top - dy;
  }, []);
  const finishPan = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = panDrag.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    panDrag.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch { /* optional */ }
    if (drag.moved) {
      suppressClick.current = true;
      window.setTimeout(() => { suppressClick.current = false; }, 0);
    }
  }, []);
  const metadata = ["PDF", reader.pages ? t(c.pageCount, { count: reader.pages }) : "", formatBytes(model.sizeBytes)].filter(Boolean).join(" · ");
  return <ArtifactFrame testId="file-preview-pdf">
    <PreviewToolbar label={t(c.pdfControls)}>
      <div className="flex min-w-0 items-center">
        <PreviewButton label={t(c.previousPage)} disabled={!ready || reader.page <= 1} onClick={() => { reader.goTo(reader.page - 1); }}><ChevronLeft /></PreviewButton>
        <form className="flex items-center gap-1 text-xs text-fv-text-secondary" onSubmit={(event) => { event.preventDefault(); reader.goTo(Number(pageInput)); setPageInput(String(Math.max(1, Math.min(reader.pages, Math.round(Number(pageInput) || reader.page))))); }}>
          <input type="text" inputMode="numeric" pattern="[0-9]*" aria-label={t(c.page)} value={pageInput} disabled={!ready}
            onChange={(event) => { setPageInput(event.target.value); }} onBlur={() => { setPageInput(String(reader.page)); }}
            className="h-11 w-9 rounded-lg border border-fv-default bg-fv-surface-input text-center font-mono text-xs outline-none focus-visible:ring-2 focus-visible:ring-fv-accent" />
          <span className="whitespace-nowrap">/ {reader.pages || "–"}</span>
        </form>
        <PreviewButton label={t(c.nextPage)} disabled={!ready || reader.page >= reader.pages} onClick={() => { reader.goTo(reader.page + 1); }}><ChevronRight /></PreviewButton>
      </div>
      <select aria-label={t(c.pdfZoom)} className={`${viewerSelectClass} w-24`} value={zoom} disabled={!ready} onChange={(event) => { changeZoom(event.target.value); }}>
        <option value="page-width">{t(c.fitWidth)}</option><option value="page-fit">{t(c.fitPage)}</option>
        {!zoomOptions.includes(zoom) && !zoom.startsWith("page-") && <option value={zoom}>{Math.round(Number(zoom) * 100)}%</option>}
        {zoomOptions.map((value) => <option key={value} value={value}>{Number(value) * 100}%</option>)}
      </select>
      <PreviewButton label={t(c.searchDocument)} disabled={!ready} pressed={searchOpen} onClick={() => { if (searchOpen) closeSearch(); else setSearchOpen(true); }}><Search /></PreviewButton>
    </PreviewToolbar>
    <div className="relative min-h-0 flex-1">
      {searchOpen && <div role="search" aria-label={t(c.searchDocument)} className="absolute inset-x-2 top-2 z-20 rounded-lg border border-fv-default bg-fv-surface-raised px-2 py-1.5 shadow-lg">
        <div className="flex items-center gap-1">
          <input ref={inputRef} type="search" value={query} aria-label={t(c.searchDocument)} placeholder={t(c.searchDocument)} onChange={(event) => { setQuery(event.target.value); }}
            onKeyDown={(event) => { if (event.key === "Enter") { event.preventDefault(); reader.find(query, event.shiftKey, true); } else if (event.key === "Escape") { event.stopPropagation(); closeSearch(); } }}
            className={`${viewerFieldClass} w-full`} />
          <PreviewButton label={t(c.previousMatch)} disabled={!query || reader.matches.total === 0} onClick={() => { reader.find(query, true, true); }}><ChevronLeft /></PreviewButton>
          <PreviewButton label={t(c.nextMatch)} disabled={!query || reader.matches.total === 0} onClick={() => { reader.find(query, false, true); }}><ChevronRight /></PreviewButton>
          <PreviewButton label={t(c.closeSearch)} onClick={closeSearch}><X /></PreviewButton>
        </div>
        <p role="status" className="px-1 pb-0.5 pt-1 text-[11px] text-fv-text-muted">{query ? reader.matches.pending ? t(c.searching) : t(c.searchMatches, { current: reader.matches.current, total: reader.matches.total }) : t(c.searchHint)}</p>
      </div>}
      <div
        ref={reader.containerRef}
        role="region"
        className="fv-pdf-scroll absolute inset-0 cursor-grab overflow-auto active:cursor-grabbing"
        data-testid={selectors.artifactPreview.pdfPages}
        tabIndex={0}
        aria-label={t(strings.viewer.pdfPreview)}
        onPointerDown={onPanDown}
        onPointerMove={onPanMove}
        onPointerUp={finishPan}
        onPointerCancel={finishPan}
        onClickCapture={(event) => {
          if (!suppressClick.current) return;
          suppressClick.current = false;
          event.preventDefault();
          event.stopPropagation();
        }}
      >
        <div ref={reader.pagesRef} className="pdfViewer" />
      </div>
      {!ready && !reader.passwordNeeded && !reader.failed && <div className="pointer-events-none absolute inset-0"><PreviewLoading label={t(c.loadingPdf)} /></div>}
      {reader.passwordNeeded && !reader.failed && <form className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-fv-surface-base p-5" onSubmit={(event) => { event.preventDefault(); reader.unlock(password); setPassword(""); }}>
        <p className="text-sm text-fv-text-secondary">{t(reader.incorrectPassword ? c.incorrectPassword : c.passwordRequired)}</p>
        <input type="password" autoComplete="off" aria-label={t(c.password)} value={password} onChange={(event) => { setPassword(event.target.value); }} className="h-11 w-full max-w-xs rounded-lg border border-fv-default bg-fv-surface-input px-3 outline-none focus-visible:ring-2 focus-visible:ring-fv-accent" />
        <button type="submit" disabled={!password} className={previewTextButtonClass}>{t(c.unlockPdf)}</button>
      </form>}
      {reader.failed && <div role="alert" className="absolute inset-0 flex items-center justify-center bg-fv-surface-base p-5"><PreviewNotice message={t(c.pdfLoadError)} /></div>}
    </div>
    {ready && <div className="flex shrink-0 items-center justify-center gap-2 border-t border-fv-default text-xs text-fv-text-muted">
      <PreviewButton label={t(c.zoomOut)} disabled={reader.scale <= 0.1} onClick={() => { manualZoom(1 / 1.25); }}><Minus /></PreviewButton>
      <span className="w-12 text-center font-mono tabular-nums">{Math.round(reader.scale * 100)}%</span>
      <PreviewButton label={t(c.zoomIn)} disabled={reader.scale >= 4} onClick={() => { manualZoom(1.25); }}><Plus /></PreviewButton>
    </div>}
    <ArtifactFooter model={model} metadata={metadata} />
  </ArtifactFrame>;
}
