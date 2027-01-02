/**
 * @libraryId react-component-library:SwipeActions
 * @displayName SwipeActions
 * @description Reveals bounded row actions through a staged swipe while preserving keyboard and handedness behavior.
 * @version 1.4.4
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:SwipeActions
 * @vrooliComponentSourceSlot patterns.swipe-actions */
import { forwardRef, useCallback, useEffect, useId, useRef, type ReactNode } from "react";

import { cn } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { useControllableState } from "@vrooli/react-component-library/useControllableState/1";
import { useGestureDirection } from "@vrooli/react-component-library/useHandedness/1";
import { useSwipeGesture } from "@vrooli/react-component-library/useSwipeGesture/2";
export const swipeActionsStyles = `
/* Clipped with overflow:clip rather than overflow:hidden, and the pair is
   deliberate. Hidden establishes a block formatting context, which contains a
   child's bottom margin instead of letting it collapse out; a consumer whose
   row carries its own margin then makes this box taller than the face on top
   of it, and the action track -- which spans the full box -- shows through the
   difference as a stripe under every row. Clip does not establish that context,
   so the margin collapses away as it normally would and the track can never
   exceed the face it sits behind. Hidden stays first as the fallback for
   engines that do not know clip. */
[data-rcl-swipe-actions] { position: relative; overflow: hidden; overflow: clip; isolation: isolate; }

/* The row is the one descendant of a swipe-enabled SidebarShell that must keep
   horizontal pointer movement. The shell locks every child to pan-y so a drag
   down its nav list still scrolls; data-rcl-pan-x is the opt-out it publishes
   for children that genuinely claim the inline axis. */
[data-rcl-swipe-actions][data-swipe="true"] { touch-action: pan-y; }
/* The action buttons too, not just the row box. The drag can begin anywhere on
   the row -- once the actions are revealed they occupy most of it, and a
   dismiss that only works on the shrinking sliver of face left over is a
   dismiss the user cannot find. A button left at the default touch-action lets
   the browser claim horizontal panning and cancel the gesture mid-drag. */
[data-rcl-swipe-actions][data-swipe="true"] * { touch-action: pan-y; }

[data-rcl-swipe-actions-track] {
  position: absolute; inset-block: 0; display: flex; align-items: stretch;
  z-index: 0;
}
[data-rcl-swipe-actions-track][data-side="left"] { inset-inline-start: 0; flex-direction: row-reverse; }
[data-rcl-swipe-actions-track][data-side="right"] { inset-inline-end: 0; }

[data-rcl-swipe-action] {
  display: flex; flex-direction: column; align-items: center; justify-content: center;
  gap: var(--space-3xs);
  border: 0; cursor: pointer;
  padding-inline: var(--space-2xs); min-inline-size: 0; max-inline-size: 10rem;
  font: inherit; font-size: var(--text-xs); font-weight: var(--weight-medium);
  background: var(--color-surface-muted); color: var(--color-foreground);
}
[data-rcl-swipe-action] > span { flex: 0 0 auto; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-swipe-action][data-tone="primary"] { background: var(--color-primary); color: var(--color-primary-foreground); }
/* --color-danger-foreground is danger-toned text on a NEUTRAL surface: it mixes
   the danger hue INTO the foreground, so setting it on a danger background
   paints the label nearly the colour it sits on. What survived was a dim smear
   that reads as a disabled control. --color-danger-foreground-inverse is the
   token for text ON danger, and is the one AlertDialog and
   UndoableDestructiveAction already use for exactly this pairing. */
[data-rcl-swipe-action][data-tone="destructive"] { background: var(--color-danger); color: var(--color-danger-foreground-inverse); }
[data-rcl-swipe-action]:focus-visible { outline: var(--focus-ring-width) solid var(--color-focus-ring); outline-offset: calc(var(--focus-ring-width) * -1); }
[data-rcl-swipe-action][data-armed="true"] { filter: brightness(1.12); }

/* Closed actions are inert rather than merely covered. A button hidden behind
   the face is still in the tab order and still announced, which would offer a
   screen-reader user a control they cannot see and cannot meaningfully undo. */
[data-rcl-swipe-actions][data-open="false"] [data-rcl-swipe-action] { pointer-events: none; }

[data-rcl-swipe-actions-face] {
  position: relative; z-index: 1;
  background: var(--color-surface);
  transform: translateX(0);
  will-change: auto;
}
[data-rcl-swipe-actions-face][data-settling="true"] {
  transition: transform var(--dur-quick) var(--ease-standard);
}
[data-rcl-swipe-actions-face][data-dragging="true"] { transition: none; will-change: transform; }

/* The global reduced-motion reset collapses transition-duration, but the
   library ships no stylesheet of its own, so a consuming app that never added
   that reset would still animate. Declaring it here keeps the settle honest
   without depending on an app-level contract the package cannot enforce. */
@media (prefers-reduced-motion: reduce) {
  [data-rcl-swipe-actions-face][data-settling="true"] { transition-duration: 0.01ms; }
}
`;
export type SwipeActionTone = "neutral" | "primary" | "destructive";

