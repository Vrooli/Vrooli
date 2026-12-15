/**
 * @libraryId react-component-library:Alert
 * @displayName Alert
 * @description The local semantic message surface for information, success, warning, or error, carrying a title, description, optional actions, dismissal, and meaning that survives without colour.
 * @version 1.0.9-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:Alert */
import { type CSSProperties, type ReactNode } from "react";
import { Icon, type IconName } from "@vrooli/react-component-library/Icon/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import alertAsset from "./asset.json";

export const ALERT_TONES = alertAsset.axes.tone.values;
export type AlertTone = "info" | "success" | "warning" | "danger";
const defaultTone = alertAsset.axes.tone.default as AlertTone;

export interface AlertProps {
  tone?: AlertTone;
  /** Announce only messages inserted to report a new change. Omit for persistent page content. */
  announce?: "polite" | "assertive";
  title: string;
  description?: ReactNode;
  descriptionAs?: "span" | "div";
  actions?: ReactNode;
  dismissible?: boolean;
  dismissLabel?: string;
  onDismiss?: () => void;
  className?: string;
  style?: CSSProperties;
}

const toneCopy: Record<
  AlertTone,
  { label: string; icon: IconName | "warning" }
> = {
  info: { label: "Information", icon: "chevronRight" },
  success: { label: "Success", icon: "check" },
  warning: { label: "Warning", icon: "warning" },
  danger: { label: "Error", icon: "close" },
};

const styles = `
[data-rcl-alert] { --rcl-alert-accent: var(--color-primary); --rcl-alert-surface: color-mix(in srgb, var(--rcl-alert-accent) 8%, var(--color-surface)); --rcl-alert-border: color-mix(in srgb, var(--rcl-alert-accent) 32%, var(--color-border)); min-inline-size: 0; box-sizing: border-box; display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: start; gap: var(--space-sm); padding: var(--space-md); border: 1px solid var(--rcl-alert-border); border-inline-start: 4px solid var(--rcl-alert-accent); border-radius: var(--radius-panel); background: var(--rcl-alert-surface); color: var(--color-foreground); box-shadow: var(--elev-flat); }
[data-rcl-alert][data-tone="success"] { --rcl-alert-accent: var(--color-success); }
[data-rcl-alert][data-tone="warning"] { --rcl-alert-accent: var(--color-warning); }
[data-rcl-alert][data-tone="danger"] { --rcl-alert-accent: var(--color-danger); }
[data-rcl-alert-icon] { display: grid; place-items: center; inline-size: var(--space-xl); block-size: var(--space-xl); flex: 0 0 auto; border-radius: var(--radius-control); background: color-mix(in srgb, var(--rcl-alert-accent) 16%, transparent); color: var(--rcl-alert-accent); }
[data-rcl-alert-icon] svg { inline-size: var(--icon-size-md); block-size: var(--icon-size-md); stroke-width: 2.5; }
[data-rcl-alert-mark] { font-size: var(--text-lg); font-weight: 800; line-height: 1; }
[data-rcl-alert-title] { color: var(--color-foreground); font-weight: 750; }
[data-rcl-alert-description] { color: var(--color-muted-foreground); line-height: 1.5; }
[data-rcl-alert-actions] { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2xs); margin-block-start: var(--space-xs); }
[data-rcl-alert-actions] > * { min-block-size: var(--tap-target-min); }
[data-rcl-alert-close] { display: grid; place-items: center; inline-size: var(--tap-target-min); block-size: var(--tap-target-min); margin: calc(var(--space-2xs) * -1) calc(var(--space-2xs) * -1) 0 0; border: 0; border-radius: var(--radius-control); background: transparent; color: var(--color-muted-foreground); cursor: pointer; }
[data-rcl-alert-close]:hover { background: color-mix(in srgb, currentColor 10%, transparent); color: var(--color-foreground); }
[data-rcl-alert-close] svg { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
@media (max-width: 30rem) { [data-rcl-alert] { grid-template-columns: auto minmax(0, 1fr); padding: var(--space-sm); } [data-rcl-alert-close] { grid-column: 2; grid-row: 1; justify-self: end; } [data-rcl-alert-content] { padding-inline-end: var(--space-2xs); } [data-rcl-alert-actions] { grid-column: 2; } }

`;

export const Alert = withClassName(function Alert({
  tone = defaultTone,
  announce,
  title,
  description,
  descriptionAs = "span",
  actions,
  dismissible = false,
  dismissLabel = "Dismiss message",
  onDismiss,
  className,
  style,
}: AlertProps) {
  const copy = toneCopy[tone];
  const role = announce === "assertive" ? "alert" : announce === "polite" ? "status" : undefined;

  return (
    <div
      data-rcl-alert
      {...{ [alertAsset.axes.tone.attribute]: tone }}
      data-rcl-alert-role={role}
      role={role}
      aria-live={announce}
      aria-atomic={announce ? "true" : undefined}
      className={className}
      style={style}
    >
      <StyleSheet libraryId="react-component-library:Alert" version="1.0.9-draft.1" css={styles} />
      <div data-rcl-alert-icon aria-label={copy.label} role="img">
        {copy.icon === "warning" ? <span data-rcl-alert-mark aria-hidden="true">!</span> : <Icon name={copy.icon} />}
      </div>
      <Stack data-rcl-alert-content gap="3xs">
        <Text as="strong" data-rcl-alert-title>
          {title}
        </Text>
        {description && (
          <Text as={descriptionAs} data-rcl-alert-description>
            {description}
          </Text>
        )}
        {actions && <div data-rcl-alert-actions>{actions}</div>}
      </Stack>
      {dismissible && (
        <button
          data-testid="feedback.alert"
          type="button"
          data-rcl-alert-close
          aria-label={dismissLabel}
          onClick={onDismiss}
        >
          <Icon name="close" />
        </button>
      )}
    </div>
  );
});
