/**
 * @libraryId react-component-library:IconButton
 * @displayName IconButton
 * @description The compact icon-only action with a mandatory accessible name, expanded touch target beyond its visual bounds, tooltip integration, loading state, and optional toggle semantics.
 * @version 3.1.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:IconButton
 * @vrooliComponentSourceSlot controls.icon-button */
import { cn } from "@vrooli/react-component-library/ClassMerge/1";
import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from "react";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { MorphingIcon } from "@vrooli/react-component-library/MorphingIcon/3";
import type { IconMorphMode } from "@vrooli/react-component-library/useIconMorph/1";
/**
 * IconButton owns its own surface treatment rather than inheriting the shared
 * control hover recipe.
 *
 * `ControlBase` hovers with `filter: brightness(1.06)`, a `translateY` lift, and
 * `box-shadow: var(--elev-raised)`. That recipe is written for a *filled* text
 * button. Applied to a transparent icon it produces no visible surface change
 * at all — there is nothing to brighten — while still painting a drop shadow,
 * so the hover state reads as a shadow cast by nothing. The lift also makes
 * icons jitter vertically in a dense toolbar row.
 *
 * The rules below neutralise that inheritance for this control and replace it
 * with what an icon button actually needs: a real tinted surface that appears
 * on hover and deepens on press, and no geometry change whatsoever.
 */
