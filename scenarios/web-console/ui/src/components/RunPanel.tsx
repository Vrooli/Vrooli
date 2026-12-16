import { useRef, useState, type RefObject } from "react";
import { SquareTerminal, X } from "lucide-react";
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
  containerRef: RefObject<HTMLDivElement>;
  width: number;
  maxWidth: number;
  onWidthChange: (width: number) => void;
}

export function RunPanel({ runs, active, select, keep, close, mobile, containerRef, width, maxWidth, onWidthChange }: RunPanelProps) {
  const panelRef = useRef<HTMLDivElement>(null);
  const resize = useResizablePanel({
    containerRef, panelRef, edge: "start", min: ARTIFACT_VIEWER_MIN_WIDTH,
    max: maxWidth, defaultSize: width, step: 24, coarseStep: 96, onCommit: onWidthChange,
    disabled: mobile, label: "Command panel",
  });
  const [closing, setClosing] = useState(false);
  const [failed, setFailed] = useState("");
  const end = async () => {
    setClosing(true);
    try { setFailed(await close(active) ? "" : active); }
    catch { setFailed(active); }
    finally { setClosing(false); }
  };
  return <aside ref={panelRef} {...resize.panelProps} aria-label="Temporary terminal"
    className={`flex min-h-0 flex-col border-s border-wc-default bg-wc-surface-base ${mobile ? "fixed inset-0 z-wc-chrome-raised" : "relative h-full shrink-0"}`}
    style={mobile ? undefined : resize.panelProps.style}>
    {!mobile && <ResizeHandle separatorProps={resize.separatorProps} testId="run-panel-resize" />}
    <header className="flex items-center gap-2 border-b border-wc-default bg-wc-surface-raised px-3 py-2 text-xs">
      <SquareTerminal className="h-4 w-4 shrink-0 text-wc-accent" aria-hidden />
      <span className="flex-1 font-medium">Temporary terminal</span>
      <button type="button" disabled={closing} className="rounded-md border border-wc-default px-2 py-2 hover:bg-wc-surface-input" onClick={() => keep(active)}>Keep as session</button>
      <button type="button" disabled={closing} className="rounded-md p-2 hover:bg-wc-surface-input" aria-label="Stop and close terminal" title="Stop and close terminal" onClick={() => void end()}><X className="h-4 w-4" /></button>
    </header>
    {runs.length > 1 && <select aria-label="Switch command" className="m-2 bg-wc-surface-input p-2 font-mono text-xs" value={active} onChange={e => select(e.target.value)}>
      {runs.map((run, i) => <option key={run.id} value={run.id}>{i + 1}. {run.launch_command || "Terminal"}</option>)}
    </select>}
    {failed === active && <p className="p-2 text-sm" role="alert">Couldn’t close this terminal. Try again.</p>}
    {runs.map(run => <div key={run.id} hidden={active !== run.id} className="min-h-0 flex-1"><TerminalPane sessionId={run.id} /></div>)}
  </aside>;
}
