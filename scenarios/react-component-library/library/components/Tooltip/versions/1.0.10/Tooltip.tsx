/**
 * @libraryId react-component-library:Tooltip
 * @displayName Tooltip
 * @description The concise explanatory overlay with hover intent, keyboard activation, an explicit touch policy, shared delay grouping, collision handling, and description rather than label semantics.
 * @version 1.0.10
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import {
  Children,
  cloneElement,
  createContext,
  createElement,
  isValidElement,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type FocusEvent,
  type HTMLAttributes,
  type KeyboardEvent,
  type MutableRefObject,
  type PointerEvent,
  type ReactElement,
  type ReactNode,
} from "react";
import { Presence } from "@vrooli/react-component-library/Presence/1";
import { useControllableState } from "@vrooli/react-component-library/useControllableState/1";

const styles = `
[data-rcl-tooltip] { position: relative; display: inline-flex; max-inline-size: 100%; vertical-align: middle; }
[data-rcl-tooltip-trigger] { max-inline-size: 100%; }
[data-rcl-tooltip-content] { position: absolute; inset-block-end: calc(100% + var(--space-2xs)); inset-inline-start: 50%; z-index: var(--layer-tooltip); inline-size: max-content; max-inline-size: var(--rcl-tooltip-max, min(18rem, calc(100vw - (var(--space-lg) * 2)))); padding: var(--space-2xs) var(--space-xs); border: 1px solid color-mix(in srgb, var(--color-border-strong) 72%, transparent); border-radius: var(--radius-control); background: var(--color-foreground); color: var(--color-surface); box-shadow: var(--elev-floating); font: var(--text-caption); overflow-wrap: break-word; pointer-events: none; transform: translateX(calc(-50% + var(--rcl-tooltip-shift, 0px))); }
[data-rcl-tooltip-content]::after { position: absolute; inset-block-end: calc(var(--space-2xs) * -1); inset-inline-start: calc(50% - var(--rcl-tooltip-shift, 0px)); inline-size: var(--space-2xs); block-size: var(--space-2xs); border-inline-end: inherit; border-block-end: inherit; background: inherit; content: ""; transform: translateX(-50%) rotate(45deg); }
[data-rcl-tooltip-content][data-side="bottom"] { inset-block-start: calc(100% + var(--space-2xs)); inset-block-end: auto; transform: translateX(calc(-50% + var(--rcl-tooltip-shift, 0px))); }
[data-rcl-tooltip-content][data-side="bottom"]::after { inset-block-start: calc(var(--space-2xs) * -1); inset-block-end: auto; border-inline-end: 0; border-block-end: 0; border-inline-start: inherit; border-block-start: inherit; }
[data-rcl-tooltip-content][data-side="start"] { inset-block-start: 50%; inset-inline-end: calc(100% + var(--space-2xs)); inset-block-end: auto; inset-inline-start: auto; transform: translateY(-50%); }
[data-rcl-tooltip-content][data-side="start"]::after { inset-block-start: 50%; inset-block-end: auto; inset-inline-end: calc(var(--space-2xs) * -1); inset-inline-start: auto; border-inline-start: 0; border-block-start: inherit; border-inline-end: inherit; border-block-end: inherit; transform: translateY(-50%) rotate(-45deg); }
[data-rcl-tooltip-content][data-side="end"] { inset-block-start: 50%; inset-inline-start: calc(100% + var(--space-2xs)); inset-block-end: auto; transform: translateY(-50%); }
[data-rcl-tooltip-content][data-side="end"]::after { inset-block-start: 50%; inset-block-end: auto; inset-inline-start: calc(var(--space-2xs) * -1); inset-block-end: auto; transform: translateY(-50%) rotate(135deg); }


`;

export type TooltipPlacement = "top" | "bottom" | "start" | "end";

const OPPOSITE: Record<TooltipPlacement, TooltipPlacement> = {
  top: "bottom",
  bottom: "top",
  start: "end",
  end: "start",
};
/** Gap between trigger and bubble, and the margin kept to the viewport edge, in px. */
const COLLISION_GAP = 8;

interface TooltipContextValue {
  contentId: string;
  triggerId: string;
  triggerRef: MutableRefObject<HTMLElement | null>;
  open: boolean;
  setOpen: (next: boolean) => void;
  scheduleOpen: () => void;
  scheduleClose: () => void;
  cancelTimers: () => void;
  placement: TooltipPlacement;
  /** The placement the author asked for, before collision handling flips it. */
  requestedPlacement: TooltipPlacement;
  setFlipped: (next: boolean) => void;
}

