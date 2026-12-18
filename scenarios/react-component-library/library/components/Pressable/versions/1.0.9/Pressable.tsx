/**
 * @libraryId react-component-library:Pressable
 * @displayName Pressable
 * @description The canonical interaction primitive unifying pointer, touch, and keyboard activation with pressed, hovered, focus-visible, selected, disabled, and busy state exposed as stable data attributes.
 * @version 1.0.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Pressable
 * @vrooliComponentSourceSlot controls.pressable */
import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import {
  ControlBase,
  type ControlBaseProps,
  type ControlDensity,
  type ControlShape,
  type ControlSize,
  type ControlVariant,
} from "@vrooli/react-component-library/ControlBase/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

const pressableStyles = `
[data-rcl-control][data-rcl-pressable] { max-inline-size: 100%; }
[data-rcl-pressable-content] { position: relative; display: inline-flex; align-items: center; min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-pressable-label] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-pressable-pending] { display: inline-flex; align-items: center; gap: var(--space-2xs); min-inline-size: 0; max-inline-size: 100%; overflow: hidden; white-space: nowrap; }
[data-rcl-pressable-pending] { position: absolute; inset: 0; justify-content: center; visibility: hidden; white-space: nowrap; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-label] { visibility: hidden; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-pending] { visibility: visible; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) [data-rcl-pressable-content] { display: inline-grid; align-items: center; justify-items: center; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) :is([data-rcl-pressable-label], [data-rcl-pressable-pending]) { grid-area: 1 / 1; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) [data-rcl-pressable-pending] { position: static; }
[data-rcl-control][data-control-size="icon"] [data-rcl-pressable-pending] > span:not([data-rcl-pressable-spinner]) { position: absolute; }
[data-rcl-pressable-spinner] { inline-size: var(--space-sm); block-size: var(--space-sm); flex: 0 0 auto; border: var(--border-strong) solid color-mix(in srgb, currentColor 28%, transparent); border-block-start-color: currentColor; border-radius: var(--radius-pill); animation: rcl-pressable-spin var(--dur-moderate) linear infinite; }
[data-rcl-control][data-rcl-pressable][data-rcl-pending="true"][aria-disabled="true"]:not(:disabled):active {
  filter: none;
  transform: none;
}
@media (hover: hover) and (pointer: fine) { [data-rcl-control][data-rcl-pressable][data-rcl-pending="true"][aria-disabled="true"]:not(:disabled):hover { filter: none; transform: none; } }
@keyframes rcl-pressable-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { [data-rcl-pressable-spinner] { animation: none; } }
`;

export interface PressableProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children"> {
  children: ReactNode;
  pending?: boolean;
  /** Keep a pending action keyboard-focusable while blocking repeat activation. */
  retainFocusWhilePending?: boolean;
  pendingLabel?: ReactNode;
  /** Show the pending label visually while reserving the original label width. */
  pendingLabelPresentation?: "announced" | "visual";
  tone?: ControlVariant;
  size?: ControlSize;
  density?: ControlDensity;
  shape?: ControlShape;
  /**
   * Opt out of the coarse-pointer tap-target floor `ControlBase` applies to
   * sub-44px sizes. Only for controls packed into a deliberately dense strip
   * where the caller owns hit testing.
   */
  denseTapTarget?: ControlBaseProps["denseTapTarget"];
}

export const Pressable = forwardRef<HTMLButtonElement, PressableProps>(function Pressable(
  {
    pending = false,
    retainFocusWhilePending = false,
    pendingLabel = "Working…",
    pendingLabelPresentation = "announced",
    tone = "primary",
    children,
    disabled,
    onClickCapture,
    "aria-busy": ariaBusy,
    "aria-disabled": ariaDisabled,
    size,
    density,
    shape,
    style,
    ...props
  },
  ref,
) {
  const variant: ControlVariant = tone;
  const focusablePending = pending && retainFocusWhilePending && !disabled;
  const showPendingLabel = pendingLabelPresentation === "visual" && size !== "icon";
  useLibraryStyleSheet("react-component-library:Pressable", "1.0.9", pressableStyles);
  return (
    <ControlBase
      data-testid="controls.pressable"
      {...props}
      disabled={disabled || (pending && !focusablePending)}
      aria-busy={focusablePending || (ariaBusy ?? (pending || undefined))}
      aria-disabled={focusablePending || (ariaDisabled ?? (disabled || pending || undefined))}
      onClickCapture={
        focusablePending
          ? (event) => {
              event.preventDefault();
              event.stopPropagation();
            }
          : onClickCapture
      }
      variant={variant}
      size={size}
      density={density}
      shape={shape}
      data-rcl-pressable="true"
      data-rcl-pending={pending ? "true" : "false"}
      data-rcl-pending-presentation={pendingLabelPresentation}
      ref={ref}
      style={style}
    >
      <span data-rcl-pressable-content>
        <span data-rcl-pressable-label aria-hidden={pending && size !== "icon"}>
          {children}
        </span>
        <span
          data-rcl-pressable-pending
          aria-hidden={!pending || size === "icon"}
          aria-live="polite"
        >
          <span aria-hidden="true" data-rcl-pressable-spinner />
          <span className={showPendingLabel ? undefined : "rcl-visually-hidden"}>
            {pendingLabel}
          </span>
        </span>
      </span>
    </ControlBase>
  );
});
