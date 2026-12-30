import { lazy, Suspense, useEffect, type ComponentType, type LazyExoticComponent } from "react";
import { useOverlays, type DrawerState } from "../state/overlays";
import { Popover } from "../ui/Popover";
import { Presence } from "../ui/Presence";

/**
 * Which component draws each drawer, popover and the capture palette. Each is
 * its own chunk, so the first page loads none of them; `usePreloadOverlays`
 * fetches them once the browser is idle, so opening one stays instant. Areas
 * register their own entries here; the host mounts whichever is open (v4
 * `#dr`, `#pop`, `#pal`).
 */

const MODULES = {
  event: () => import("./EventDrawer"),
  eventEditor: () => import("./EventEditorDrawer"),
  place: () => import("./PlaceDrawer"),
  routines: () => import("./RoutinesDrawer"),
  whatif: () => import("./WhatIfDrawer"),
  nutrition: () => import("./NutritionDrawer"),
  task: () => import("./TaskDrawer"),
  inbox: () => import("./InboxDrawer"),
  todayPops: () => import("./todayPops"),
  calendarPanels: () => import("../pages/calendar/Panels"),
  capture: () => import("./CapturePalette"),
} as const;

type ViewOf<T> = T extends ComponentType<infer P> ? ComponentType<P> : never;

/** One named export of an overlay module as a lazy component. */
function lazyView<M, K extends keyof M>(load: () => Promise<M>, name: K): LazyExoticComponent<ViewOf<M[K]>> {
  return lazy(async () => ({ default: (await load())[name] as ViewOf<M[K]> }));
}

const EventDrawer = lazyView(MODULES.event, "EventDrawer");
const EventEditorDrawer = lazyView(MODULES.eventEditor, "EventEditorDrawer");
const PlaceDrawer = lazyView(MODULES.place, "PlaceDrawer");
const RoutinesDrawer = lazyView(MODULES.routines, "RoutinesDrawer");
const WhatIfDrawer = lazyView(MODULES.whatif, "WhatIfDrawer");
const NutritionDrawer = lazyView(MODULES.nutrition, "NutritionDrawer");
const TaskDrawer = lazyView(MODULES.task, "TaskDrawer");
const InboxDrawer = lazyView(MODULES.inbox, "InboxDrawer");
const CapturePalette = lazyView(MODULES.capture, "CapturePalette");

type DrawerProps<K extends DrawerState["kind"]> = { drawer: Extract<DrawerState, { kind: K }>; closing: boolean; onClose: () => void };
type DrawerViews = { [K in DrawerState["kind"]]?: ComponentType<DrawerProps<K>> };

export const DRAWER_VIEWS: DrawerViews = {
  event: ({ drawer, closing, onClose }) => <EventDrawer id={drawer.id} closing={closing} onClose={onClose} />,
  eventEditor: ({ drawer, closing, onClose }) => <EventEditorDrawer id={drawer.id} closing={closing} onClose={onClose} />,
  place: ({ drawer, closing, onClose }) => <PlaceDrawer id={drawer.id} inbox={drawer.inbox} closing={closing} onClose={onClose} />,
  routines: ({ closing, onClose }) => <RoutinesDrawer closing={closing} onClose={onClose} />,
  whatif: ({ closing, onClose }) => <WhatIfDrawer closing={closing} onClose={onClose} />,
  nutrition: ({ closing, onClose }) => <NutritionDrawer closing={closing} onClose={onClose} />,
  task: ({ drawer, closing }) => <TaskDrawer id={drawer.id} closing={closing} />,
  inbox: ({ drawer, closing }) => <InboxDrawer id={drawer.id} closing={closing} />,
};

/** Popover content keyed by the part of `PopoverState.key` before ":"; `className` joins `.pop`. */
type PopView = { className?: string; View: ComponentType<{ id: string; onClose: () => void }> };
export const POP_VIEWS: Record<string, PopView> = {
  calpanel: { className: "calpanel", View: lazyView(MODULES.calendarPanels, "CalendarsPanel") },
  display: { className: "calpanel", View: lazyView(MODULES.calendarPanels, "DisplayPanel") },
  fit: { className: "fitp", View: lazyView(MODULES.todayPops, "FitPop") },
  snooze: { View: lazyView(MODULES.todayPops, "SnoozePop") },
  fill: { View: lazyView(MODULES.todayPops, "FillPop") },
  triage: { View: lazyView(MODULES.todayPops, "TriagePop") },
  srcmenu: { View: lazyView(MODULES.todayPops, "SourceMenuPop") },
  goalpick: { View: lazyView(MODULES.todayPops, "GoalPickPop") },
};

/** Fetches every overlay chunk once the page has painted and the browser is idle. */
export function usePreloadOverlays(): void {
  useEffect(() => {
    const preload = () => { for (const load of Object.values(MODULES)) void load(); };
    // Safari has no requestIdleCallback.
    if (typeof window.requestIdleCallback === "function") {
      const id = window.requestIdleCallback(preload);
      return () => window.cancelIdleCallback(id);
    }
    const id = window.setTimeout(preload, 1);
    return () => window.clearTimeout(id);
  }, []);
}

/** The capture palette while open; each opening starts from its seed text. */
export function CaptureLayer() {
  const { palette } = useOverlays();
  return palette ? <Suspense fallback={null}><CapturePalette seed={palette.seed} /></Suspense> : null;
}

/** The open drawer; it keeps its exit animation when it closes. */
export function DrawerLayer() {
  const { drawer, closeDrawer } = useOverlays();
  return (
    <Presence value={drawer} render={(d, closing) => {
      const View = DRAWER_VIEWS[d.kind] as ComponentType<DrawerProps<typeof d.kind>> | undefined;
      // The drawer appears once its chunk has arrived (at once after the idle preload).
      return View ? <Suspense fallback={null}><View key={`${d.kind}:${"id" in d ? d.id : ""}`} drawer={d} closing={closing} onClose={closeDrawer} /></Suspense> : <></>;
    }} />
  );
}

/** The open popover, placed where the overlay state anchored it. */
export function PopLayer() {
  const { pop, closePop } = useOverlays();
  if (!pop) return null;
  // Ids may contain ":" themselves (Inbox keys are "<kind>:<id>"); only the first one separates.
  const cut = pop.key.indexOf(":");
  const kind = cut < 0 ? pop.key : pop.key.slice(0, cut);
  const id = cut < 0 ? "" : pop.key.slice(cut + 1);
  const entry = POP_VIEWS[kind];
  if (!entry) return null;
  // Suspense sits outside the popover so it never shows empty while its chunk loads.
  return <Suspense fallback={null}><Popover pop={pop} className={entry.className} onClose={closePop}><entry.View id={id} onClose={closePop} /></Popover></Suspense>;
}
