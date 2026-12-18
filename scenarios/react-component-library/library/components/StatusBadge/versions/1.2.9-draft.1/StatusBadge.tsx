/**
 * @libraryId react-component-library:StatusBadge
 * @displayName Status Badge
 * @description Reusable status badge component implementation for the React component library.
 * @version 1.2.9-draft.1
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import statusBadgeAsset from "./asset.json";

import type { HTMLAttributes, ReactNode } from "react";
/* Tone text uses the tone's text-safe token (--color-<tone>-foreground), which
   holds AA on the tone's own tint; the raw tone token paints the indicator,
   border and tint only. */
export const statusBadgeStyles = `
[data-rcl-status-badge] { display: inline-flex; min-inline-size: 0; min-block-size: calc(var(--text-label-line) + (var(--space-3xs) * 2)); max-inline-size: 100%; align-items: center; gap: var(--space-3xs); box-sizing: border-box; border: var(--border-hairline) solid var(--rcl-status-border); border-radius: var(--radius-pill); background: var(--rcl-status-surface); color: var(--rcl-status-text); padding: var(--space-3xs) var(--space-xs); font: var(--text-label); white-space: normal; text-align: start; }
[data-rcl-status-badge][data-tone="neutral"] { --rcl-status-accent: var(--color-muted-foreground); --rcl-status-text: var(--color-muted-foreground); --rcl-status-surface: var(--color-surface-muted); --rcl-status-border: var(--color-border); }
[data-rcl-status-badge][data-tone="primary"] { --rcl-status-accent: var(--color-primary); --rcl-status-text: var(--color-primary-text); --rcl-status-surface: color-mix(in srgb, var(--color-primary) 10%, var(--color-surface)); --rcl-status-border: color-mix(in srgb, var(--color-primary) 32%, var(--color-border)); }
[data-rcl-status-badge][data-tone="success"] { --rcl-status-accent: var(--color-success); --rcl-status-text: var(--color-success-foreground); --rcl-status-surface: color-mix(in srgb, var(--color-success) 10%, var(--color-surface)); --rcl-status-border: color-mix(in srgb, var(--color-success) 32%, var(--color-border)); }
[data-rcl-status-badge][data-tone="warning"] { --rcl-status-accent: var(--color-warning); --rcl-status-text: var(--color-warning-foreground); --rcl-status-surface: color-mix(in srgb, var(--color-warning) 11%, var(--color-surface)); --rcl-status-border: color-mix(in srgb, var(--color-warning) 38%, var(--color-border)); }
[data-rcl-status-badge][data-tone="danger"] { --rcl-status-accent: var(--color-danger); --rcl-status-text: var(--color-danger-foreground); --rcl-status-surface: color-mix(in srgb, var(--color-danger) 10%, var(--color-surface)); --rcl-status-border: color-mix(in srgb, var(--color-danger) 34%, var(--color-border)); }
[data-rcl-status-badge][data-tone="info"] { --rcl-status-accent: var(--color-info); --rcl-status-text: var(--color-info-foreground); --rcl-status-surface: color-mix(in srgb, var(--color-info) 10%, var(--color-surface)); --rcl-status-border: color-mix(in srgb, var(--color-info) 32%, var(--color-border)); }
[data-rcl-status-badge-indicator] { inline-size: var(--space-2xs); block-size: var(--space-2xs); flex: 0 0 auto; border-radius: var(--radius-pill); background: var(--rcl-status-accent); box-shadow: 0 0 0 var(--space-3xs) color-mix(in srgb, var(--rcl-status-accent) 14%, transparent); }
/* A badge label is one line: it shrinks with the badge and ends in an ellipsis. */
[data-rcl-status-badge-label] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

`;
export const STATUS_BADGE_TONES = statusBadgeAsset.axes.tone.values;
export type StatusTone = "neutral" | "primary" | "success" | "warning" | "danger" | "info";
const defaultTone = statusBadgeAsset.axes.tone.default as StatusTone;

export interface StatusBadgeProps extends HTMLAttributes<HTMLSpanElement> {
  children: ReactNode;
  tone?: StatusTone;
}

export const StatusBadge = withClassName(function StatusBadge({
  children,
  className,
  tone = defaultTone,
  ...props
}: StatusBadgeProps) {
  useLibraryStyleSheet("react-component-library:StatusBadge", "1.2.9-draft.1", statusBadgeStyles);
  return (
    <span {...props} className={className} data-rcl-status-badge {...{ [statusBadgeAsset.axes.tone.attribute]: tone }}>
      <span data-rcl-status-badge-indicator aria-hidden="true" />
      <span data-rcl-status-badge-label>{children}</span>
    </span>
  );
});
