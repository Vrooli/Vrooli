import { useRef, type ReactNode, type RefObject } from "react";
import { ResizeHandle } from "@vrooli/react-component-library/ResizeHandle/1";
import { useResizablePanel } from "@vrooli/react-component-library/useResizablePanel/1";
import { ARTIFACT_VIEWER_MIN_WIDTH } from "@vrooli/file-viewer";

interface Props {
  children: ReactNode;
  containerRef: RefObject<HTMLDivElement>;
  mobile: boolean;
  width: number;
  maxWidth: number;
  onWidthChange: (width: number) => void;
}

export function SidePagePanel({ children, containerRef, mobile, width, maxWidth, onWidthChange }: Props) {
  const panelRef = useRef<HTMLDivElement>(null);
  const resize = useResizablePanel({
    containerRef, panelRef, edge: "start", min: ARTIFACT_VIEWER_MIN_WIDTH,
    max: maxWidth, defaultSize: width, step: 24, coarseStep: 96, onCommit: onWidthChange,
    disabled: mobile, label: "Side pane",
  });
  return (
    <aside ref={panelRef} {...resize.panelProps} aria-label="Side pane" data-testid="side-page-panel"
      className={`flex min-h-0 min-w-0 flex-col bg-wc-surface-base ${mobile ? "fixed inset-0 z-wc-chrome-raised" : "relative h-full shrink-0 border-s border-wc-default"}`}
      style={mobile ? undefined : resize.panelProps.style}>
      {!mobile && <ResizeHandle separatorProps={resize.separatorProps} testId="side-page-resize" />}
      <div className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">{children}</div>
    </aside>
  );
}
