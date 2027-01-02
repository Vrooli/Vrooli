import type { MouseEventHandler, ReactNode } from "react";
import { InspectorLayout } from "@vrooli/react-component-library/InspectorLayout/1";

interface WorkspaceInspectorProps {
  position: "left" | "right" | "bottom";
  primary: ReactNode;
  stack: ReactNode;
  onResize: MouseEventHandler<HTMLDivElement>;
}

export function WorkspaceInspector({ position, primary, stack, onResize }: WorkspaceInspectorProps) {
  return <InspectorLayout
    title="Repository workspace"
    className={`gct-inspector gct-inspector--${position}`}
    canvas={primary}
    inspectorSurfaceId="repository-panels"
    inspector={<>
      {stack}
      <div className="gct-stack-resizer bg-app-surface hover:bg-app-surface-muted" onMouseDown={onResize} aria-hidden="true" />
    </>}
  />;
}
