/**
 * @libraryId react-component-library:NotificationBadge
 * @displayName Notification Badge
 * @description Reusable notification badge component implementation for the React component library.
 * @version 1.1.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { Fragment, type HTMLAttributes, type ReactNode } from "react";

export type NotificationBadgeTone =
  | "primary"
  | "neutral"
  | "info"
  | "success"
  | "warning"
  | "danger";

export interface NotificationBadgeSegment {
  value?: number | string;
  max?: number;
  dot?: boolean;
  tone?: NotificationBadgeTone;
  badgeLabel?: string;
}

export interface NotificationBadgeProps extends HTMLAttributes<HTMLSpanElement> {
  children: ReactNode;
  value?: number | string;
  max?: number;
  dot?: boolean;
  tone?: NotificationBadgeTone;
  badgeLabel?: string;
  /** Ordered counts shown together in one indicator, separated by a dot. */
  segments?: NotificationBadgeSegment[];
}

const notificationBadgeStyles = `
/* The anchor is single-line (clipped with an ellipsis); the indicator hangs off its corner; the root pads by the same offset so the whole badge stays inside its own box. */
[data-rcl-notification-badge] { position: relative; display: inline-flex; box-sizing: border-box; min-inline-size: 0; max-inline-size: 100%; padding: var(--space-3xs); }
[data-rcl-notification-badge-anchor] { display: block; min-block-size: var(--space-md); min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-notification-badge-indicator] { position: absolute; inset-block-start: 0; inset-inline-end: 0; display: inline-flex; min-inline-size: var(--space-sm); block-size: var(--space-sm); align-items: center; justify-content: center; border: var(--border-hairline) solid var(--color-surface-raised); border-radius: var(--radius-pill); background: var(--color-primary); color: var(--color-background); padding-inline: var(--space-3xs); font: 700 var(--text-caption-size) / 1 var(--font-sans); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-inline-size: 5ch; pointer-events: none; }
[data-rcl-notification-badge-indicator][data-tone="primary"] { background: var(--color-primary); }
[data-rcl-notification-badge-indicator][data-tone="neutral"] { background: var(--color-muted-foreground); }
[data-rcl-notification-badge-indicator][data-tone="info"] { background: var(--color-info); }
[data-rcl-notification-badge-indicator][data-tone="success"] { background: var(--color-success); }
[data-rcl-notification-badge-indicator][data-tone="warning"] { background: var(--color-warning); }
[data-rcl-notification-badge-indicator][data-tone="danger"] { background: var(--color-danger); }
[data-rcl-notification-badge-indicator][data-dot="true"] { min-inline-size: var(--space-2xs); inline-size: var(--space-2xs); block-size: var(--space-2xs); padding: 0; }
[data-rcl-notification-badge-indicator][data-multi="true"] { max-inline-size: none; gap: 0; padding: 0; background: var(--color-surface-raised); }
[data-rcl-notification-badge-segment] { display: inline-flex; min-inline-size: var(--space-sm); block-size: var(--space-sm); align-items: center; justify-content: center; padding-inline: var(--space-3xs); background: var(--color-primary); color: var(--color-background); font: inherit; white-space: nowrap; }
[data-rcl-notification-badge-segment][data-tone="primary"] { background: var(--color-primary); }
[data-rcl-notification-badge-segment][data-tone="neutral"] { background: var(--color-muted-foreground); }
[data-rcl-notification-badge-segment][data-tone="info"] { background: var(--color-info); }
[data-rcl-notification-badge-segment][data-tone="success"] { background: var(--color-success); }
[data-rcl-notification-badge-segment][data-tone="warning"] { background: var(--color-warning); }
[data-rcl-notification-badge-segment][data-tone="danger"] { background: var(--color-danger); }
[data-rcl-notification-badge-separator] { display: inline-flex; align-items: center; justify-content: center; padding-inline: 2px; color: var(--color-muted-foreground); font: inherit; }
@media (prefers-reduced-motion: reduce) { [data-rcl-notification-badge-indicator] { transition: none; } }
`;

function formatValue(value: number | string | undefined, max: number) {
  if (typeof value !== "number" || !Number.isFinite(value) || value <= max)
    return String(value ?? "");
  return `${max}+`;
}

function isVisible(segment: NotificationBadgeSegment) {
  return segment.dot || (segment.value !== undefined && String(segment.value).length > 0);
}

export const NotificationBadge = withClassName(function NotificationBadge({
  children,
  value,
  max = 99,
  dot = false,
  tone = "neutral",
  badgeLabel,
  segments,
  ...props
}: NotificationBadgeProps) {
  const items: NotificationBadgeSegment[] = (
    segments && segments.length > 0 ? segments : [{ value, max, dot, tone, badgeLabel }]
  ).filter(isVisible);
  const label =
    badgeLabel ??
    items
      .map((item) => item.badgeLabel)
      .filter(Boolean)
      .join(", ");
  const single = items.length === 1 ? items[0] : undefined;
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:NotificationBadge"
        version="1.1.1"
        css={notificationBadgeStyles}
      />
      <span data-rcl-notification-badge {...props}>
        <span data-rcl-notification-badge-anchor>{children}</span>
        {items.length > 0 ? (
          <span
            aria-hidden="true"
            data-dot={single?.dot ? "true" : "false"}
            data-multi={items.length > 1 ? "true" : "false"}
            data-rcl-notification-badge-indicator
            data-tone={single ? (single.tone ?? tone) : undefined}
            title={label || undefined}
          >
            {single
              ? single.dot
                ? null
                : formatValue(single.value, single.max ?? max)
              : items.map((item, index) => (
                  <Fragment key={index}>
                    {index > 0 ? <span data-rcl-notification-badge-separator>·</span> : null}
                    <span
                      data-dot={item.dot ? "true" : "false"}
                      data-rcl-notification-badge-segment
                      data-tone={item.tone ?? tone}
                    >
                      {item.dot ? null : formatValue(item.value, item.max ?? max)}
                    </span>
                  </Fragment>
                ))}
          </span>
        ) : null}
      </span>
    </>
  );
});
