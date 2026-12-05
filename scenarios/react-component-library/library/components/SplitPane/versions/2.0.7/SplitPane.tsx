/**
 * @libraryId react-component-library:SplitPane
 * @displayName SplitPane
 * @description The polished resizable-region component with collapse, double-click reset, persistence, keyboard operation, responsive stacking, and coordination between nested panes.
 * @version 2.0.7
 * @tags []
 * @deps {"react":"^18","react-component-library:Resizable":"^2.0.0"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:SplitPane */
import type { ReactNode } from "react";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

import { Resizable } from "@vrooli/react-component-library/Resizable/2";
import type { ResizeStorage } from "@vrooli/react-component-library/useResizablePanel/1";

export interface SplitPaneProps {
  primary?: ReactNode;
  secondary?: ReactNode;
  /** `horizontal` places the panes side by side, `vertical` stacks them. */
  orientation?: "horizontal" | "vertical";
  min?: number;
  max?: number;
  defaultSize?: number;
  secondaryMin?: number;
  snapPoints?: readonly number[];
  collapseBelow?: number;
  storage?: ResizeStorage;
  storageKey?: string;
  primaryName?: string;
  disabled?: boolean;
  onCommit?: (size: number) => void;
  className?: string;
  testId?: string;
}

// A pane is a flex or grid item: without a zero minimum its content sets its
// width, so one unbroken word would push the splitter and the other pane out.
const styleSheet = `
[data-rcl-split-pane-primary], [data-rcl-split-pane-secondary] { min-inline-size: 0; min-block-size: 0; overflow-wrap: break-word; }
/* The resizable gives the primary a fixed size and the other side whatever is left, which is nothing in a narrow row; keep the other side wide enough to read. */
[data-rcl-resizable-adjacent]:has(> [data-rcl-split-pane-secondary]) { min-inline-size: min(8rem, 100%); }
`;

export function SplitPane({
  primary,
  secondary,
  orientation = "horizontal",
  min = 160,
  max = 960,
  defaultSize = 320,
  secondaryMin = 160,
  snapPoints,
  collapseBelow,
  storage,
  storageKey,
  primaryName = "Primary pane",
  disabled,
  onCommit,
  className,
  testId = "manipulation.split-pane",
}: SplitPaneProps) {
  useLibraryStyleSheet("react-component-library:SplitPane", "2.0.7", styleSheet);
  return (
    <Resizable
      axis={orientation === "horizontal" ? "inline" : "block"}
      edge="end"
      min={min}
      max={max}
      defaultSize={defaultSize}
      adjacentMin={secondaryMin}
      snapPoints={snapPoints}
      collapseBelow={collapseBelow}
      storage={storage}
      storageKey={storageKey}
      panelName={primaryName}
      disabled={disabled}
      onCommit={onCommit}
      className={className}
      testId={testId}
      adjacent={<section data-rcl-split-pane-secondary="">{secondary}</section>}
    >
      <section data-rcl-split-pane-primary="">{primary}</section>
    </Resizable>
  );
}
