/**
 * @libraryId react-component-library:BottomSheet
 * @displayName BottomSheet
 * @description The mobile-first drawer with snap points, drag handle, keyboard avoidance, scroll handoff between sheet and content, velocity-aware settling, and accessible non-gesture controls.
 * @version 1.3.11
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import {
  OverlayActionBar,
  type OverlayActionList,
} from "@vrooli/react-component-library/OverlayActionBar/1";
import type { ReactNode, RefObject } from "react";
import { Portal } from "@vrooli/react-component-library/Portal/1";
import { Icon } from "@vrooli/react-component-library/Icon/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { useOverlaySurface } from "@vrooli/react-component-library/useOverlaySurface/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
export const bottomSheetStyles = `
[data-rcl-bottom-sheet] { position: fixed; inset: 0; z-index: var(--layer-modal); display: grid; align-items: end; pointer-events: none; }
[data-rcl-bottom-sheet][data-avoid-keyboard] { inset: auto; inset-inline-start: var(--rcl-viewport-offset-left, 0px); inset-block-start: var(--rcl-viewport-offset-top, 0px); inline-size: var(--rcl-viewport-width, 100vw); block-size: var(--rcl-viewport-height, 100dvh); }

.rcl-bottom-sheet__backdrop { position: absolute; inset: 0; margin: 0; padding: 0; border: 0; background: var(--color-scrim); pointer-events: auto; opacity: 1; transition: opacity var(--dur-quick) var(--ease-standard); }
[data-rcl-bottom-sheet][data-state="closed"] .rcl-bottom-sheet__backdrop { opacity: 0; }

.rcl-bottom-sheet__panel { position: relative; box-sizing: border-box; display: flex; flex-direction: column; inline-size: 100%; max-block-size: calc(100% - var(--rcl-safe-top, 0px) - var(--overlay-drawer-top-gap)); overflow: hidden; border: var(--border-hairline) solid var(--color-border); border-block-end: 0; border-radius: var(--radius-sheet) var(--radius-sheet) 0 0; background: var(--color-surface-raised); color: var(--color-foreground); box-shadow: var(--elev-modal); pointer-events: auto; transition: transform var(--dur-quick) var(--ease-standard); animation: rcl-bottom-sheet-enter var(--dur-moderate) var(--ease-enter); }
.rcl-bottom-sheet__panel[data-dragging="true"] { transition: none; will-change: transform; }
[data-rcl-bottom-sheet][data-state="closed"] .rcl-bottom-sheet__panel { transform: translateY(100%); animation: none; }
@keyframes rcl-bottom-sheet-enter { from { transform: translateY(100%); } }

.rcl-bottom-sheet__grabber { position: absolute; z-index: 1; inset-block-start: 0; inset-inline: 0; margin-inline: auto; inline-size: min(60%, 12rem); min-block-size: var(--tap-target-min); display: grid; justify-items: center; align-content: start; padding: var(--space-2xs) 0 0; margin-block: 0; border: 0; background: transparent; color: inherit; touch-action: none; cursor: grab; }
.rcl-bottom-sheet__grabber[data-rcl-overlay-dragging="true"] { cursor: grabbing; }
.rcl-bottom-sheet__grabber > span { inline-size: var(--overlay-grabber-inline); block-size: var(--overlay-grabber-block); border-radius: var(--radius-pill); background: var(--color-border-strong); }

.rcl-bottom-sheet__header, .rcl-bottom-sheet__footer { flex: 0 0 auto; display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-sm); padding: var(--space-sm) var(--space-md); }
.rcl-bottom-sheet__header { border-block-end: var(--border-hairline) solid var(--color-border); }
.rcl-bottom-sheet__footer { border-block-start: var(--border-hairline) solid var(--color-border); padding-block-end: calc(var(--space-sm) + var(--rcl-safe-bottom, 0px)); }
.rcl-bottom-sheet__header > *:first-child { min-inline-size: 0; }
.rcl-bottom-sheet__header > *:last-child { display: flex; flex: 0 0 auto; align-items: center; gap: var(--space-3xs); }
.rcl-bottom-sheet__title-group:has([data-rcl-bottom-sheet-leading]) { display: flex; align-items: center; gap: var(--space-2xs); }
[data-rcl-bottom-sheet-leading] { display: flex; flex: 0 0 auto; }
.rcl-bottom-sheet__header h2 { min-inline-size: 0; margin: 0; font: var(--text-heading); }
.rcl-bottom-sheet__header h2, .rcl-bottom-sheet__subheader, .rcl-bottom-sheet__footer-content { overflow-wrap: break-word; }
/* A grid of shrinkable columns, not a flex row: a bare text footer is an anonymous item whose minimum is its longest word, and only a track that may shrink lets that word wrap. */
.rcl-bottom-sheet__footer-content { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, auto); flex: 1 1 auto; align-items: start; justify-content: space-between; gap: var(--space-sm); min-inline-size: 0; }

