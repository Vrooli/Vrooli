/**
 * @libraryId react-component-library:CanvasFrame
 * @displayName Canvas Frame
 * @description Reusable canvas frame component implementation for the React component library.
 * @version 1.0.3
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { ReactNode } from "react";

export const CanvasFrame = withClassName(function CanvasFrame({
  children,
  mode = "focus",
  title,
}: {
  children?: ReactNode;
  mode?: "focus" | "canvas";
  title?: string;
}) {
  const libraryStrings = useStrings();
  title = title ?? libraryStrings("preview.canvas-frame.title", "Preview canvas");
  return (
    <section
      data-testid="preview.canvas-frame"
      data-canvas-frame
      data-mode={mode}
      aria-label={title}
      style={{
        minWidth: 0,
        minHeight: "18rem",
        overflow: "hidden",
        border: "var(--border-hairline) solid var(--color-border)",
        borderRadius: "var(--radius-panel)",
        background: "var(--color-surface-muted)",
      }}
    >
      <header
        style={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          gap: "var(--space-sm)",
          padding: "var(--space-sm) var(--space-md)",
          borderBottom: "var(--border-hairline) solid var(--color-border)",
          background: "var(--color-surface)",
        }}
      >
        <h2 style={{ margin: 0, font: "var(--text-heading)" }}>{title}</h2>
        <span
          role="status"
          style={{ color: "var(--color-muted-foreground)", font: "var(--text-caption)" }}
        >
          {mode === "focus"
            ? libraryStrings("preview.canvas-frame.focus", "One specimen")
            : libraryStrings("preview.canvas-frame.canvas", "Spatial canvas")}
        </span>
      </header>
      <div style={{ minHeight: "14rem", padding: "var(--space-lg)" }}>{children}</div>
    </section>
  );
});