const TooltipContext = createContext<TooltipContextValue | null>(null);

export interface TooltipProps {
  children: ReactNode;
  open?: boolean;
  defaultOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  delay?: number;
  closeDelay?: number;
  placement?: TooltipPlacement;
}

export const Tooltip = withClassName(function Tooltip({
  children,
  open: controlledOpen,
  defaultOpen = false,
  onOpenChange,
  delay = 280,
  closeDelay = 100,
  placement = "top",
}: TooltipProps) {
  const [open, setOpen] = useControllableState({
    value: controlledOpen,
    defaultValue: defaultOpen,
    onChange: onOpenChange,
  });
  const id = useId().replace(/:/g, "");
  const triggerRef = useRef<HTMLElement>(null);
  const timers = useRef<{
    open?: ReturnType<typeof setTimeout>;
    close?: ReturnType<typeof setTimeout>;
  }>({});
  const cancelTimers = useCallback(() => {
    if (timers.current.open) clearTimeout(timers.current.open);
    if (timers.current.close) clearTimeout(timers.current.close);
    timers.current = {};
  }, []);
  const scheduleOpen = useCallback(() => {
    cancelTimers();
    if (open) return;
    timers.current.open = setTimeout(() => setOpen(true), Math.max(0, delay));
  }, [cancelTimers, delay, open, setOpen]);
  const scheduleClose = useCallback(() => {
    cancelTimers();
    if (!open) return;
    timers.current.close = setTimeout(() => setOpen(false), Math.max(0, closeDelay));
  }, [cancelTimers, closeDelay, open, setOpen]);
  useEffect(() => cancelTimers, [cancelTimers]);
  // Collision handling: a side placement that has no room flips to the roomier side.
  const [flipped, setFlipped] = useState(false);
  const resolvedPlacement = flipped ? OPPOSITE[placement] : placement;
  const context = useMemo<TooltipContextValue>(
    () => ({
      contentId: `tooltip-content-${id}`,
      triggerId: `tooltip-trigger-${id}`,
      triggerRef,
      open,
      setOpen,
      scheduleOpen,
      scheduleClose,
      cancelTimers,
      placement: resolvedPlacement,
      requestedPlacement: placement,
      setFlipped,
    }),
    [cancelTimers, id, open, placement, resolvedPlacement, scheduleClose, scheduleOpen, setOpen],
  );
  return (
    <TooltipContext.Provider value={context}>
      <span data-testid="overlays.tooltip" data-rcl-tooltip data-placement={placement}>
        <StyleSheet libraryId="react-component-library:Tooltip" version="1.0.10" css={styles} />
        {children}
      </span>
    </TooltipContext.Provider>
  );
});

function useTooltipContext() {
  const value = useContext(TooltipContext);
  if (!value) throw new Error("Tooltip parts must be used inside Tooltip");
  return value;
}

export function useTooltip() {
  return useTooltipContext();
}

function mergeRefs<T>(
  ...refs: Array<((value: T | null) => void) | MutableRefObject<T | null> | undefined>
) {
  return (value: T | null) => {
    refs.forEach((ref) => {
      if (!ref) return;
      if (typeof ref === "function") ref(value);
      else ref.current = value;
    });
  };
}

function composeEvent<T extends { defaultPrevented: boolean }>(
  first: ((event: T) => void) | undefined,
  second: (event: T) => void,
) {
  return (event: T) => {
    first?.(event);
    if (!event.defaultPrevented) second(event);
  };
}

export interface TooltipTriggerProps extends HTMLAttributes<HTMLElement> {
  children: ReactNode;
  asChild?: boolean;
}