export const iconButtonStyles = `
[data-rcl-icon-button] {
  position: relative;
  display: inline-grid;
  place-items: center;
  padding: 0;
  border-style: solid;
  border-width: var(--border-thin);
  font-weight: 400;
  letter-spacing: normal;
  transition:
    background-color var(--dur-quick) var(--ease-standard),
    border-color var(--dur-quick) var(--ease-standard),
    color var(--dur-quick) var(--ease-standard);
}

/* Neutralise the inherited text-button hover geometry. */
[data-rcl-icon-button]:hover:not(:disabled),
[data-rcl-icon-button]:active:not(:disabled) {
  filter: none;
  transform: none;
  box-shadow: none;
}

/* The tap target is the control's business, not each call site's. A pointer
   that cannot be precise gets a comfortable target without the icon growing. */
@media (pointer: coarse) {
  [data-rcl-icon-button][data-rcl-tap-target="comfortable"] {
    min-inline-size: var(--tap-target-min);
    min-block-size: var(--tap-target-min);
  }
}

/* ---- ghost: the default. No chrome at rest; a real surface on interaction. ---- */

[data-rcl-icon-button][data-rcl-surface="ghost"] {
  background: transparent;
  border-color: transparent;
  color: var(--color-muted-foreground);
}
[data-rcl-icon-button][data-rcl-surface="ghost"]:hover:not(:disabled) {
  background: color-mix(in srgb, currentColor 12%, transparent);
  color: var(--color-foreground);
}
[data-rcl-icon-button][data-rcl-surface="ghost"]:active:not(:disabled) {
  background: color-mix(in srgb, currentColor 20%, transparent);
}

/* ---- soft: a standing surface, for controls that must be findable at rest ---- */

[data-rcl-icon-button][data-rcl-surface="soft"] {
  background: color-mix(in srgb, var(--color-surface-raised) 80%, transparent);
  border-color: var(--color-border);
  color: var(--color-muted-foreground);
  backdrop-filter: blur(4px);
}
[data-rcl-icon-button][data-rcl-surface="soft"]:hover:not(:disabled) {
  background: var(--color-surface-muted);
  color: var(--color-foreground);
}
[data-rcl-icon-button][data-rcl-surface="soft"]:active:not(:disabled) {
  background: var(--color-surface-sunken);
}

/* ---- solid / danger: filled, for the rare icon-only primary or destructive ---- */

[data-rcl-icon-button][data-rcl-surface="solid"] {
  background: var(--color-primary);
  border-color: var(--color-primary);
  color: var(--color-primary-foreground);
}
[data-rcl-icon-button][data-rcl-surface="solid"]:hover:not(:disabled) {
  background: color-mix(in srgb, var(--color-primary) 88%, var(--color-foreground));
}
[data-rcl-icon-button][data-rcl-surface="danger"] {
  background: transparent;
  border-color: transparent;
  color: var(--color-danger);
}
[data-rcl-icon-button][data-rcl-surface="danger"]:hover:not(:disabled) {
  background: color-mix(in srgb, var(--color-danger) 14%, transparent);
}
[data-rcl-icon-button][data-rcl-surface="danger"]:active:not(:disabled) {
  background: color-mix(in srgb, var(--color-danger) 22%, transparent);
}

/* ---- selected: a toggle that is on, expressed once instead of per call site ---- */

[data-rcl-icon-button][aria-pressed="true"] {
  background: var(--color-accent-subtle);
  border-color: color-mix(in srgb, var(--color-accent) 40%, transparent);
  color: var(--color-accent);
}
[data-rcl-icon-button][aria-pressed="true"]:hover:not(:disabled) {
  background: color-mix(in srgb, var(--color-accent) 22%, transparent);
}

/* ---- size: the control box is a token rung, the glyph follows its own rung.
   The xs rung (32px) is the one dense toolbars are built on; without it every control
   adopted into one grows and breaks the row it joined. ---- */

[data-rcl-icon-button][data-rcl-size="xs"] { inline-size: var(--control-size-xs); block-size: var(--control-size-xs); }
[data-rcl-icon-button][data-rcl-size="sm"] { inline-size: var(--control-size-sm); block-size: var(--control-size-sm); }
[data-rcl-icon-button][data-rcl-size="md"] { inline-size: var(--control-size-md); block-size: var(--control-size-md); }
[data-rcl-icon-button][data-rcl-size="lg"] { inline-size: var(--control-size-lg); block-size: var(--control-size-lg); }
[data-rcl-icon-button][data-rcl-size="xs"] [data-rcl-icon-button-glyph],
[data-rcl-icon-button][data-rcl-size="sm"] [data-rcl-icon-button-glyph] { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
[data-rcl-icon-button][data-rcl-size="md"] [data-rcl-icon-button-glyph] { inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }
[data-rcl-icon-button][data-rcl-size="lg"] [data-rcl-icon-button-glyph] { inline-size: var(--icon-size-lg); block-size: var(--icon-size-lg); }

/* ---- shape ---- */

[data-rcl-icon-button][data-rcl-shape="circle"] { border-radius: var(--radius-pill); }
[data-rcl-icon-button][data-rcl-shape="rounded"] { border-radius: var(--radius-control); }
[data-rcl-icon-button][data-rcl-shape="square"] { border-radius: 0; }

/* The icon slot is square and centred regardless of the control's own padding,
   so a circular button is a circle rather than a stadium. */
[data-rcl-icon-button] [data-rcl-icon-button-glyph] {
  display: inline-grid;
  place-items: center;
  pointer-events: none;
}

/* The glyph dims under the spinner rather than disappearing. Hiding it
   outright meant any icon change that coincided with the pending window — the
   normal shape of "act, then load" — animated where nobody could see it. */
[data-rcl-icon-button][data-rcl-pending="true"] [data-rcl-icon-button-glyph] { opacity: .35; }
[data-rcl-icon-button-spinner] {
  position: absolute;
  inline-size: 1em;
  block-size: 1em;
  border: var(--border-strong) solid color-mix(in srgb, currentColor 28%, transparent);
  border-block-start-color: currentColor;
  border-radius: var(--radius-pill);
  animation: rcl-icon-button-spin var(--dur-moderate) linear infinite;
}
@keyframes rcl-icon-button-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) {
  [data-rcl-icon-button-spinner] { animation-duration: 2.4s; }
}
`;
/**
 * 3.1.1 — the swap starts before paint.
 *
 * Reported from a frame-by-frame screen recording: pressing the toggle showed
 * the *incoming* icon for a single frame, snapped back to the outgoing one, and
 * only then morphed forward. React commits new children and lets the browser
 * paint before passive effects run, so the frame between commit and effect
 * showed the new icon unhidden. The transition now starts in a layout effect.
 *
 * 3.1.0 — `swapIdentity`, so a control that moves between parents still animates.
 *
 * Found in adoption: web-console's view toggle is rendered from two different
 * parents — floating over the terminal in one mode, inline in the messages
 * toolbar in the other. Switching views therefore unmounts it from one subtree
 * and mounts it in the other, and the fresh instance has no memory of the icon
 * it was showing, so the swap was skipped every time. It looked like the morph
 * was broken; the control was simply new on every toggle.
 *
 * 3.0.2 — an `xs` rung, and pending no longer swallows an icon swap.
 *
 * Two defects found in adoption:
 *
 *   - The scale started at `sm` (36px), but `--control-size-xs` (32px) exists
 *     and real toolbars are built on it. A 32px strip had no rung to adopt, so
 *     every converted control in it grew and stopped matching its neighbours.
 *   - `pending` hid the whole glyph, and a caller whose icon changes *as* the
 *     pending window opens — which is the normal shape of "switch view, then
 *     load it" — played its entire swap animation behind `visibility: hidden`.
 *     The spinner now overlays the glyph instead of replacing it, so a swap
 *     that coincides with a pending window is still seen.
 *
 * 3.0.1 — takes MorphingIcon 3.0.1, whose stylesheet reaches consumers.
 *
 * 3.0.0 paired with MorphingIcon 3.0.0, which shipped its layering rules as a
 * side-effect `.css` import. That import is dropped when the primitive is
 * reached transitively through a package subpath, which is exactly how this
 * component reaches it — so the morph frame stacked below the live icon
 * instead of overlaying it, and the live icon was never hidden. The defect was
 * invisible in MorphingIcon's own stories, where it is the bundle entry.
 *
 * 3.0.0 — an icon button rather than a square text button.
 *
 * 2.x forwarded to `Pressable`/`ControlBase` with `shape="square"` hard-coded
 * and `variant="ghost"` as the default. Those two choices interact badly:
 * `ControlBase`'s hover is `filter: brightness()` plus a lift and a shadow,
 * written for a filled surface, so a transparent icon button hovered with no
 * visible surface change and a drop shadow cast by nothing. The evidence that
 * this was wrong is that every adopter overrode it — both call sites in
 * web-console passed `variant="secondary"` and re-declared the tap target by
 * hand.
 *
 * What changed:
 *   - Circular by default, with the shape exposed. 2.x could not express a
 *     circle at all; `--radius-control` is 6px.
 *   - `ghost` paints a real tinted surface on hover and a deeper one on press,
 *     and nothing moves. `soft` is the standing-surface treatment one prop away.
 *   - `selected` sets `aria-pressed` and its own surface, replacing hand-rolled
 *     `data-active` plus inline styles at the call site.
 *   - The comfortable tap target is honoured on coarse pointers, so call sites
 *     stop patching `min-h-11 min-w-11`.
 *   - The icon animates whenever it changes, with no call-site work.
 *
 * Migration from 2.x: `variant` still accepts the old names. `secondary` and
 * `outline` map to `soft`, `primary`/`default` to `solid`, `danger` and its
 * synonyms to `danger`, and everything else to `ghost`.
 */

