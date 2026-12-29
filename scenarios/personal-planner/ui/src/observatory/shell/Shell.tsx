import { useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { Outlet, useLocation } from "react-router-dom";
import { useInboxCount } from "../data/inbox";
import { useAppearance } from "../state/appearance";
import { OverlayProvider, useOverlays } from "../state/overlays";
import { ToastProvider } from "../state/toast";
import { SvgDefs } from "../ui/bits";
import { World } from "../world/World";
import { useWorkspaceDayRollover } from "../data/dayRollover";
import { useAdoptDeviceTimezone } from "../data/settings";
import { WorkspacePreferencesSync } from "../data/preferences";
import { OverlayHost } from "../overlays/OverlayHost";
import { ReminderToasts } from "../overlays/ReminderToasts";
import { useFocusDeepLink } from "../overlays/useFocusDeepLink";
import { useScrollCamera } from "./camera";
import { Rail, Tabbar, Topbar, useRailMini } from "./Chrome";
import { PAGES, pageOfPath } from "./nav";

function isTyping(target: EventTarget | null): boolean {
  return target instanceof Element && !!target.closest("input,textarea,select,[contenteditable]");
}

/** Ctrl+K or Command+K opens capture, Esc closes the top layer, [ collapses the rail. */
function useShellKeys(toggleRail: () => void) {
  const overlays = useOverlays();
  const { device } = useAppearance();
  const latest = useRef({ overlays, device, toggleRail });
  latest.current = { overlays, device, toggleRail };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const { overlays: o, device: d, toggleRail: rail } = latest.current;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        if (o.palette) o.closePalette(); else o.openPalette();
        return;
      }
      if (e.key === "Escape") { o.escape(); return; }
      if (isTyping(e.target)) return;
      if (e.key === "[" && d === "desktop") rail();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
}

/** A route's page: fresh mounts play the page-in animation; scroll returns to the top. */
function PageFrame({ children, routeKey }: { children: ReactNode; routeKey: string }) {
  return <div className="page" key={routeKey}>{children}</div>;
}

/** The app frame for every private route. */
export function Shell() {
  return <OverlayProvider><ShellFrame /></OverlayProvider>;
}

function ShellFrame() {
  const location = useLocation();
  const page = pageOfPath(location.pathname);
  const { device, still } = useAppearance();
  const world = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLElement>(null);
  const { onScroll, reset } = useScrollCamera(world, still);
  const [, toggleRail] = useRailMini();
  const inboxCount = useInboxCount();
  const { reset: closeOverlays } = useOverlays();
  useShellKeys(toggleRail);

  // A new destination starts at the top with every layer closed.
  useLayoutEffect(() => {
    if (content.current) content.current.scrollTop = 0;
    reset();
  }, [page, reset]);
  useEffect(() => { closeOverlays(); }, [page, closeOverlays]);
  useEffect(() => { document.body.dataset.scene = PAGES[page].scene; }, [page]);
  useFocusDeepLink();
  useWorkspaceDayRollover();
  useAdoptDeviceTimezone();

  const phone = device === "phone";
  return (
    <div className="app" id="app">
      <ToastProvider>
        <World scene={PAGES[page].scene} ref={world} />
        <SvgDefs />
        <WorkspacePreferencesSync />
        <ReminderToasts />
        {phone ? null : <Rail inboxCount={inboxCount} />}
        <div className="main">
          <Topbar />
          <main className="content" id="content" ref={content} onScroll={(e) => onScroll(e.currentTarget)}>
            <PageFrame routeKey={page}><Outlet /></PageFrame>
          </main>
        </div>
        {phone ? <Tabbar inboxCount={inboxCount} /> : null}
        <OverlayHost page={page} />
      </ToastProvider>
    </div>
  );
}
