import { createContext, useContext, useMemo, useReducer, type ReactNode } from "react";
import type { InboxItemKind } from "../model/inbox";
import type { IsoDate } from "../model/time";

/**
 * Everything that floats over a page — drawers, popovers, the capture palette,
 * the focus scope, the phone "You" sheet and the schedule preview ("ghost") —
 * is one explicit state machine. Pages ask for transitions; the shell renders.
 */

export type DrawerState =
  | { kind: "task"; id: string }
  | { kind: "event"; id: string }
  | { kind: "eventEditor"; id?: string }
  | { kind: "inbox"; id: string }
  /** Give work a time; `inbox` marks `id` as an Inbox item of that kind (an app's request), decided by triage. */
  | { kind: "place"; id: string; inbox?: InboxItemKind }
  | { kind: "routines" }
  | { kind: "whatif" }
  /** A Nutrition Planner proposal carried in the Calendar address; `key` is its command key. */
  | { kind: "nutrition"; key: string };

/** A popover anchored at app-relative coordinates. `key` identifies its content. */
export type PopoverState = { key: string; x: number; y: number; range?: readonly [number, number] };

/** One previewed block of the schedule preview. */
export type GhostBlock = { date: IsoDate; start: number; minutes: number };
/**
 * The schedule preview: where the place drawer would put a task. `picking`
 * means the next press on a calendar column chooses the time.
 */
export type GhostState = { taskId: string; title: string; blocks: GhostBlock[]; picking?: boolean };

export type OverlayState = {
  drawer: DrawerState | null;
  pop: PopoverState | null;
  palette: { seed: string } | null;
  focusOpen: boolean;
  sheet: "you" | null;
  ghost: GhostState | null;
  /** The preview follows the owner to Calendar: the next page change keeps the place drawer and preview. */
  carry: boolean;
};

const CLOSED: OverlayState = { drawer: null, pop: null, palette: null, focusOpen: false, sheet: null, ghost: null, carry: false };

type Action =
  | { type: "drawer"; drawer: DrawerState | null }
  | { type: "pop"; pop: PopoverState | null }
  | { type: "togglePop"; pop: PopoverState }
  | { type: "palette"; seed: string | null }
  | { type: "focus"; open: boolean }
  | { type: "sheet"; sheet: "you" | null }
  | { type: "ghost"; ghost: GhostState | null; carry?: boolean }
  | { type: "escape" }
  | { type: "reset" };

function reduce(s: OverlayState, a: Action): OverlayState {
  switch (a.type) {
    case "drawer":
      return { ...s, drawer: a.drawer, palette: null, pop: null, ghost: a.drawer?.kind === "place" ? s.ghost : null };
    case "pop":
      return { ...s, pop: a.pop };
    case "togglePop":
      return { ...s, pop: s.pop?.key === a.pop.key ? null : a.pop };
    case "palette":
      return { ...s, palette: a.seed === null ? null : { seed: a.seed }, drawer: a.seed === null ? s.drawer : null, sheet: null };
    case "focus":
      return { ...s, focusOpen: a.open, palette: a.open ? null : s.palette, drawer: a.open ? null : s.drawer };
    case "sheet":
      return { ...s, sheet: a.sheet };
    case "ghost":
      return { ...s, ghost: a.ghost, carry: !!a.carry && !!a.ghost };
    case "escape":
      // Closes the topmost layer only.
      if (s.palette) return { ...s, palette: null };
      if (s.pop) return { ...s, pop: null };
      if (s.drawer) return { ...s, drawer: null, ghost: null };
      if (s.focusOpen) return { ...s, focusOpen: false };
      if (s.sheet) return { ...s, sheet: null };
      return s;
    case "reset":
      return s.carry ? { ...CLOSED, drawer: s.drawer, ghost: s.ghost } : CLOSED;
  }
}

type Overlays = OverlayState & {
  openDrawer: (d: DrawerState) => void;
  closeDrawer: () => void;
  togglePop: (key: string, anchor: Element, opts?: PopOptions) => void;
  closePop: () => void;
  openPalette: (seed?: string) => void;
  closePalette: () => void;
  setFocusOpen: (open: boolean) => void;
  setSheet: (sheet: "you" | null) => void;
  setGhost: (ghost: GhostState | null) => void;
  /** Shows the preview on Calendar, keeping the place drawer open across the move there. */
  previewOnCalendar: (ghost: GhostState) => void;
  escape: () => void;
  reset: () => void;
};

const OverlayContext = createContext<Overlays | null>(null);

/** Width of the wide panels (Calendars, Display) and of ordinary popovers. */
const POP_WIDTH = { wide: 380, normal: 330 } as const;

/** `width`: a popover whose class sets its own width (so it is kept inside the app). */
export type PopOptions = { wide?: boolean; width?: number; range?: readonly [number, number] };

/** Places a popover under its anchor, inside the app's bounds. */
function anchorPop(key: string, anchor: Element, opts: PopOptions): PopoverState | null {
  const app = document.getElementById("app")?.getBoundingClientRect();
  if (!app) return null;
  const r = anchor.getBoundingClientRect();
  const w = opts.width ?? (opts.wide ? POP_WIDTH.wide : POP_WIDTH.normal);
  let x = opts.wide ? r.right - app.left - w : r.left - app.left;
  x = Math.max(10, Math.min(x, app.width - w - 10));
  let y = r.bottom - app.top + 8;
  if (!opts.wide) y = Math.min(y, app.height - 320);
  if (opts.wide && document.body.classList.contains("phone")) x = 10;
  return { key, x, y, range: opts.range };
}

type OverlayActions = Omit<Overlays, keyof OverlayState>;

export function OverlayProvider({ children }: { children: ReactNode }) {
  const [state, dispatch] = useReducer(reduce, CLOSED);
  // Actions never change identity, so effects can depend on them safely.
  const actions = useMemo<OverlayActions>(() => ({
    openDrawer: (drawer) => dispatch({ type: "drawer", drawer }),
    closeDrawer: () => dispatch({ type: "drawer", drawer: null }),
    togglePop: (key, anchor, opts = {}) => {
      const pop = anchorPop(key, anchor, opts);
      if (pop) dispatch({ type: "togglePop", pop });
    },
    closePop: () => dispatch({ type: "pop", pop: null }),
    openPalette: (seed = "") => dispatch({ type: "palette", seed }),
    closePalette: () => dispatch({ type: "palette", seed: null }),
    setFocusOpen: (open) => dispatch({ type: "focus", open }),
    setSheet: (sheet) => dispatch({ type: "sheet", sheet }),
    setGhost: (ghost) => dispatch({ type: "ghost", ghost }),
    previewOnCalendar: (ghost) => dispatch({ type: "ghost", ghost, carry: true }),
    escape: () => dispatch({ type: "escape" }),
    reset: () => dispatch({ type: "reset" }),
  }), []);
  const value = useMemo<Overlays>(() => ({ ...state, ...actions }), [state, actions]);
  return <OverlayContext.Provider value={value}>{children}</OverlayContext.Provider>;
}

export function useOverlays(): Overlays {
  const value = useContext(OverlayContext);
  if (!value) throw new Error("useOverlays must be used inside OverlayProvider");
  return value;
}