export type IconButtonSurface = "ghost" | "soft" | "solid" | "danger";
/**
 * Three corner families. `circle` is `--radius-pill`, `rounded` is
 * `--radius-control`, `square` is a literal 0 radius.
 *
 * `Button` expresses the same decision with a different vocabulary: its `pill`
 * is this `circle`, and its `square` is this `rounded`. Nothing on `Button`
 * corresponds to this `square` (0 radius), which exists for controls that butt
 * flush against a bounding edge. The overlap is a known wart — when a Button
 * and an IconButton sit in the same row, pair `pill`/`circle` or
 * `square`/`rounded`, never one of each.
 */
export type IconButtonShape = "circle" | "rounded" | "square";
export type IconButtonSize = "xs" | "sm" | "md" | "lg";

/** 2.x variant names, kept so existing call sites compile unchanged. */
export type LegacyIconButtonVariant =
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

const SURFACE_BY_LEGACY: Record<LegacyIconButtonVariant, IconButtonSurface> = {
  ghost: "ghost",
  secondary: "soft",
  outline: "soft",
  info: "soft",
  success: "soft",
  warning: "soft",
  pipeline: "soft",
  primary: "solid",
  default: "solid",
  danger: "danger",
  destructive: "danger",
  error: "danger",
};

/**
 * The glyph rung handed to MorphingIcon. `xs` and `sm` share the 16px glyph;
 * only the control box differs between them.
 */
const MORPH_SIZE: Record<IconButtonSize, "sm" | "md" | "lg"> = {
  xs: "sm",
  sm: "sm",
  md: "md",
  lg: "lg",
};

