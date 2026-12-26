/**
 * @libraryId react-component-library:PreviewDock
 * @displayName Preview Dock
 * @description Reusable preview dock component implementation for the React component library.
 * @version 1.0.3
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { ReactNode } from "react";

export const PreviewDock = withClassName(function PreviewDock({
  children,
  label,
}: {
  children?: ReactNode;
  label?: string;
}) {
  const libraryStrings = useStrings();
  label = label ?? libraryStrings("preview.preview-dock.label", "Preview controls");
  return (
    <div
      data-testid="preview.preview-dock"
      data-preview-dock
      role="toolbar"
      aria-label={label}
      style={{
        position: "relative",
        zIndex: 1,
        display: "flex",
        flexWrap: "wrap",
        alignItems: "center",
        gap: "var(--space-2xs)",
        minWidth: 0,
        padding: "var(--space-2xs)",
        border:
          "var(--border-hairline) solid color-mix(in srgb, var(--color-border) 80%, transparent)",
        borderRadius: "var(--radius-panel)",
        background: "color-mix(in srgb, var(--color-surface) 94%, transparent)",
        boxShadow: "var(--elev-raised)",
        backdropFilter: "blur(14px)",
      }}
    >
      {children}
    </div>
  );
});