.rcl-bottom-sheet__subheader { flex: 0 0 auto; min-block-size: 0; border-block-end: var(--border-hairline) solid var(--color-border); }

.rcl-bottom-sheet__content { flex: 1 1 auto; min-block-size: 0; overflow: auto; overscroll-behavior: contain; padding-block-end: var(--rcl-safe-bottom, 0px); }
[data-rcl-bottom-sheet][data-content-padding="comfortable"] .rcl-bottom-sheet__content { padding: var(--space-md); padding-block-end: calc(var(--space-md) + var(--rcl-safe-bottom, 0px)); }
[data-rcl-bottom-sheet][data-has-footer] .rcl-bottom-sheet__content { padding-block-end: 0; }
[data-rcl-bottom-sheet][data-has-footer][data-content-padding="comfortable"] .rcl-bottom-sheet__content { padding-block-end: var(--space-md); }

.rcl-bottom-sheet__panel [data-icon] { flex: 0 0 auto; inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }

/* The sheet owns the strip beneath it. An installed iOS 26 app paints nothing
   of its own below the viewport it reports (see useViewportEnvironment 1.1.0);
   that strip shows the page canvas, so while the sheet is open the canvas takes
   the sheet's surface and reads as the sheet continuing to the edge. WebKit
   paints it from the <html> background with the <body> background blended over
   it, so both are coloured: <html> alone is hidden by any opaque body (1.3.1). */
/* LayerManager publishes this flag only on sheet/drawer open and close.
   No descendant query: transcript edits must not invalidate the page canvas. */
@media not all and (min-width: 48rem) {
  html[data-rcl-overlay-canvas],
  html[data-rcl-overlay-canvas] body { background-color: var(--color-surface-raised); }
}