export interface IconButtonProps
  extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, "color" | "children"> {
  /** Required: an icon-only control has no other accessible name. */
  "aria-label": string;
  /** The icon. Swapping it animates; see `morph`. */
  children: ReactNode;
  surface?: IconButtonSurface;
  /** @deprecated Use `surface`. Mapped onto the four real surfaces. */
  variant?: LegacyIconButtonVariant;
  /**
   * ── Choosing a shape ──────────────────────────────────────────────────────
   *
   * Same doctrine as `Button`, stated in full on that component's `shape`
   * prop. Translated into this vocabulary:
   *
   *     circle is for controls that ACT. rounded is for controls that REPEAT.
   *
   * `rounded` is the exception, and it has three cases:
   *
   *   S1  keypad   Identical controls tiled in a strip or grid, sized by the
   *                grid rather than by their own glyph — a key row, an arrow
   *                cluster, a header icon strip aligned to a list below it.
   *   S2  column   One control repeated once per row down a list or table —
   *                a delete per profile, a reorder pair per pane.
   *   S3  welded   The control shares a border with a field: an `InputGroup`
   *                trailing action, a Send attached to a `Textarea`.
   *
   * Everything else is a `circle`: a lone close or refresh, an action over
   * media, a control floating in a pill-shaped dock. Never mix corner families
   * inside a single action row.
   *
   * For a ghost icon button the shape is only ever painted as the hover and
   * pressed halo, so this prop decides the halo, not a resting outline. That
   * makes it easy to under-think — a round halo in a text-aligned table row
   * still reads wrong even though nothing is visible at rest.
   *
   * The default is `circle`, unlike `Button`, whose default is `square`
   * (== this `rounded`). That asymmetry is historical, not doctrinal: 2.x
   * hard-coded `shape="square"` and could not express a round icon button at
   * all, so 3.0 made the round case reachable and default. Read it as "the
   * library already thinks a lone icon button is round", not as a rule that
   * icon buttons differ from text buttons.
   *
   * @default "circle"
   */
  shape?: IconButtonShape;
  size?: IconButtonSize;
  /**
   * Toggle state. Sets `aria-pressed`, which is what actually communicates a
   * toggle to assistive technology — a coloured background alone does not.
   */
  selected?: boolean;
  pending?: boolean;
  pendingLabel?: string;
  /**
   * How an icon change animates. `auto` (default) animates every swap and
   * upgrades to a path morph only when the two glyphs measure compatible;
   * `none` swaps instantly.
   */
  morph?: IconMorphMode;
  /**
   * A stable identity for this control, so an icon change still animates when
   * the control remounts. Needed when a layout renders the same logical control
   * from different parents per mode; without it React discards the instance and
   * the swap is silently skipped. Must be unique among controls.
   */
  swapIdentity?: string;
  /**
   * Identity of the current icon. Defaults to the child's component identity,
   * which separates icons from any library without call-site work. Supply it
   * when one component renders different art from its props.
   */
  iconKey?: string;
  /** Suppress the native tooltip that otherwise mirrors `aria-label`. */
  disableTooltip?: boolean;
  /**
   * Opt out of the coarse-pointer tap-target floor. Only for controls packed
   * into a deliberately dense strip where the caller owns hit testing.
   */
  denseTapTarget?: boolean;
}

/**
 * `withClassName` is deliberately not used here.
 *
 * That helper wraps the component in a plain function component, which cannot
 * receive a ref — a `ref` passed by a caller lands on the wrapper and is
 * silently dropped. An icon button is exactly the control callers need a handle
 * on: to focus it after a dialog closes, to anchor a popover, to measure it.
 * `Pressable` and `ControlBase` set the precedent of forwarding directly, and
 * this component owns a single host element, so the class seam is just `cn()`
 * on the root.
 */
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  {
    "aria-label": ariaLabel,
    children,
    surface,
    // The deprecation shim itself: this is the one place that must still
    // read `variant`, precisely so 2.x call sites keep working.
    // eslint-disable-next-line @typescript-eslint/no-deprecated
    variant,
    shape = "circle",
    size = "md",
    selected,
    pending = false,
    pendingLabel = "Working…",
    morph = "auto",
    iconKey,
    swapIdentity,
    disableTooltip = false,
    denseTapTarget = false,
    className,
    disabled,
    style,
    title,
    type = "button",
    "aria-pressed": ariaPressed,
    "aria-busy": ariaBusy,
    ...props
  },
  ref,
) {
  useLibraryStyleSheet("react-component-library:IconButton", "3.1.9", iconButtonStyles);

  const resolvedSurface: IconButtonSurface =
    surface ?? (variant ? SURFACE_BY_LEGACY[variant] : "ghost");

  return (
    <button
      data-testid="controls.icon-button"
      {...props}
      ref={ref}
      type={type}
      className={cn(className)}
      style={style}
      aria-label={ariaLabel}
      title={disableTooltip ? undefined : (title ?? ariaLabel)}
      disabled={disabled || pending}
      aria-busy={ariaBusy ?? (pending || undefined)}
      // `selected` is a toggle; leaving it undefined keeps the button a plain
      // action rather than announcing an unpressed toggle that does not exist.
      aria-pressed={ariaPressed ?? (selected === undefined ? undefined : selected)}
      data-rcl-icon-button=""
      data-rcl-surface={resolvedSurface}
      data-rcl-shape={shape}
      data-rcl-size={size}
      data-rcl-pending={pending ? "true" : "false"}
      data-rcl-tap-target={denseTapTarget ? "dense" : "comfortable"}
    >
      <span data-rcl-icon-button-glyph="">
        <MorphingIcon
          morph={morph}
          iconKey={iconKey}
          swapIdentity={swapIdentity}
          size={MORPH_SIZE[size]}
        >
          {children}
        </MorphingIcon>
      </span>
      {pending ? (
        <>
          <span aria-hidden="true" data-rcl-icon-button-spinner="" />
          <span className="rcl-visually-hidden" aria-live="polite">
            {pendingLabel}
          </span>
        </>
      ) : null}
    </button>
  );
});
