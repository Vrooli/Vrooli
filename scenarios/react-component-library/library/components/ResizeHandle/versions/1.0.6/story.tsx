import { useRef } from "react";
import { useResizablePanel } from "@vrooli/react-component-library/useResizablePanel/1";
import { ResizeHandle, useResizeStrings } from "./ResizeHandle";

type SeamOptions = {
  axis?: "inline" | "block";
  min: number;
  max: number;
  defaultSize: number;
  snapPoints?: readonly number[];
  collapseBelow?: number;
  dir?: "rtl";
};

/**
 * ResizeHandle only renders the separator bag `useResizablePanel` returns, so a fixture needs the
 * hook, the panel it sizes and the container it measures. The two regions around the
 * handle are unpainted and hold no text. The seam options are hook options, not
 * ResizeHandle props, so each scene is a named export rather than a story arg.
 */
function Seam({ axis = "inline", dir, ...options }: SeamOptions) {
  const containerRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const strings = useResizeStrings();
  const panelName = axis === "inline" ? "Sessions" : "Output";
  const { separatorProps, panelProps } = useResizablePanel({
    ...options,
    containerRef,
    panelRef,
    axis,
    panelName,
    label: strings.label(panelName),
    formatValueText: strings.valueText,
  });
  return (
    <div
      ref={containerRef}
      dir={dir}
      style={{
        display: "flex",
        flexDirection: axis === "inline" ? "row" : "column",
        blockSize: 260,
      }}
    >
      <div
        ref={panelRef}
        {...panelProps}
        style={{
          ...panelProps.style,
          position: "relative",
          flex: "0 0 auto",
        }}
      >
        <ResizeHandle separatorProps={separatorProps} />
      </div>
      <div style={{ flex: "1 1 auto" }} />
    </div>
  );
}

const SIDEBAR = { min: 160, max: 380, defaultSize: 240 };

export const Rest = () => <Seam {...SIDEBAR} />;
export const Block = () => (
  <Seam axis="block" min={80} max={200} defaultSize={120} snapPoints={[100]} />
);
export const Snapping = () => <Seam {...SIDEBAR} snapPoints={[200, 300]} />;
export const Collapsing = () => <Seam {...SIDEBAR} collapseBelow={180} />;
export const RightToLeft = () => <Seam {...SIDEBAR} dir="rtl" />;
