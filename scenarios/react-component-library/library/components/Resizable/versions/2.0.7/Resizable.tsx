/**
 * @libraryId react-component-library:Resizable
 * @displayName Resizable
 * @description The resize primitive with handles, axis constraints, snapping, keyboard resizing, minimum and maximum sizes, and persisted dimensions.
 * @version 2.0.7
 * @tags []
 * @deps {"react":"^18","react-component-library:useResizablePanel":"^1.0.0","react-component-library:ResizeHandle":"^1.0.0","react-component-library:StyleSheet":"^1.0.0"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Resizable */
import { forwardRef, useCallback, useRef, type ReactNode, type Ref } from "react";

import {
  useResizablePanel,
  type ResizeAxis,
  type ResizeEdge,
  type ResizeStorage,
} from "@vrooli/react-component-library/useResizablePanel/1";
import { ResizeHandle, useResizeStrings } from "@vrooli/react-component-library/ResizeHandle/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

const styles = `
[data-rcl-resizable] { display: flex; min-inline-size: 0; min-block-size: 0; }
[data-rcl-resizable][data-axis="block"] { flex-direction: column; }
[data-rcl-resizable-panel] { position: relative; flex: 0 0 auto; min-inline-size: 0; min-block-size: 0; }
[data-rcl-resizable-adjacent] { flex: 1 1 auto; min-inline-size: 0; min-block-size: 0; }
`;

function assignRef<T>(ref: Ref<T> | undefined, value: T | null) {
  if (typeof ref === "function") ref(value);
  else if (ref) (ref as { current: T | null }).current = value;
}

export interface ResizableProps {
  /** The region whose size the user controls. */
  children?: ReactNode;
  /** The region that takes the remaining space. */
  adjacent?: ReactNode;
  axis?: ResizeAxis;
  edge?: ResizeEdge;
  min: number;
  max: number;
  defaultSize: number;
  adjacentMin?: number;
  step?: number;
  coarseStep?: number;
  snapPoints?: readonly number[];
  collapseBelow?: number;
  storage?: ResizeStorage;
  storageKey?: string;
  /** Names the region in the accessible label and value text. */
  panelName?: string;
  disabled?: boolean;
  onCommit?: (size: number) => void;
  onCollapse?: (collapsed: boolean) => void;
  className?: string;
  panelClassName?: string;
  adjacentClassName?: string;
  testId?: string;
}

export const Resizable = forwardRef<HTMLDivElement, ResizableProps>(function Resizable(
  {
    children,
    adjacent,
    axis = "inline",
    edge = "end",
    min,
    max,
    defaultSize,
    adjacentMin,
    step,
    coarseStep,
    snapPoints,
    collapseBelow,
    storage,
    storageKey,
    panelName = "Panel",
    disabled,
    onCommit,
    onCollapse,
    className,
    panelClassName,
    adjacentClassName,
    testId = "manipulation.resizable",
  },
  forwardedRef,
) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  // The hook measures the container, and the consumer may want it too.
  const setContainer = useCallback(
    (node: HTMLDivElement | null) => {
      containerRef.current = node;
      assignRef(forwardedRef, node);
    },
    [forwardedRef],
  );
  const panelRef = useRef<HTMLDivElement>(null);
  const strings = useResizeStrings();
  const { separatorProps, panelProps, isCollapsed } = useResizablePanel({
    containerRef,
    panelRef,
    axis,
    edge,
    min,
    max,
    defaultSize,
    adjacentMin,
    step,
    coarseStep,
    snapPoints,
    collapseBelow,
    storage,
    storageKey,
    panelName,
    label: strings.label(panelName),
    formatValueText: strings.valueText,
    onCommit,
    onCollapse,
    disabled,
  });

  return (
    <div
      ref={setContainer}
      data-testid={testId}
      data-rcl-resizable=""
      data-orientation={axis === "inline" ? "horizontal" : "vertical"}
      data-axis={axis}
      data-collapsed={isCollapsed ? "true" : "false"}
      className={className}
    >
      <StyleSheet libraryId="react-component-library:Resizable" version="2.0.7" css={styles} />
      <div
        ref={panelRef}
        {...panelProps}
        data-rcl-resizable-panel=""
        className={panelClassName}
        // The size is live pointer state, carried as a custom property on the hook's own style. /* computed-style-ok */
        style={panelProps.style}
      >
        {children}
        <ResizeHandle separatorProps={separatorProps} testId={`${testId}-handle`} />
      </div>
      <div data-rcl-resizable-adjacent="" className={adjacentClassName}>
        {adjacent}
      </div>
    </div>
  );
});
