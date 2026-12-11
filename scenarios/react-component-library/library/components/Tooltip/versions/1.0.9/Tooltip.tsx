/**
 * @libraryId react-component-library:Tooltip
 * @displayName Tooltip
 * @description The concise explanatory overlay with hover intent, keyboard activation, an explicit touch policy, shared delay grouping, collision handling, and description rather than label semantics.
 * @version 1.0.9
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
  useMemo,
  useRef,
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
[data-rcl-tooltip-content] { position: absolute; inset-block-end: calc(100% + var(--space-2xs)); inset-inline-start: 50%; z-index: var(--layer-tooltip); inline-size: max-content; max-inline-size: min(18rem, calc(100vw - (var(--space-lg) * 2))); padding: var(--space-2xs) var(--space-xs); border: 1px solid color-mix(in srgb, var(--color-border-strong) 72%, transparent); border-radius: var(--radius-control); background: var(--color-foreground); color: var(--color-surface); box-shadow: var(--elev-floating); font: var(--text-caption); overflow-wrap: anywhere; pointer-events: none; transform: translateX(-50%); }
[data-rcl-tooltip-content]::after { position: absolute; inset-block-end: calc(var(--space-2xs) * -1); inset-inline-start: 50%; inline-size: var(--space-2xs); block-size: var(--space-2xs); border-inline-end: inherit; border-block-end: inherit; background: inherit; content: ""; transform: translateX(-50%) rotate(45deg); }
[data-rcl-tooltip][data-placement="bottom"] [data-rcl-tooltip-content] { inset-block-start: calc(100% + var(--space-2xs)); inset-block-end: auto; transform: translateX(-50%); }
[data-rcl-tooltip][data-placement="bottom"] [data-rcl-tooltip-content]::after { inset-block-start: calc(var(--space-2xs) * -1); inset-block-end: auto; border-inline-end: 0; border-block-end: 0; border-inline-start: inherit; border-block-start: inherit; }
[data-rcl-tooltip][data-placement="start"] [data-rcl-tooltip-content] { inset-block-start: 50%; inset-inline-end: calc(100% + var(--space-2xs)); inset-block-end: auto; inset-inline-start: auto; transform: translateY(-50%); }
[data-rcl-tooltip][data-placement="start"] [data-rcl-tooltip-content]::after { inset-block-start: 50%; inset-block-end: auto; inset-inline-end: calc(var(--space-2xs) * -1); inset-inline-start: auto; border-inline-start: 0; border-block-start: inherit; border-inline-end: inherit; border-block-end: inherit; transform: translateY(-50%) rotate(-45deg); }
[data-rcl-tooltip][data-placement="end"] [data-rcl-tooltip-content] { inset-block-start: 50%; inset-inline-start: calc(100% + var(--space-2xs)); inset-block-end: auto; transform: translateY(-50%); }
[data-rcl-tooltip][data-placement="end"] [data-rcl-tooltip-content]::after { inset-block-start: 50%; inset-block-end: auto; inset-inline-start: calc(var(--space-2xs) * -1); inset-block-end: auto; transform: translateY(-50%) rotate(135deg); }


`;

export type TooltipPlacement = "top" | "bottom" | "start" | "end";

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
      placement,
    }),
    [cancelTimers, id, open, placement, scheduleClose, scheduleOpen, setOpen],
  );
  return (
    <TooltipContext.Provider value={context}>
      <span data-testid="overlays.tooltip" data-rcl-tooltip data-placement={placement}>
        <StyleSheet libraryId="react-component-library:Tooltip" version="1.0.9" css={styles} />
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
  // A tooltip with nothing to say has no accessible name, so it is not rendered at all.
  if (children === null || children === undefined || children === false || children === "")
    return null;
  return (
    <Presence present={context.open} duration="quick" initial={false} as="span">
      <span {...props} id={context.contentId} role="tooltip" data-rcl-tooltip-content>
        {children}
      </span>
    </Presence>
  );
});

export const TooltipParts = { Trigger: TooltipTrigger, Content: TooltipContent };

export default Tooltip;