export const TooltipTrigger = withClassName(function TooltipTrigger({
  children,
  asChild = false,
  ...props
}: TooltipTriggerProps) {
  const context = useTooltipContext();
  const triggerProps = {
    ...props,
    id: context.triggerId,
    ref: mergeRefs<HTMLElement>(
      context.triggerRef,
      (props as { ref?: (value: HTMLElement | null) => void }).ref,
    ),
    "data-rcl-tooltip-trigger": true,
    "aria-describedby": context.open ? context.contentId : undefined,
    onPointerEnter: composeEvent<PointerEvent<HTMLElement>>(props.onPointerEnter, () =>
      context.scheduleOpen(),
    ),
    onPointerLeave: composeEvent<PointerEvent<HTMLElement>>(props.onPointerLeave, () =>
      context.scheduleClose(),
    ),
    onFocus: composeEvent<FocusEvent<HTMLElement>>(props.onFocus, () => {
      context.cancelTimers();
      context.setOpen(true);
    }),
    onBlur: composeEvent<FocusEvent<HTMLElement>>(props.onBlur, () => context.scheduleClose()),
    onKeyDown: composeEvent<KeyboardEvent<HTMLElement>>(props.onKeyDown, (event) => {
      if (event.key === "Escape") {
        context.cancelTimers();
        context.setOpen(false);
      }
    }),
  };
  if (asChild) {
    const child = Children.only(children);
    if (!isValidElement(child))
      throw new Error("TooltipTrigger asChild requires one element child");
    return cloneElement(child as ReactElement<Record<string, unknown>>, triggerProps);
  }
  return createElement("button", { ...triggerProps, type: "button" }, children);
});

export interface TooltipContentProps extends HTMLAttributes<HTMLSpanElement> {
  children: ReactNode;
}

export const TooltipContent = withClassName(function TooltipContent({
  children,
  ...props
}: TooltipContentProps) {
  const context = useTooltipContext();
  const nodeRef = useRef<HTMLSpanElement | null>(null);
  const { open, requestedPlacement: placement, triggerRef, setFlipped } = context;
  const place = useCallback(() => {
    const node = nodeRef.current;
    if (!node) return;
    node.style.removeProperty("--rcl-tooltip-shift");
    node.style.removeProperty("--rcl-tooltip-max");
    const viewport = document.documentElement.clientWidth;
    // The bubble is positioned against its offset parent (the Tooltip root), which
    // can be wider than the trigger, so measure that box rather than the trigger's.
    const anchor = (node.offsetParent ?? triggerRef.current)?.getBoundingClientRect();
    // No layout (a server render or a test DOM): nothing to collide with.
    if (!anchor || viewport <= 0 || (anchor.width === 0 && anchor.height === 0)) return;
    const room = viewport - COLLISION_GAP * 2;
    const width = Math.min(node.offsetWidth, room);
    if (placement === "top" || placement === "bottom") {
      const left = anchor.left + anchor.width / 2 - width / 2;
      const shift =
        Math.min(Math.max(left, COLLISION_GAP), viewport - COLLISION_GAP - width) - left;
      if (node.offsetWidth > room) node.style.setProperty("--rcl-tooltip-max", `${room}px`);
      if (shift !== 0) node.style.setProperty("--rcl-tooltip-shift", `${Math.round(shift)}px`);
      return;
    }
    const rtl = getComputedStyle(node).direction === "rtl";
    const towardLeft = (placement === "start") !== rtl;
    const before = anchor.left - COLLISION_GAP * 2;
    const after = viewport - anchor.right - COLLISION_GAP * 2;
    const preferred = towardLeft ? before : after;
    const other = towardLeft ? after : before;
    const flip = node.offsetWidth > preferred && other > preferred;
    setFlipped(flip);
    const available = Math.max(flip ? other : preferred, 0);
    if (node.offsetWidth > available) node.style.setProperty("--rcl-tooltip-max", `${available}px`);
  }, [placement, setFlipped, triggerRef]);
  const attach = useCallback(
    (node: HTMLSpanElement | null) => {
      nodeRef.current = node;
      if (node) place();
    },
    [place],
  );
  useLayoutEffect(() => {
    if (!open) {
      setFlipped(false);
      return;
    }
    place();
    // The bubble's own size settles after its styles and fonts do, and the
    // trigger can move without a window resize: place again whenever either resizes.
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(place);
    if (nodeRef.current) observer?.observe(nodeRef.current);
    if (triggerRef.current) observer?.observe(triggerRef.current);
    window.addEventListener("resize", place);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", place);
    };
  }, [children, open, place, setFlipped, triggerRef]);
  // A tooltip with nothing to say has no accessible name, so it is not rendered at all.
  if (children === null || children === undefined || children === false || children === "")
    return null;
  return (
    <Presence present={context.open} duration="quick" initial={false} as="span">
      <span
        {...props}
        ref={attach}
        id={context.contentId}
        role="tooltip"
        data-rcl-tooltip-content
        data-side={context.placement}
      >
        {children}
      </span>
    </Presence>
  );
});

export const TooltipParts = { Trigger: TooltipTrigger, Content: TooltipContent };

export default Tooltip;