export interface SwipeAction {
  /** Stable identity, also used to build the action's test id. */
  id: string;
  /** Visible text. Also the accessible name when only an icon is shown. */
  label: string;
  icon?: ReactNode;
  tone?: SwipeActionTone;
  onSelect: () => void;
}

export interface SwipeActionsProps {
  /**
   * Ordered nearest-first: the first action arms soonest.
   *
   * The same array should feed the surface's menu. A swipe is an accelerator,
   * never the only route to an action — it is invisible, undiscoverable, and
   * unreachable by keyboard, switch, and screen-reader users. Two or three
   * entries is the practical ceiling before the track stops being readable.
   */
  actions: readonly SwipeAction[];
  children: ReactNode;
  /**
   * What a past-threshold release means. `rest` holds the row open so the user
   * can choose; `commit` fires the armed action immediately.
   *
   * Prefer `rest` when the actions are heterogeneous, when one of them is
   * destructive, or when only one direction is available because an ancestor
   * drawer owns the other.
   */
  releaseMode?: "rest" | "commit";
  /** Width of a single action, in pixels. Also the first stage's threshold. */
  actionWidth?: number;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  disabled?: boolean;
  /** Accessible name for the revealed group. */
  label?: string;
  /**
   * Whether an action's `label` is drawn on the track.
   *
   * "hidden" is only honoured for actions that supply an `icon` — an action
   * with neither a visible label nor a mark would be a blank coloured slab.
   * The label is still the button's accessible name either way, so hiding it
   * costs a screen-reader user nothing.
   *
   * Worth hiding when the track carries two or three familiar marks and the
   * words are what make it unreadable at a glance; worth keeping when an
   * action is destructive and rarely used, where the word IS the warning.
   */
  actionLabels?: "show" | "hidden";
  className?: string;
  contentClassName?: string;
  testId?: string;
}

const DEFAULT_ACTION_WIDTH = 76;
/** A stage arms a little before its slot is fully uncovered, so the commit point
 *  is reached where the action has become readable rather than pixel-exact. */
const ARM_RATIO = 0.62;

