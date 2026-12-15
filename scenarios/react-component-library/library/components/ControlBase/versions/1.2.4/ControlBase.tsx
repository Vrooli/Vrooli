/**
 * @libraryId react-component-library:ControlBase
 * @displayName Control Base
 * @description Reusable control base component implementation for the React component library.
 * @version 1.2.4
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:ControlBase */
import { forwardRef, type ButtonHTMLAttributes, type CSSProperties, type ReactNode } from "react";
import { motionTransition } from "@vrooli/react-component-library/VisualRecipes/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export type ControlVariant =
  | "primary"
  | "secondary"
  | "ghost"
  | "danger"
  | "default"
  | "outline"
  | "destructive"
  | "info"
  | "success"
  | "warning"
  | "error"
  | "pipeline";
export type ControlSize = "xs" | "sm" | "md" | "lg" | "xl" | "icon" | "default";
export type ControlDensity = "comfortable" | "compact";
export type ControlShape = "square" | "pill";

export interface ControlBaseProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, "color"> {
  children: ReactNode;
  variant?: ControlVariant;
  size?: ControlSize;
  density?: ControlDensity;
  shape?: ControlShape;
  /**
   * Opt out of the coarse-pointer tap-target floor. Only for controls packed
   * into a deliberately dense strip where the caller owns hit testing; a
   * control that opts out stays at its rung's size on touch screens too.
   */
  denseTapTarget?: boolean;
}

/**
 * Text on a solid status fill. The status hues are mid-luminance, so the
 * theme's white primary foreground falls under 4.5:1 on info, success and
 * warning; near-black derived from the fill itself passes and stays on-hue.
 */
const onSolid = (token: string) => `color-mix(in srgb, var(${token}) 8%, black)`;

const variantStyles: Record<ControlVariant, CSSProperties> = {
  primary: {
    background: "var(--color-primary)",
    borderColor: "var(--color-primary)",
    color: "var(--color-primary-foreground)",
  },
  secondary: {
    background: "var(--color-surface)",
    borderColor: "var(--color-border)",
    color: "var(--color-foreground)",
  },
  ghost: {
    background: "transparent",
    borderColor: "transparent",
    color: "var(--color-foreground)",
  },
  danger: {
    background: "var(--color-danger)",
    borderColor: "var(--color-danger)",
    color: "var(--color-primary-foreground)",
  },
  default: {
    background: "var(--color-primary)",
    borderColor: "var(--color-primary)",
    color: "var(--color-primary-foreground)",
  },
  outline: {
    background: "var(--color-surface)",
    borderColor: "var(--color-border)",
    color: "var(--color-foreground)",
  },
  destructive: {
    background: "var(--color-danger)",
    borderColor: "var(--color-danger)",
    color: "var(--color-primary-foreground)",
  },
  info: {
    background: "var(--color-info)",
    borderColor: "var(--color-info)",
    color: onSolid("--color-info"),
  },
  success: {
    background: "var(--color-success)",
    borderColor: "var(--color-success)",
    color: onSolid("--color-success"),
  },
  warning: {
    background: "var(--color-warning)",
    borderColor: "var(--color-warning)",
    color: onSolid("--color-warning"),
  },
  error: {
    background: "var(--color-danger)",
    borderColor: "var(--color-danger)",
    color: "var(--color-primary-foreground)",
  },
  pipeline: {
    background: "var(--color-primary)",
    borderColor: "var(--color-primary)",
    color: "var(--color-primary-foreground)",
  },
};

const sizeStyles: Record<ControlSize, CSSProperties> = {
  xs: {
    minBlockSize: "var(--control-size-xs)",
    paddingInline: "var(--space-2xs)",
    fontSize: "var(--text-label-size)",
    lineHeight: "var(--text-label-line)",
  },
  sm: {
    minBlockSize: "var(--control-size-sm)",
    paddingInline: "var(--space-xs)",
    fontSize: "var(--text-body-sm-size)",
    lineHeight: "var(--text-body-sm-line)",
  },
  md: {
    minBlockSize: "var(--control-size-md)",
    paddingInline: "var(--space-sm)",
    fontSize: "var(--text-body-size)",
    lineHeight: "var(--text-body-line)",
  },
  lg: {
    minBlockSize: "var(--control-size-lg)",
    paddingInline: "var(--space-md)",
    fontSize: "var(--text-body-size)",
    lineHeight: "var(--text-body-line)",
  },
  xl: {
    minBlockSize: "var(--control-size-xl)",
    paddingInline: "var(--space-lg)",
    fontSize: "var(--text-body-size)",
    lineHeight: "var(--text-body-line)",
  },
  icon: {
    minBlockSize: "var(--control-size-icon)",
    minInlineSize: "var(--control-size-icon)",
    paddingInline: "var(--space-2xs)",
    fontSize: "var(--text-body-size)",
  },
  default: {
    minBlockSize: "var(--control-size-md)",
    paddingInline: "var(--space-sm)",
    fontSize: "var(--text-body-size)",
    lineHeight: "var(--text-body-line)",
  },
};

