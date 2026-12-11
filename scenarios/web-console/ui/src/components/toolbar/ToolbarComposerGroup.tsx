import { forwardRef, type CSSProperties, type ReactNode } from "react";
import { InputGroup } from "@vrooli/react-component-library/InputGroup";

/** Keeps the focused field and its actions in the same toolbar outline. */
export const ToolbarComposerGroup = forwardRef<HTMLDivElement, { children: ReactNode; testId?: string }>(
  function ToolbarComposerGroup({ children, testId }, ref) {
    return (
      <InputGroup ref={ref} testId={testId} size="lg" shape="pill" style={{ "--rcl-group-pad": "var(--space-sm)" } as CSSProperties}>
        {children}
      </InputGroup>
    );
  },
);