export const SwipeActions = forwardRef<HTMLDivElement, SwipeActionsProps>(function SwipeActions(
  {
    actions,
    children,
    releaseMode = "rest",
    actionWidth = DEFAULT_ACTION_WIDTH,
    open,
    defaultOpen = false,
    onOpenChange,
    disabled = false,
    label,
    actionLabels = "show",
    className,
    contentClassName,
    testId = "patterns.swipe-actions",
  }: SwipeActionsProps,
  forwardedRef,
) {
  const rootRef = useRef<HTMLDivElement | null>(null);
  const faceRef = useRef<HTMLDivElement>(null);
  const groupId = useId();
  const [isOpen, setIsOpen] = useControllableState({
    value: open,
    defaultValue: defaultOpen,
    onChange: onOpenChange,
  });

  // Reveal runs away from the edge an anchored drawer sits against, so a row
  // inside a swipe-to-close sidebar can never contend with it: the two live on
  // opposite signs of the same axis and the sign alone says which was meant.
  const { direction, sign } = useGestureDirection("reveal", { elementRef: rootRef });

  const enabled = !disabled && actions.length > 0;
  const travel = actions.length * actionWidth;
  const stages = actions.map((_, index) => (index + 1) * actionWidth * ARM_RATIO);

  const openRef = useRef(isOpen);
  openRef.current = isOpen;

  /**
   * While the actions are showing, this row claims the inline axis outright.
   *
   * A row inside a swipe-to-close drawer shares its pointer stream with the
   * drawer, and the two want opposite directions -- which is what keeps them
   * from contending while the row is shut. Once the actions are open that
   * symmetry breaks: putting them away travels the same way as dismissing the
   * drawer, so both would act on one drag.
   *
   * The claim is published as an attribute rather than enforced by stopping
   * propagation. Stopping it does not work here and is worth recording: React
   * dispatches from its root container, so calling stopPropagation on a
   * synthetic event also stops the native one at the root -- before it reaches
   * the window listeners this component's own gesture runs on. The row would
   * silence the drawer and itself in the same stroke, leaving the actions stuck
   * open. An attribute lets an ancestor decline the gesture without touching
   * delivery.
   */

  /**
   * Whether the gesture in flight has claimed the inline axis.
   *
   * The drag can begin on an action button, so a button has to tell a tap from
   * the start of a dismiss. Movement only reaches `onMove` after the axis has
   * locked, which makes this true for real drags and false for taps.
   */
  const movedRef = useRef(false);

  const paint = useCallback((translate: number, dragging: boolean) => {
    const face = faceRef.current;
    if (!face) return;
    face.dataset.dragging = dragging ? "true" : "false";
    face.dataset.settling = dragging ? "false" : "true";
    face.style.transform = translate === 0 ? "" : `translateX(${String(translate)}px)`;
  }, []);

  // Keep the rendered offset in step with `open` whenever it changes for a
  // reason other than the gesture — a controlled parent closing the row, or a
  // sibling row opening. Without this the face can be left stranded mid-travel
  // by an inline transform that no stylesheet rule can override.
  useEffect(() => {
    paint(isOpen ? travel * sign : 0, false);
  }, [isOpen, travel, sign, paint]);

  const close = useCallback(() => {
    if (openRef.current) setIsOpen(false);
    else paint(0, false);
  }, [setIsOpen, paint]);

  const { onPointerDown } = useSwipeGesture({
    direction,
    stages,
    releaseMode,
    disabled: !enabled,
    startOffset: () => (openRef.current ? travel : 0),
    onMove: ({ translate }) => {
      movedRef.current = true;
      paint(translate, true);
    },
    onRelease: (release) => {
      if (release.outcome === "commit") {
        const armed = actions[Math.max(0, release.stage - 1)];
        paint(0, false);
        if (openRef.current) setIsOpen(false);
        armed?.onSelect();
        return;
      }
      if (release.outcome === "rest") {
        paint(travel * sign, false);
        if (!openRef.current) setIsOpen(true);
        return;
      }
      if (release.outcome === "abort") {
        // An abort restores whatever was on screen when the drag began, rather
        // than assuming closed: the platform taking a gesture away should leave
        // the surface as it found it. It must never perform the armed action.
        if (release.startedOpen) paint(travel * sign, false);
        else close();
        return;
      }
      close();
    },
  });

  const runAction = (action: SwipeAction) => {
    close();
    action.onSelect();
  };

  return (
    <>
      <StyleSheet
        libraryId="react-component-library:SwipeActions"
        version="1.4.4"
        css={swipeActionsStyles}
      />
      <div
        ref={(node) => {
          rootRef.current = node;
          if (typeof forwardedRef === "function") forwardedRef(node);
          else if (forwardedRef)
            (forwardedRef as unknown as { current: HTMLDivElement | null }).current = node;
        }}
        data-testid={testId}
        data-rcl-swipe-actions=""
        data-open={isOpen ? "true" : "false"}
        data-swipe={enabled ? "true" : undefined}
        data-reveal={direction}
        // The escape hatch a swipe-enabled SidebarShell publishes for children
        // that own the inline axis. Without it every ancestor rule pins this
        // subtree to pan-y and the browser cancels the drag as a scroll.
        {...(enabled ? { "data-rcl-pan-x": "" } : {})}
        // Read by an ancestor that owns its own inline gesture -- SidebarShell
        // declines any drag beginning inside a claiming descendant, for that
        // whole drag, so the drawer stays put while the actions are put away.
        {...(isOpen ? { "data-rcl-gesture-claim": "" } : {})}
        // The whole row, not just the face. Once the actions are revealed they
        // cover most of the row, so a dismiss bound to the face alone leaves the
        // user grabbing at a sliver.
        onPointerDown={
          enabled
            ? (event) => {
                movedRef.current = false;
                onPointerDown(event);
              }
            : undefined
        }
        className={cn(className)}
      >
        <div
          data-rcl-swipe-actions-track=""
          data-side={direction === "right" ? "left" : "right"}
          id={groupId}
          role="group"
          aria-label={label}
          aria-hidden={isOpen ? undefined : true}
          style={{ inlineSize: travel }}
        >
          {actions.map((action) => (
            <button
              key={action.id}
              type="button"
              data-testid={`${testId}.action.${action.id}`}
              data-rcl-swipe-action=""
              data-tone={action.tone ?? "neutral"}
              style={{ inlineSize: actionWidth }}
              tabIndex={isOpen ? 0 : -1}
              aria-label={action.label}
              onClick={(event) => {
                // A pointer click that follows a drag is the tail of that drag,
                // not a press. Keyboard activation reports `detail` 0 and has no
                // gesture behind it, so it is always honoured -- suppressing on
                // the moved flag alone would silently swallow Enter on a button
                // the user had reached after any earlier swipe.
                if (event.detail > 0 && movedRef.current) return;
                runAction(action);
              }}
            >
              {action.icon}
              {/* An action with no icon always shows its word: hiding both
                  would leave a coloured slab that says nothing. */}
              {(actionLabels === "show" || !action.icon) && <span>{action.label}</span>}
            </button>
          ))}
        </div>
        <div
          ref={faceRef}
          data-testid={`${testId}.face`}
          data-rcl-swipe-actions-face=""
          aria-describedby={isOpen ? groupId : undefined}
          className={cn(contentClassName)}
        >
          {children}
        </div>
      </div>
    </>
  );
});

export default SwipeActions;