// Component recipes use one host-attribute of specificity. This beats browser
// and Tailwind control resets while consumer utility classes, which mount
// later, can still override an equal-specificity default.
function recipeRules(attribute: string, recipes: Record<string, CSSProperties>) {
  return Object.entries(recipes)
    .map(([value, declarations]) => {
      const css = Object.entries(declarations)
        .map(
          ([property, declaration]) =>
            `${property.replace(/[A-Z]/g, (letter) => `-${letter.toLowerCase()}`)}: ${declaration};`,
        )
        .join(" ");
      return `[data-rcl-control]:where([${attribute}="${value}"]) { ${css} }`;
    })
    .join("\n");
}

const styleSheet = `
${recipeRules("data-control-variant", variantStyles)}
${recipeRules("data-control-size", sizeStyles)}
[data-rcl-control]:where([data-control-density="comfortable"]) { gap: var(--space-2xs); }
[data-rcl-control]:where([data-control-density="compact"]) { gap: var(--space-3xs); }
[data-rcl-control]:where([data-control-shape="pill"]) { border-radius: var(--radius-pill); }
[data-rcl-control]:where([data-control-shape="square"]) { border-radius: var(--radius-control); }
[data-rcl-control] { font-weight: 650; letter-spacing: var(--text-label-tracking, 0.005em); cursor: pointer; user-select: none; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-inline-size: 0; max-inline-size: 100%; -webkit-tap-highlight-color: transparent; transition: ${motionTransition(["transform", "filter", "box-shadow", "background-color", "border-color", "color"])}; }
@media (hover: hover) and (pointer: fine) { [data-rcl-control]:hover:not(:disabled) { filter: brightness(1.06) saturate(1.04); transform: translateY(calc(var(--space-3xs) * -0.25)); box-shadow: var(--elev-raised); } }
[data-rcl-control]:active:not(:disabled) { filter: brightness(0.98); transform: scale(0.97); transition-duration: var(--dur-instant); }
/* The tap target is the control's business, not each call site's. A pointer
   that cannot be precise raises every rung below the comfortable target to it;
   a mouse keeps the rung's own density. Only the real box grows, so the row
   reflows around it instead of neighbouring hit areas overlapping. Rungs at or
   above the target carry no marker and are left alone, so xl stays 48px. */
@media (pointer: coarse) {
  [data-rcl-control]:where([data-control-below-tap-target][data-rcl-tap-target="comfortable"]) {
    min-block-size: var(--tap-target-min);
    min-inline-size: var(--tap-target-min);
  }
}
[data-rcl-control][data-rcl-pending="true"] { cursor: progress; } [data-rcl-control]:disabled { cursor: not-allowed; opacity: max(var(--opacity-disabled), .68); }
`;
// Resolved block size per rung, stated once so the DOM marking and the
// catalog's geometry contract read the same numbers. A rung below the
// comfortable tap target marks itself, and the stylesheet raises a marked
// control to the target on coarse pointers only. Library code must
// not branch on bundler-injected environment to decide whether to say so:
// `import.meta.env` exists only under Vite and vite-node, so any such branch
// is a render-time TypeError in the browsers this component actually ships to.
const tapTargetMinimum = 44;
const sizePixels: Record<ControlSize, number> = {
  xs: 32,
  sm: 36,
  md: 40,
  lg: 44,
  xl: 48,
  icon: 40,
  default: 40,
};

export const ControlBase = forwardRef<HTMLButtonElement, ControlBaseProps>(function ControlBase(
  {
    children,
    className,
    denseTapTarget = false,
    density = "comfortable",
    disabled,
    shape = "square",
    size = "md",
    style,
    type = "button",
    variant = "primary",
    ...props
  },
  ref,
) {
  useLibraryStyleSheet("react-component-library:ControlBase", "1.2.4", styleSheet);
  const testId = (props as ControlBaseProps & { "data-testid"?: string })["data-testid"];
  const belowTapTarget = sizePixels[size] < tapTargetMinimum;
  return (
    <button
      {...props}
      ref={ref}
      type={type}
      disabled={disabled}
      data-testid={testId ?? "react-component-library:ControlBase"}
      data-rcl-control="true"
      data-control-density={density}
      data-control-shape={shape}
      data-control-size={size}
      data-control-variant={variant}
      data-control-below-tap-target={belowTapTarget ? "true" : undefined}
      data-rcl-tap-target={denseTapTarget ? "dense" : "comfortable"}
      className={className}
      style={style}
    >
      {children}
    </button>
  );
});
