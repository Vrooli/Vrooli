import { useRef } from "react";

import { SidebarShell, type SidebarShellProps } from "./SidebarShell";

type ResizeArgs = {
  min: number;
  max: number;
  defaultSize: number;
  adjacentMin?: number;
  panelName?: string;
};
type StoryProps = {
  args: Omit<SidebarShellProps, "onMobileClose" | "onMobileOpen" | "resizable"> & {
    resizable?: ResizeArgs;
  };
};

/**
 * Resizing is measured against the region the sidebar shares, so the specimen
 * is that region: a bare flex row that owns the `containerRef`. The drawer and
 * edge callbacks are functions, which args cannot carry.
 */
export function Shell({ args }: StoryProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  return (
    <div ref={containerRef} style={{ display: "flex" }}>
      <SidebarShell
        {...args}
        resizable={args.resizable ? { ...args.resizable, containerRef } : undefined}
        onMobileClose={() => undefined}
        onMobileOpen={args.edgeSwipeToOpen ? () => undefined : undefined}
      />
    </div>
  );
}

/** Right-to-left is inherited from an ancestor, so the specimen is the `dir` element. */
export function RightToLeft(props: StoryProps) {
  return (
    <div dir="rtl">
      <Shell {...props} />
    </div>
  );
}
