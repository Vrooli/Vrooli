import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { Minus, Plus, Scan } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog";
import type { SurfaceSize } from "./remoteSurface";

const zoomLevels = [1, 1.5, 2, 3, 4];

interface LiveScreenInspectionProps {
  open: boolean;
  frame?: SurfaceSize;
  driver?: string;
  canvasRef: (canvas: HTMLCanvasElement | null) => void;
  returnFocusRef: RefObject<HTMLElement>;
  onClose: () => void;
}

export function LiveScreenInspection({ open, frame, driver, canvasRef, returnFocusRef, onClose }: LiveScreenInspectionProps) {
  const [level, setLevel] = useState(0);
  const viewport = useRef<HTMLDivElement>(null);
  const center = useRef<{ x: number; y: number }>();
  const scale = zoomLevels[level] ?? 1;

  useEffect(() => {
    if (!open) {
      center.current = undefined;
      setLevel(0);
    }
  }, [open]);

  useLayoutEffect(() => {
    const scrollport = viewport.current;
    const anchor = center.current;
    center.current = undefined;
    if (!scrollport || !anchor) return;
    scrollport.scrollLeft = anchor.x * scrollport.scrollWidth - scrollport.clientWidth / 2;
    scrollport.scrollTop = anchor.y * scrollport.scrollHeight - scrollport.clientHeight / 2;
  }, [level]);

  function zoom(next: number) {
    const scrollport = viewport.current;
    if (scrollport && next !== level && scrollport.scrollWidth && scrollport.scrollHeight) {
      center.current = {
        x: (scrollport.scrollLeft + scrollport.clientWidth / 2) / scrollport.scrollWidth,
        y: (scrollport.scrollTop + scrollport.clientHeight / 2) / scrollport.scrollHeight,
      };
    }
    setLevel(next);
  }

  return (
    <ResponsiveDialog open={open} onClose={onClose} returnFocusRef={returnFocusRef}
      title="Inspect Live" closeLabel="Close inspection" dismissAffordance="close" size="lg"
      panelClassName="h-[100dvh] md:h-[min(86dvh,60rem)]" contentClassName="flex !overflow-hidden bg-wc-surface-input"
      testId="live-screen-inspection"
      subheader={<div className="flex min-w-0 items-center justify-between gap-3 px-4 py-2 text-sm text-wc-text-secondary">
        <span role="status" className="min-w-0 break-words">{driver ?? "Live"}</span>
        <span className="shrink-0">Read-only</span>
      </div>}
      footer={<div className="flex w-full items-center justify-center gap-2">
        <IconButton size="sm" aria-label="Zoom out" title="Zoom out" disabled={!frame || level === 0}
          onClick={() => zoom(level - 1)}><Minus aria-hidden="true" /></IconButton>
        <output aria-label="Live zoom" className="w-12 text-center text-sm tabular-nums text-wc-text-secondary">
          {level === 0 ? "Fit" : `${scale * 100}%`}
        </output>
        <IconButton size="sm" aria-label="Zoom in" title="Zoom in" disabled={!frame || level === zoomLevels.length - 1}
          onClick={() => zoom(level + 1)}><Plus aria-hidden="true" /></IconButton>
        <Button type="button" variant="ghost" size="sm" disabled={!frame || level === 0} onClick={() => zoom(0)}>
          <span className="inline-flex items-center gap-1.5"><Scan className="h-4 w-4" aria-hidden="true" />Fit screen</span>
        </Button>
      </div>}>
      <div ref={viewport} role="region" aria-label="Pan live screen" tabIndex={frame ? 0 : undefined}
        className="min-h-0 min-w-0 flex-1 overflow-auto overscroll-contain [container-type:size] [touch-action:pan-x_pan-y] focus-visible:outline focus-visible:-outline-offset-2 focus-visible:outline-wc-accent">
        {frame ? (
          <div className="flex min-h-full w-max min-w-full items-center justify-center">
            <canvas ref={canvasRef} aria-label="Magnified live frame" className="block h-auto max-w-none"
              style={{ width: `min(${100 * scale}cqw, ${100 * scale * frame.width / frame.height}cqh)` }} />
          </div>
        ) : <p role="status" className="grid h-full place-items-center px-4 text-sm text-wc-text-secondary">Live screen unavailable.</p>}
      </div>
    </ResponsiveDialog>
  );
}