@media (min-width: 48rem) {
  [data-rcl-bottom-sheet] { padding: var(--space-xs); padding-block-end: max(var(--space-xs), var(--rcl-safe-bottom, 0px)); }
  [data-rcl-bottom-sheet][data-avoid-keyboard] { padding-block-end: var(--space-xs); }
  .rcl-bottom-sheet__panel { inline-size: min(100%, 42rem); margin-inline: auto; border-block-end: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-sheet); }
  [data-rcl-bottom-sheet][data-state="closed"] .rcl-bottom-sheet__panel { transform: translateY(calc(100% + var(--space-xs))); }
  .rcl-bottom-sheet__footer { padding-block-end: var(--space-sm); }
  .rcl-bottom-sheet__content { padding-block-end: 0; }
  [data-rcl-bottom-sheet][data-content-padding="comfortable"] .rcl-bottom-sheet__content { padding: var(--space-md); }
}
`;
/** Padding applied to the sheet's own scroll region. */
export type BottomSheetContentPadding = "comfortable" | "none";

/** Inputs to {@link BottomSheet}. */
export interface BottomSheetProps {
  open: boolean;
  onOpenChange?: (open: boolean) => void;
  onClose?: () => void;
  title: ReactNode;
  ariaLabel?: string;
  children: ReactNode;
  /** A control before the title in reading order, such as Back within a flow. */
  headerLeading?: ReactNode;
  headerActions?: ReactNode;
  /** A full-bleed, non-scrolling band between the header and the scroll region. */
  subheader?: ReactNode;
  footer?: ReactNode;
  /** Declarative actions use the shared one-row footer contract. */
  actions?: OverlayActionList;
  closeLabel: string;
  /** Accessible name for the grabber. Defaults to `closeLabel`. */
  grabberLabel?: string;
  /** Also render a close button beside the header actions. */
  showCloseButton?: boolean;
  /**
   * `none` (the default) hands the full content box to the caller, which then
   * owns its own gutters. This is the default because most content already
   * carries its own padding — a list with its own row insets, a split layout,
   * an editor sized to the box — and a surface gutter on top of that reads as
   * a double gutter, not as breathing room. `comfortable` opts back in to a
   * uniform pad for the plain-prose case. Scrolling stays with the sheet
   * either way; a caller that needs a fixed band above the scroll region uses
   * `subheader` rather than nesting a second scroller.
   */
  contentPadding?: BottomSheetContentPadding;
  avoidKeyboard?: boolean;
  initialFocusRef?: RefObject<HTMLElement | null>;
  returnFocusRef?: RefObject<HTMLElement | null>;
  testId?: string;
  className?: string;
  panelClassName?: string;
  contentClassName?: string;
  backdropClassName?: string;
}

const classes = (...values: Array<string | undefined>) => values.filter(Boolean).join(" ");

/**
 * A sheet anchored to the bottom edge, sized to its content up to the usable
 * viewport, and dismissed by dragging its grabber downward.
 *
 * Its height and bottom inset come from the `BaseStyles` host viewport
 * contract rather than `100dvh` and `env(safe-area-inset-bottom)`, so an
 * application that manages its own scrolling or keyboard handling gets a sheet
 * that agrees with the rest of its chrome.
 */
export function BottomSheet({
  open,
  onOpenChange,
  onClose,
  title,
  ariaLabel,
  children,
  headerLeading,
  headerActions,
  subheader,
  footer,
  actions,
  closeLabel,
  grabberLabel,
  showCloseButton = false,
  contentPadding = "none",
  avoidKeyboard = false,
  initialFocusRef,
  returnFocusRef,
  testId = "overlays.bottom-sheet",
  className,
  panelClassName,
  contentClassName,
  backdropClassName,
}: BottomSheetProps) {
  useLibraryStyleSheet("react-component-library:BottomSheet", "1.3.11", bottomSheetStyles);
  const overlay = useOverlaySurface({
    open,
    onOpenChange: (next) => {
      onOpenChange?.(next);
      if (!next) onClose?.();
    },
    modal: true,
    kind: "sheet",
    dismiss: { escape: true, backdrop: true, swipe: "bottom" },
    initialFocusRef,
    returnFocusRef,
  });
  if (!overlay.present) return null;
  return (
    <Portal>
      <div
        {...overlay.rootProps}
        data-rcl-bottom-sheet
        data-avoid-keyboard={avoidKeyboard || undefined}
        data-content-padding={contentPadding}
        data-has-footer={actions?.length || footer ? "" : undefined}
        className={className}
        data-state={overlay.state}
      >
        <button
          type="button"
          data-testid={`${testId}.backdrop`}
          aria-label={closeLabel}
          className={classes("rcl-bottom-sheet__backdrop", backdropClassName)}
          {...overlay.backdropProps}
        />
        <section
          {...overlay.surfaceProps}
          data-testid={testId}
          role="dialog"
          aria-modal="true"
          aria-label={ariaLabel ?? (typeof title === "string" ? title : closeLabel)}
          className={classes("rcl-bottom-sheet__panel", panelClassName)}
        >
          <button
            {...overlay.grabberProps}
            data-testid={`${testId}.grabber`}
            aria-label={grabberLabel ?? closeLabel}
            className="rcl-bottom-sheet__grabber"
          >
            <span aria-hidden />
          </button>
          <header className="rcl-bottom-sheet__header">
            <div className="rcl-bottom-sheet__title-group">
              {headerLeading != null && <div data-rcl-bottom-sheet-leading>{headerLeading}</div>}
              <h2>{title}</h2>
            </div>
            <div>
              {headerActions}
              {showCloseButton ? (
                <IconButton
                  data-testid={`${testId}.close`}
                  aria-label={closeLabel}
                  size="lg"
                  onClick={overlay.close}
                >
                  <Icon name="close" />
                </IconButton>
              ) : null}
            </div>
          </header>
          {subheader ? (
            <div data-testid={`${testId}.subheader`} className="rcl-bottom-sheet__subheader">
              {subheader}
            </div>
          ) : null}
          <div className={classes("rcl-bottom-sheet__content", contentClassName)}>{children}</div>
          {actions?.length || footer ? (
            <footer className="rcl-bottom-sheet__footer">
              <div className="rcl-bottom-sheet__footer-content">
                {actions?.length ? <OverlayActionBar actions={actions} /> : footer}
              </div>
            </footer>
          ) : null}
        </section>
      </div>
    </Portal>
  );
}
