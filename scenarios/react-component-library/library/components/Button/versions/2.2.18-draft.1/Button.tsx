/**
 * @libraryId react-component-library:Button
 * @displayName Button
 * @description The primary action control: a labelled, token-bound button that acknowledges activation immediately, expresses intent through semantic variants, and keeps stable dimensions while it moves through pending, success, and failure.
 * @version 2.2.18-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Button
 * @vrooliComponentSourceSlot controls.button */
import { forwardRef, useCallback, useLayoutEffect, useState, type ButtonHTMLAttributes, type ReactNode } from "react";
import {
  type ControlBaseProps,
  type ControlDensity,
  type ControlShape,
  type ControlSize,
} from "@vrooli/react-component-library/ControlBase/1";
import { Pressable } from "@vrooli/react-component-library/Pressable/1";
import { Icon, type IconName, type IconSize } from "@vrooli/react-component-library/Icon/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import buttonAsset from "./asset.json";

const buttonStyles = `
[data-rcl-button][data-rcl-button-layout] {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-width: var(--border-thin);
  border-style: solid;
  font-weight: 600;
}
[data-rcl-button][data-rcl-button-layout]:where(:is([data-control-size="md"], [data-control-size="default"])) {
  padding-inline: var(--space-xs);
}
[data-rcl-button][data-rcl-button-layout]:where([data-control-variant="secondary"]) {
  background: var(--color-surface-muted);
  border-color: var(--color-border);
}
@media (hover: hover) and (pointer: fine) {
  [data-rcl-button][data-rcl-button-layout]:hover:not(:disabled):not(:active) {
  box-shadow: none;
  transform: none;
  }
}
[data-rcl-button]:where([data-rcl-button-layout]):focus-visible {
  outline: var(--border-strong) solid var(--color-primary);
  outline-offset: var(--space-3xs);
  box-shadow: none;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-content] {
  display: inline-grid;
  align-items: center;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) :is([data-rcl-pressable-label], [data-rcl-pressable-pending]) {
  grid-area: 1 / 1;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-pending] {
  position: static;
  gap: var(--space-2xs);
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-pending] > .rcl-visually-hidden {
  position: static !important;
  inline-size: auto !important;
  block-size: auto !important;
  margin: 0 !important;
  clip-path: none !important;
  text-overflow: ellipsis;
}
[data-rcl-button]:where([data-rcl-button-layout]:not([data-rcl-button-pending-label])) [data-rcl-pressable-pending] > .rcl-visually-hidden,
[data-rcl-button]:where([data-rcl-button-layout][data-control-size="icon"]) [data-rcl-pressable-pending] > .rcl-visually-hidden {
  position: absolute;
  inline-size: 1px;
  block-size: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}
[data-rcl-button][data-rcl-button-layout][data-rcl-pending="true"]:disabled {
  cursor: progress;
  opacity: 1;
}
[data-rcl-button]:where([data-rcl-button-layout])[data-rcl-pending="true"] [data-rcl-pressable-content] {
  min-block-size: var(--space-sm);
}
@media (prefers-reduced-motion: reduce) {
  [data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-pressable-spinner] { animation: none; }
}
[data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-button-content] { display: flex; align-items: center; justify-content: center; gap: var(--space-xs); min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-button]:where([data-rcl-button-layout])[data-control-density="compact"] [data-rcl-button-content] { gap: var(--space-2xs); }
[data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-button-content] > [data-control-slot="label"]:empty { display: none; }
[data-rcl-button-content] > [data-control-slot="icon"] { display: inline-flex; flex: 0 0 auto; color: currentColor; }
[data-rcl-button-content] > [data-control-slot="label"] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-button][data-rcl-button-wrap-label] { justify-content: flex-start; }
[data-rcl-button][data-rcl-button-wrap-label] [data-control-slot="label"] { overflow-wrap: anywhere; text-overflow: clip; white-space: normal; }
[data-rcl-button-content] > [data-control-slot="label"] > svg { vertical-align: middle; }
`;

export const BUTTON_VARIANTS = buttonAsset.axes.variant.values;
export const BUTTON_SIZES = buttonAsset.axes.size.values;
export const BUTTON_DENSITIES = buttonAsset.axes.density.values;
export const BUTTON_SHAPES = buttonAsset.axes.shape.values;

export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";
export type ButtonSize = "xs" | "sm" | "md" | "lg" | "xl" | "icon";
export type ButtonDensity = ControlDensity;
export type ButtonShape = ControlShape;

