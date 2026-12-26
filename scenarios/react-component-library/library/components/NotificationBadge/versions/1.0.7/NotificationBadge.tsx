/**
 * @libraryId react-component-library:NotificationBadge
 * @displayName Notification Badge
 * @description Reusable notification badge component implementation for the React component library.
 * @version 1.0.7
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import type { HTMLAttributes, ReactNode } from "react";

export type NotificationBadgeTone = "neutral" | "info" | "success" | "warning" | "danger";

export interface NotificationBadgeProps extends HTMLAttributes<HTMLSpanElement> {
  children: ReactNode;
  value?: number | string;
  max?: number;
  dot?: boolean;
  tone?: NotificationBadgeTone;
  badgeLabel?: string;
}

const notificationBadgeStyles = `
/* The anchor is single-line (clipped with an ellipsis); the indicator hangs off its corner; the root pads by the same offset so the whole badge stays inside its own box. */
[data-rcl-notification-badge] { position: relative; display: inline-flex; box-sizing: border-box; min-inline-size: 0; max-inline-size: 100%; padding: var(--space-3xs); }
[data-rcl-notification-badge-anchor] { display: block; min-block-size: var(--space-md); min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-notification-badge-indicator] { position: absolute; inset-block-start: 0; inset-inline-end: 0; display: inline-flex; min-inline-size: var(--space-sm); block-size: var(--space-sm); align-items: center; justify-content: center; border: var(--border-hairline) solid var(--color-surface-raised); border-radius: var(--radius-pill); background: var(--color-primary); color: var(--color-background); padding-inline: var(--space-3xs); font: 700 var(--text-caption-size) / 1 var(--font-sans); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-inline-size: 5ch; pointer-events: none; }
[data-rcl-notification-badge-indicator][data-tone="neutral"] { background: var(--color-muted-foreground); }
[data-rcl-notification-badge-indicator][data-tone="info"] { background: var(--color-info); }
[data-rcl-notification-badge-indicator][data-tone="success"] { background: var(--color-success); }
[data-rcl-notification-badge-indicator][data-tone="warning"] { background: var(--color-warning); }
[data-rcl-notification-badge-indicator][data-tone="danger"] { background: var(--color-danger); }
[data-rcl-notification-badge-indicator][data-dot="true"] { min-inline-size: var(--space-2xs); inline-size: var(--space-2xs); block-size: var(--space-2xs); padding: 0; }
@media (prefers-reduced-motion: reduce) { [data-rcl-notification-badge-indicator] { transition: none; } }
`;

function formatValue(value: number | string, max: number) {
  if (typeof value !== "number" || !Number.isFinite(value) || value <= max) return String(value);
  return `${max}+`;
}

export const NotificationBadge = withClassName(function NotificationBadge({
  children,
  value,
  max = 99,
  dot = false,
  tone = "neutral",
  badgeLabel,
  ...props
}: NotificationBadgeProps) {
  const visible = dot || (value !== undefined && String(value).length > 0);
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:NotificationBadge"
        version="1.0.7"
        css={notificationBadgeStyles}
      />
      <span data-rcl-notification-badge {...props}>
        <span data-rcl-notification-badge-anchor>{children}</span>
        {visible ? (
          <span
            aria-hidden="true"
            data-dot={dot ? "true" : "false"}
            data-rcl-notification-badge-indicator
            data-tone={tone}
            title={badgeLabel}
          >
            {dot ? null : formatValue(value ?? "", max)}
          </span>
        ) : null}
      </span>
    </>
  );
});
