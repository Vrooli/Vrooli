// [REQ:P0-002e] Leader surface descriptor.
//
// A follower cannot guess how the leader's own window put its terminal together
// from the shared grid alone: a grid that reads as a wide tablet is just as
// often a laptop whose sidebar and side panel are open. The leader therefore
// declares the *surface* it is presenting — where its terminal sits inside its
// viewport, and which chrome surrounds it — as four fractions of that viewport.
//
// The follower is then a pure renderer of the declaration: it composes the
// declared regions into the device screen instead of inventing them. Fractions
// are relative to the leader's terminal viewport (the area its virtual keyboard
// does not cover), which is the same box the shared grid is fitted into.

import type { SurfaceWire } from "../types/terminal";

export const SURFACE_CHROME_KINDS = ["sidebar", "panel", "header", "composer"] as const;

export type SurfaceChromeKind = (typeof SURFACE_CHROME_KINDS)[number];

export type SurfaceView = "terminal" | "messages";

/**
 * How the leader's window composes a terminal with the chrome around it.
 *
 * `tx/ty/tw/th` are the terminal's rect as fractions of the leader viewport.
 * `chrome` names the regions the leader currently shows, so a follower draws
 * list rows in a sidebar band but leaves a bare margin bare. Geometry always
 * comes from the fractions; the kind only decides what a band is *called*.
 */
export interface LeaderSurface {
  view: SurfaceView;
  tx: number;
  ty: number;
  tw: number;
  th: number;
  /**
   * The leader's physical screen aspect (width ÷ height) as the device is
   * currently held. It shapes the follower's silhouette so a landscape screen
   * never renders as a portrait tablet. Zero means "not declared".
   */
  aspect: number;
  chrome: SurfaceChromeKind[];
}

/** The whole viewport is the terminal, with no chrome around it. */
export const FULL_SURFACE: LeaderSurface = Object.freeze({
  view: "terminal",
  tx: 0,
  ty: 0,
  tw: 1,
  th: 1,
  aspect: 0,
  chrome: Object.freeze([]) as unknown as SurfaceChromeKind[],
});

const CHROME_SET: ReadonlySet<string> = new Set(SURFACE_CHROME_KINDS);

export function isSurfaceChromeKind(value: unknown): value is SurfaceChromeKind {
  return typeof value === "string" && CHROME_SET.has(value);
}

function clamp(value: number, min: number, max: number): number {
  if (!Number.isFinite(value)) return min;
  return Math.min(max, Math.max(min, value));
}

function fraction(value: unknown): number | null {
  if (typeof value !== "number" || !Number.isFinite(value)) return null;
  return clamp(value, 0, 1);
}

/**
 * Validate a wire surface into a usable descriptor, or `null` when it carries
 * no usable geometry. Followers fall back to the bare grid when this returns
 * `null`, so an older leader or a malformed frame degrades to current behavior
 * rather than to a broken frame.
 */
export function normalizeSurface(raw: unknown): LeaderSurface | null {
  if (!raw || typeof raw !== "object") return null;
  const record = raw as Record<string, unknown>;
  const tx = fraction(record.tx);
  const ty = fraction(record.ty);
  const twRaw = fraction(record.tw);
  const thRaw = fraction(record.th);
  if (tx === null || ty === null || twRaw === null || thRaw === null) return null;
  // Clamp the rect inside the unit square. A zero-sized terminal is not a
  // surface a follower can frame, so treat it as absent.
  const tw = Math.min(twRaw, 1 - tx);
  const th = Math.min(thRaw, 1 - ty);
  if (tw <= 0 || th <= 0) return null;
  const chrome = Array.isArray(record.chrome)
    ? SURFACE_CHROME_KINDS.filter((kind) => (record.chrome as unknown[]).includes(kind))
    : [];
  const view: SurfaceView = record.view === "messages" ? "messages" : "terminal";
  const aspect = typeof record.aspect === "number" && Number.isFinite(record.aspect) && record.aspect > 0
    ? clamp(record.aspect, 0.2, 6)
    : 0;
  return { view, tx, ty, tw, th, aspect, chrome };
}

/** Serialize a surface for the wire, dropping empty chrome and an unset aspect. */
export function surfaceToWire(surface: LeaderSurface): SurfaceWire {
  return {
    view: surface.view,
    tx: Number(surface.tx.toFixed(4)),
    ty: Number(surface.ty.toFixed(4)),
    tw: Number(surface.tw.toFixed(4)),
    th: Number(surface.th.toFixed(4)),
    ...(surface.aspect > 0 ? { aspect: Number(surface.aspect.toFixed(4)) } : {}),
    ...(surface.chrome.length ? { chrome: [...surface.chrome] } : {}),
  };
}

/** Structural equality, for change detection before publishing. */
export function surfacesEqual(a: LeaderSurface | null, b: LeaderSurface | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.view === b.view && a.tx === b.tx && a.ty === b.ty && a.tw === b.tw && a.th === b.th && a.aspect === b.aspect
    && a.chrome.length === b.chrome.length && a.chrome.every((kind, index) => kind === b.chrome[index]);
}

/** Share of a viewport edge below which a band reads as padding, not chrome. */
const DEFAULT_BAND_FRACTION = 0.018;const DEFAULT_BAND_MIN_PX = 6;

export interface SurfaceBandOptions {
  /** Minimum width/height, as a share of the viewport, to count as chrome. */
  bandFraction?: number;
  /** Absolute minimum in CSS pixels, so a sliver is never labelled chrome. */
  bandMinPx?: number;
}