const buttonDefaults = {
  variant: buttonAsset.axes.variant.default as ButtonVariant,
  size: buttonAsset.axes.size.default as ButtonSize,
  density: buttonAsset.axes.density.default as ButtonDensity,
  shape: buttonAsset.axes.shape.default as ButtonShape,
};

export interface ButtonProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, "color"> {
  children: ReactNode;
  variant?: ButtonVariant;
  size?: ButtonSize;
  density?: ButtonDensity;
  /**
   * Opt out of the coarse-pointer tap-target floor `ControlBase` applies to
   * sub-44px sizes. Only for controls packed into a deliberately dense strip
   * where the caller owns hit testing.
   */
  denseTapTarget?: ControlBaseProps["denseTapTarget"];
  /**
   * Use the default pill for standalone actions. Use square (token-rounded
   * corners) for repeated controls in a grid or table, or a control joined
   * to a field. Keep shapes consistent within each action row.
   */
  shape?: ButtonShape;
  /** Preferred path for icons from the governed library registry. */
  iconName?: IconName;
  /** Compatibility path for custom icon content not present in the registry. */
  icon?: ReactNode;
  pending?: boolean;
  /** Optional visible progress label. Its width is reserved before activation. */
  pendingLabel?: ReactNode;
  /** Allow a long action label to wrap instead of truncating at one line. */
  wrapLabel?: boolean;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  {
    children,
    icon,
    iconName,
    pending,
    pendingLabel,
    wrapLabel = false,
    shape = buttonDefaults.shape,
    size = buttonDefaults.size,
    variant = buttonDefaults.variant,
    ...props
  },
  ref,
) {
  useLibraryStyleSheet("react-component-library:Button", "2.2.18-draft.1", buttonStyles);
  const testId = (
    props as ButtonHTMLAttributes<HTMLButtonElement> & {
      "data-testid"?: string;
    }
  )["data-testid"];
  return (
    <Pressable
      {...props}
      ref={ref}
      data-rcl-button="true"
      data-rcl-button-layout=""
      data-rcl-button-pending-label={pendingLabel != null ? "" : undefined}
      data-rcl-button-wrap-label={wrapLabel ? "" : undefined}
      data-testid={testId ?? "controls.button"}
      tone={variant}
      size={size}
      shape={shape}
      {...{
        [buttonAsset.axes.variant.attribute]: variant,
        [buttonAsset.axes.size.attribute]: size,
        [buttonAsset.axes.density.attribute]: props.density ?? buttonDefaults.density,
        [buttonAsset.axes.shape.attribute]: shape,
      }}
      pending={pending}
      pendingLabel={pendingLabel}
    >
      <span data-rcl-button-content>
        {iconName ? (
          <Icon
            name={iconName}
            size={controlIconSize(size)}
            data-testid="button-icon"
            data-control-slot="icon"
          />
        ) : icon ? (
          <span data-testid="button-icon" data-control-slot="icon" aria-hidden="true">
            {icon}
          </span>
        ) : null}
        <span data-testid="button-label" data-control-slot="label">
          {children}
        </span>
      </span>
    </Pressable>
  );
});

/**
 * Attach ref to a Button whose full wording matters to a neighboring action.
 * Use clipped to render the alternative and isClipped() at activation, since
 * a resize can precede observer delivery. Pass the visible label as content.
 */
export function useButtonLabelFit(content: ReactNode) {
  const [label, setLabel] = useState<HTMLElement | null>(null);
  const [clipped, setClipped] = useState(false);
  const ref = useCallback((button: HTMLButtonElement | null) => {
    setLabel(button?.querySelector<HTMLElement>('[data-control-slot="label"]') ?? null);
  }, []);
  const isClipped = useCallback(() => !!label &&
    (label.scrollWidth > label.clientWidth || label.scrollHeight > label.clientHeight), [label]);
  useLayoutEffect(() => {
    const measure = () => setClipped(isClipped());
    measure();
    if (!label) return;
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(label);
    // A new font can change intrinsic text width without resizing the slot.
    const fonts = label.ownerDocument.fonts;
    fonts?.addEventListener("loadingdone", measure);
    return () => {
      observer?.disconnect();
      fonts?.removeEventListener("loadingdone", measure);
    };
  }, [content, label, isClipped]);
  return { ref, clipped, isClipped };
}

function controlIconSize(size: ControlSize): IconSize {
  if (size === "xs" || size === "sm") return "sm";
  if (size === "lg" || size === "xl") return "lg";
  return "md";
}
