import { useCallback, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { PanelRightOpen, SquareTerminal } from "lucide-react";
import { ResizeHandle } from "@vrooli/react-component-library/ResizeHandle/1";
import { useResizablePanel } from "@vrooli/react-component-library/useResizablePanel/1";
import { ARTIFACT_VIEWER_MIN_WIDTH } from "@vrooli/file-viewer";
import TerminalPane from "./TerminalPane";

interface RunPanelProps {
  runs: { id: string; launch_command?: string }[];
  active: string;
  select: (id: string) => void;
  keep: (id: string) => void;
  close: (id: string) => Promise<boolean>;
  mobile: boolean;
  /** Fill the current pane rather than acting as its own resizable dock. */
  embedded?: boolean;
  /** The pane's own switch menu, placed in the temporary terminal header. */
  paneActions?: ReactNode;
  containerRef: RefObject<HTMLDivElement>;
  width: number;
  maxWidth: number;
  onWidthChange: (width: number) => void;
}

export function RunPanel({ runs, active, select, keep, close, mobile, embedded = false, paneActions, containerRef, width, maxWidth, onWidthChange }: RunPanelProps) {
  const panelRef = useRef<HTMLDivElement>(null);
  const resize = useResizablePanel({
    containerRef, panelRef, edge: "start", min: ARTIFACT_VIEWER_MIN_WIDTH,
    max: maxWidth, defaultSize: width, step: 24, coarseStep: 96, onCommit: onWidthChange,
    disabled: mobile || embedded, label: "Command panel",
  });
  const [closing, setClosing] = useState(false);
  const [failed, setFailed] = useState("");
  const [fullscreen, setFullscreen] = useState(false);
  const [unsnapWidth, setUnsnapWidth] = useState<number | null>(null);
  const unsnapWidthRef = useRef<number | null>(null);
  const snapDragRef = useRef<{ pointerId: number } | null>(null);
  const fullscreenDragRef = useRef<{ pointerId: number; right: number; available: number } | null>(null);
  const availableStage = useCallback(() => {
    const container = containerRef.current?.getBoundingClientRect();
    if (container && container.width > 0) return container;
    const panel = panelRef.current?.parentElement?.getBoundingClientRect();
    if (panel && panel.width > 0) return panel;
    return null;
  }, [containerRef]);
  const dockSeparatorProps = useMemo(() => {
    const base = resize.separatorProps;
    if (mobile || fullscreen) return base;
    return {
      ...base,
      onPointerDown: (event: React.PointerEvent<HTMLElement>) => {
        base.onPointerDown(event);
        snapDragRef.current = { pointerId: event.pointerId };
      },
      onPointerMove: (event: React.PointerEvent<HTMLElement>) => {
        base.onPointerMove(event);
        if (!snapDragRef.current || snapDragRef.current.pointerId !== event.pointerId) return;
        const rect = availableStage();
        if (!rect) return;
        const rawWidth = rect.right - event.clientX;
        const threshold = Math.min(rect.width - 24, maxWidth + Math.max(80, rect.width * 0.08));
        if (rawWidth >= threshold) {
          snapDragRef.current = null;
          base.onPointerCancel(event);
          setFullscreen(true);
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
  }, [availableStage, fullscreen, maxWidth, mobile, resize.separatorProps]);
  const finishUnsnap = useCallback((event: React.PointerEvent<HTMLElement>) => {
    const drag = fullscreenDragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    fullscreenDragRef.current = null;
    try { event.currentTarget.releasePointerCapture(event.pointerId); } catch { /* optional */ }
    const finalWidth = unsnapWidthRef.current;
    unsnapWidthRef.current = null;
    setUnsnapWidth(null);
    if (finalWidth !== null && finalWidth < drag.available - 24) {
      onWidthChange(finalWidth);
      setFullscreen(false);
    }
  }, [onWidthChange]);
  const fullscreenSeparatorProps = useMemo(() => {
    const available = availableStage()?.width ?? 1280;
    return {
      role: "separator" as const,
      "aria-orientation": "vertical" as const,
      "aria-label": "Resize temporary terminal",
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
        const stage = availableStage();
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
      onPointerUp: finishUnsnap,
      onPointerCancel: finishUnsnap,
      onKeyDown: (event: React.KeyboardEvent<HTMLElement>) => {
        if (event.key === "ArrowLeft" || event.key === "Home") {
          event.preventDefault();
          setFullscreen(false);
        }
      },
      onDoubleClick: () => { setFullscreen(false); },
    } as typeof resize.separatorProps;
  }, [availableStage, finishUnsnap, resize.separatorProps, unsnapWidth]);
  const end = async () => {
    setClosing(true);
    try { setFailed(await close(active) ? "" : active); }
    catch { setFailed(active); }
    finally { setClosing(false); }
  };
  const panelClassName = embedded
    ? "flex min-h-0 min-w-0 flex-col bg-wc-surface-base relative h-full w-full"
    : mobile ? "flex min-h-0 flex-col border-s border-wc-default bg-wc-surface-base fixed inset-0 z-wc-chrome-raised"
      : fullscreen ? "flex min-h-0 flex-col border-s border-wc-default bg-wc-surface-base absolute inset-0 z-wc-chrome-raised"
        : "flex min-h-0 flex-col border-s border-wc-default bg-wc-surface-base relative h-full shrink-0";
  const panelStyle = embedded ? undefined : mobile ? undefined : fullscreen
    ? unsnapWidth !== null ? { left: "auto", right: 0, width: unsnapWidth } : undefined
    : resize.panelProps.style;
  return <aside ref={panelRef} {...resize.panelProps} aria-label="Temporary terminal"
    className={panelClassName}
    style={panelStyle}>
    {!embedded && !mobile && <ResizeHandle separatorProps={fullscreen ? fullscreenSeparatorProps : dockSeparatorProps} testId="run-panel-resize" />}
    <header className="flex items-center gap-2 border-b border-wc-default bg-wc-surface-raised px-3 py-2 text-xs">
      <SquareTerminal className="h-4 w-4 shrink-0 text-wc-accent" aria-hidden />
      <span className="flex-1 font-medium">Temporary terminal</span>
      <button type="button" disabled={closing} className="rounded-md border border-wc-default px-2 py-2 hover:bg-wc-surface-input" onClick={() => keep(active)}>Keep as session</button>
      {paneActions}
      <button type="button" disabled={closing} className="rounded-md p-2 hover:bg-wc-surface-input" aria-label="Stop and close terminal" title="Stop and close terminal" onClick={() => void end()}><PanelRightOpen className="h-4 w-4" aria-hidden="true" /></button>
    </header>
    {runs.length > 1 && <select aria-label="Switch command" className="m-2 bg-wc-surface-input p-2 font-mono text-xs" value={active} onChange={e => select(e.target.value)}>
      {runs.map((run, i) => <option key={run.id} value={run.id}>{i + 1}. {run.launch_command || "Terminal"}</option>)}
    </select>}
    {failed === active && <p className="p-2 text-sm" role="alert">Couldn’t close this terminal. Try again.</p>}
    {runs.map(run => <div key={run.id} hidden={active !== run.id} className="min-h-0 flex-1"><TerminalPane sessionId={run.id} /></div>)}
  </aside>;
}
