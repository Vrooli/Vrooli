/**
 * @libraryId react-component-library:Badge
 * @displayName Badge
 * @description The compact status or metadata primitive with semantic variants, counters, overflow handling, and meaning carried by more than colour alone.
 * @version 1.0.5
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Badge
 * @vrooliComponentSourceSlot primitives.badge */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import type { CSSProperties, HTMLAttributes, ReactNode } from "react";
import "./Badge.css";

const variants = {
  neutral: ["neutral", "soft"],
  default: ["neutral", "soft"],
  secondary: ["neutral", "soft"],
  primary: ["primary", "solid"],
  info: ["info", "soft"],
  success: ["success", "soft"],
  warning: ["warning", "soft"],
  danger: ["danger", "soft"],
  destructive: ["danger", "soft"],
  error: ["danger", "soft"],
  outline: ["neutral", "outline"],
  staged: ["success", "soft"],
  unstaged: ["warning", "soft"],
  untracked: ["neutral", "soft"],
  conflict: ["danger", "soft"],
  active: ["info", "solid"],
  paused: ["warning", "solid"],
  ghost: ["neutral", "ghost"],
} as const;

export type BadgeVariant = keyof typeof variants;
export type BadgeSize = "default" | "sm" | "lg";
export interface BadgeProps extends HTMLAttributes<HTMLSpanElement> {
  variant?: BadgeVariant;
  tone?: "neutral" | "info" | "success" | "warning" | "danger";
  size?: BadgeSize;
  color?: string;
  onClick?: () => void;
  onRemove?: () => void;
  removeLabel?: string;
  children?: ReactNode;
}

export const Badge = withClassName(function Badge({
  variant,
  tone,
  size = "default",
  color,
  onClick,
  onRemove,
  removeLabel = "Remove",
  children,
  style,
  "aria-label": ariaLabel,
  ...props
}: BadgeProps) {
  const [resolvedTone, appearance] = variant
    ? variants[variant]
    : ([tone ?? "neutral", "soft"] as const);
  const interactive = Boolean(onClick || onRemove);
  return (
    <span
      data-testid="primitives.badge"
      data-rcl-badge
      data-tone={resolvedTone}
      data-appearance={appearance}
      data-size={size}
      data-custom-color={color ? "true" : undefined}
      data-interactive={interactive || undefined}
      role={interactive ? "group" : "status"}
      aria-label={
        ariaLabel ?? (!interactive ? `Status: ${variant ?? tone ?? "default"}` : undefined)
      }
      style={{ ...style, ...(color ? ({ "--badge-custom-color": color } as CSSProperties) : {}) }}
      {...props}
    >
      {onClick ? (
        <button
          type="button"
          className="rcl-badge__action"
          aria-label={ariaLabel}
          onClick={onClick}
        >
          {children}
        </button>
      ) : (
        children
      )}
      {onRemove && (
        <button
          type="button"
          className="rcl-badge__remove"
          aria-label={removeLabel}
          onClick={(event) => {
            event.stopPropagation();
            onRemove();
          }}
        >
          ×
        </button>
      )}
    </span>
  );
});