/**
 * Classify a terminal rect inside its viewport into a surface.
 *
 * This is the leader's one measurement: the rect of the pane it is actually
 * showing, against the window it sits in. Every band it does not occupy is
 * chrome the follower should draw, and the fraction it does occupy is what the
 * follower fits the grid into. The kind labels are inferred from which side the
 * band falls on, which is the only side each region ever occupies in the
 * workspace layout.
 */
export function surfaceFromTerminalRect(
  terminal: { left: number; top: number; right: number; bottom: number },
  viewport: { width: number; height: number },
  view: SurfaceView,
  screenAspect?: number | null,
  options: SurfaceBandOptions = {},
): LeaderSurface {
  const bandFraction = options.bandFraction ?? DEFAULT_BAND_FRACTION;
  const bandMinPx = options.bandMinPx ?? DEFAULT_BAND_MIN_PX;
  const aspect = typeof screenAspect === "number" && Number.isFinite(screenAspect) && screenAspect > 0
    ? clamp(screenAspect, 0.2, 6)
    : 0;
  const { width, height } = viewport;
  if (width <= 0 || height <= 0 || terminal.right <= terminal.left || terminal.bottom <= terminal.top) {
    return { ...FULL_SURFACE, view, aspect };
  }
  // Measure against a window rounded to whole pixels so sub-pixel layout noise
  // cannot flip a band on and off between frames.
  const left = clamp(terminal.left / width, 0, 1);
  const top = clamp(terminal.top / height, 0, 1);
  const right = clamp(terminal.right / width, 0, 1);
  const bottom = clamp(terminal.bottom / height, 0, 1);
  const tx = left;
  const ty = top;
  const tw = Math.max(0, right - left);
  const th = Math.max(0, bottom - top);

  const wide = (share: number, pixels: number): boolean =>
    share >= bandFraction && pixels >= bandMinPx;

  const chrome: SurfaceChromeKind[] = [];
  if (wide(tx, width * tx)) chrome.push("sidebar");
  if (wide(1 - right, width * (1 - right))) chrome.push("panel");
  if (wide(ty, height * ty)) chrome.push("header");
  if (wide(1 - bottom, height * (1 - bottom))) chrome.push("composer");

  return { view, tx, ty, tw, th, aspect, chrome };
}

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/**
 * Project a surface's terminal rect into a viewport box, in that box's units.
 *
 * Both the HTML terminal host (pane pixels) and the SVG chrome (device units)
 * derive their regions from this one projection, so the grid and the bezel it
 * sits in cannot disagree about where the leader's terminal is.
 */
export function surfaceTerminalRegion(surface: LeaderSurface, box: Rect): Rect {
  const tx = clamp(surface.tx, 0, 1);
  const ty = clamp(surface.ty, 0, 1);
  const tw = Math.min(clamp(surface.tw, 0, 1), 1 - tx);
  const th = Math.min(clamp(surface.th, 0, 1), 1 - ty);
  return {
    x: box.x + box.width * tx,
    y: box.y + box.height * ty,
    width: box.width * tw,
    height: box.height * th,
  };
}

/**
 * The chrome bands a surface implies, in the same units as the box.
 *
 * A band is the space between the viewport edge and the terminal on one side.
 * Absent bands collapse to zero width/height, so callers can gate on the
 * declared chrome kind without a second geometry check.
 */
export function surfaceChromeBands(surface: LeaderSurface, box: Rect): Record<SurfaceChromeKind, Rect> {
  const terminal = surfaceTerminalRegion(surface, box);
  const right = box.x + box.width;
  const bottom = box.y + box.height;
  return {
    sidebar: { x: box.x, y: box.y, width: terminal.x - box.x, height: box.height },
    panel: { x: terminal.x + terminal.width, y: box.y, width: right - (terminal.x + terminal.width), height: box.height },
    header: { x: terminal.x, y: box.y, width: terminal.width, height: terminal.y - box.y },
    composer: { x: terminal.x, y: terminal.y + terminal.height, width: terminal.width, height: bottom - (terminal.y + terminal.height) },
  };
}

/**
 * Ceilings on how much of a follower's device screen a chrome band may claim.
 *
 * A leader's true proportions are the truth for a screen the size of the
 * leader's, but a follower is usually much smaller: a phone's tall composer bar
 * or a wide side panel rendered faithfully leaves the terminal a cramped
 * column that reads as a wireframe. The bands are presentational context, so
 * they are capped and the terminal keeps the majority of the screen. The kind
 * of each band is preserved; only its extent is reduced.
 */
export const MAX_CHROME_BAND: Record<SurfaceChromeKind, number> = {
  sidebar: 0.2,
  panel: 0.22,
  header: 0.08,
  composer: 0.1,
};

/**
 * Cap each declared band and re-lay the terminal to fill what is left.
 *
 * The result keeps the declared kinds, view and aspect, so the follower still
 * shows *which* chrome the leader has; it just never lets that chrome crowd the
 * terminal off a small screen.
 */
export function clampSurfaceBands(surface: LeaderSurface): LeaderSurface {
  const sidebar = Math.min(surface.tx, MAX_CHROME_BAND.sidebar);
  const panel = Math.min(1 - (surface.tx + surface.tw), MAX_CHROME_BAND.panel);
  const header = Math.min(surface.ty, MAX_CHROME_BAND.header);
  const composer = Math.min(1 - (surface.ty + surface.th), MAX_CHROME_BAND.composer);
  const tw = Math.max(0.05, 1 - sidebar - panel);
  const th = Math.max(0.05, 1 - header - composer);
  return { ...surface, tx: sidebar, ty: header, tw, th };
}
