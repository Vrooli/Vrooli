/**
 * Portal display-mode resolution.
 *
 * A TV shell (the Android TV launcher, a 10-foot browser kiosk, or a manual
 * `?display=tv` link) tells Portal it is on a television. Portal then:
 *   1. activates its own 10-foot scale (via `initSpatialNav()` →
 *      `initTvDisplay()` in `main.tsx`), and
 *   2. forwards `display=tv` to every embedded application so the shared
 *      `@vrooli/iframe-bridge` layer turns on inside the iframe too.
 *
 * Keeping this as one small module means the signal travels the same way for
 * every surface instead of each viewer inventing its own.
 */

import { resolveDisplayMode as resolveSharedDisplayMode } from "@vrooli/iframe-bridge";

export type DisplayMode = "desktop" | "tv";

/**
 * Resolve the display mode from a location search string.
 *
 * Delegates to the shared `@vrooli/iframe-bridge` resolver so Portal, its
 * embedded viewers, and every owner UI agree on one signal: an explicit
 * `?display=tv`/`?tv=1` URL, else the device user agent (the installed TV
 * launcher opens Portal and owners without appending the query).
 */
export function resolveDisplayMode(search: string): DisplayMode {
  return resolveSharedDisplayMode({}, search);
}

/** The current document's display mode (safe during SSR/tests). */
export function currentDisplayMode(): DisplayMode {
  return resolveDisplayMode(typeof window !== "undefined" ? window.location.search : "");
}

/**
 * Append the display signal to an application URL so an embedded owner applies
 * the same 10-foot scale. Returns the input unchanged for desktop.
 */
export function withDisplayParam(url: string, mode: DisplayMode): string {
  if (mode !== "tv") return url;
  try {
    const parsed = new URL(url);
    parsed.searchParams.set("display", "tv");
    return parsed.toString();
  } catch {
    return url;
  }
}
