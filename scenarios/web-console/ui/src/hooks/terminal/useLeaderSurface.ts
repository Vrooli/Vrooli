import { useEffect, useState, type RefObject } from "react";
import {
  surfaceFromTerminalRect,
  surfacesEqual,
  type LeaderSurface,
  type SurfaceView,
} from "../../lib/leaderSurface";

const WORKSPACE_ROOT_SELECTOR = '[data-testid="workspace-root"]';

/**
 * The screen aspect as the device is currently held. Physical, so it is stable
 * across a keyboard opening, a browser resize or a font change — unlike the
 * terminal grid, and unlike the browser viewport. Zero when unavailable, which
 * callers treat as "not declared".
 */
function readScreenAspect(): number {
  if (typeof screen === "undefined") return 0;
  const { width, height } = screen;
  if (!width || !height) return 0;
  return width / height;
}

/**
 * Measure how this client's window composes the given terminal pane and report
 * it as a {@link LeaderSurface}.
 *
 * One `ResizeObserver` on the pane root is enough to catch every relevant
 * change: collapsing the sidebar, opening the side panel, the header appearing
 * and the composer appearing all change the pane's own box, and a window resize
 * changes the box too. Nothing here reads workspace state, so the measurement
 * cannot drift from what is actually on screen.
 *
 * Fractions are taken against the app shell (`workspace-root`) rather than the
 * raw window, because the shell — not the window — is what the on-screen
 * keyboard resizes. Measuring the window would fold the keyboard's own height
 * into the composer band on platforms that do not shrink `innerHeight`.
 */
export function useLeaderSurface(options: {
  containerRef: RefObject<HTMLElement | null>;
  view: SurfaceView;
  /** Skip measuring while a route-level page owns the viewport. */
  enabled?: boolean;
}): LeaderSurface | null {
  const { containerRef, view, enabled = true } = options;
  const [surface, setSurface] = useState<LeaderSurface | null>(null);

  useEffect(() => {
    if (!enabled) return;
    const element = containerRef.current;
    if (!element || typeof window === "undefined") return;
    const shell = element.closest<HTMLElement>(WORKSPACE_ROOT_SELECTOR);
    let frame = 0;

    const measure = () => {
      const pane = element.getBoundingClientRect();
      // A hidden or not-yet-laid-out pane reports a collapsed box; publishing it
      // would wipe a truthful surface on the server.
      if (pane.width < 32 || pane.height < 32) return;
      let terminal = { left: pane.left, top: pane.top, right: pane.right, bottom: pane.bottom };
      let viewport = { width: window.innerWidth, height: window.innerHeight };
      if (shell) {
        const box = shell.getBoundingClientRect();
        if (box.width < 32 || box.height < 32) return;
        terminal = {
          left: pane.left - box.left,
          top: pane.top - box.top,
          right: pane.right - box.left,
          bottom: pane.bottom - box.top,
        };
        viewport = { width: box.width, height: box.height };
      }
      const next = surfaceFromTerminalRect(terminal, viewport, view, readScreenAspect());
      setSurface((previous) => (surfacesEqual(previous, next) ? previous : next));
    };

    const schedule = () => {
      if (frame) return;
      frame = window.requestAnimationFrame(() => { frame = 0; measure(); });
    };

    measure();
    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(schedule) : null;
    observer?.observe(element);
    if (shell) observer?.observe(shell);
    window.addEventListener("resize", schedule);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", schedule);
      if (frame) window.cancelAnimationFrame(frame);
    };
  }, [containerRef, enabled, view]);

  return surface;
}
