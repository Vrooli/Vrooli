/**
 * @libraryId react-component-library:ExperienceSurface
 * @displayName Experience Surface
 * @description Reusable experience surface component implementation for the React component library.
 * @version 1.0.5
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { HTMLAttributes, ReactNode } from "react";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export type ExperienceSurfaceState = "loading" | "ready" | "empty" | "partial" | "error" | "static";

export interface ExperienceSurfaceProps extends HTMLAttributes<HTMLElement> {
  /** Stable authored region identity, never a CSS selector. */
  surfaceId: string;
  state: ExperienceSurfaceState;
  children: ReactNode;
  /** Human-readable state announcement for loading, partial, and error states. */
  statusMessage?: string;
  as?: "section" | "div" | "main" | "aside";
  /** Optional stable accessibility-test hook; defaults from surfaceId. */
  "data-testid"?: string;
}

// The announcement is for assistive technology only: visually hidden, never hidden from it.
const styleSheet = `
[data-experience-surface] { min-inline-size: 0; overflow-wrap: break-word; }
[data-experience-status] { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
`;

// ExperienceSurface intentionally owns only machine-readable lifecycle and
// accessible announcement semantics. Layout and presentation stay with the
// scenario or the composed state-pattern components.
export const ExperienceSurface = withClassName(function ExperienceSurface({
  surfaceId,
  state,
  children,
  statusMessage,
  as: Tag = "section",
  ...props
}: ExperienceSurfaceProps) {
  useLibraryStyleSheet("react-component-library:ExperienceSurface", "1.0.5", styleSheet);
  const live = state === "loading" || state === "partial" || state === "error";
  return (
    <Tag
      {...props}
      data-testid={props["data-testid"] ?? `experience-surface-${surfaceId}`}
      data-experience-surface={surfaceId}
      data-experience-state={state}
      aria-busy={state === "loading" || undefined}
    >
      {live && statusMessage ? (
        <p role="status" aria-live="polite" aria-label={statusMessage} data-experience-status>
          {statusMessage}
        </p>
      ) : null}
      {children}
    </Tag>
  );
});
