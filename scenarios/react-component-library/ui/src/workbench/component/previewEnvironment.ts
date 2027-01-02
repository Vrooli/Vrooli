/**
 * The preview environment: the conditions a person looks at a specimen under.
 *
 * One model, shared by the Fixtures and In Context tabs, persisted per viewer.
 * Each axis is one of two kinds, and the difference matters for trust:
 *
 *   - Harness axes change what the specimen actually renders under (theme,
 *     writing direction, text size, animation). The harness re-measures after
 *     each of them and reports the environment it measured under, so the live
 *     fit rows describe the environment on screen. The motion axis is the
 *     harness's deterministic mode, not the OS reduced-motion preference.
 *   - Simulations (vision filter, blur) only alter how pixels are shown to a
 *     human, outside the iframe. They never reach the harness, so they can
 *     never move a verdict: a filtered specimen is judged by eye, not measured.
 *
 * `targets` is a display instrument, not an environment axis: it draws the
 * touch targets the harness already reported.
 */
import { useCallback, useEffect, useMemo, useState } from "react";

import type { Template, TemplatePalette } from "../templates/spec";
import { surfacePalette, type FixtureSurface } from "./fixtureTheme";
import { parseCssColor, relativeLuminance } from "./instruments";

export const PREVIEW_ENVIRONMENT_STORAGE_KEY = "react-component-library.preview-environment.v1";

/** `auto` keeps the surface's own look: the workbench surface in Fixtures, the template palette in context. */
export const THEME_CHOICES = ["auto", "light", "dark"] as const;
export type ThemeChoice = (typeof THEME_CHOICES)[number];

export const VISION_FILTERS = [
  "none",
  "grayscale",
  "protanopia",
  "deuteranopia",
  "tritanopia",
] as const;
export type VisionFilter = (typeof VISION_FILTERS)[number];

export const DIRECTIONS = ["ltr", "rtl"] as const;
export type Direction = (typeof DIRECTIONS)[number];

/** The text sizes the harness applies; it ignores anything else. */
export const TEXT_SCALES = [1, 1.5, 2] as const;
export type TextScale = (typeof TEXT_SCALES)[number];

export const BLUR_MIN = 0;
export const BLUR_MAX = 10;

export interface PreviewEnvironment {
  theme: ThemeChoice;
  vision: VisionFilter;
  blurPx: number;
  /** The harness's deterministic mode: animations and transitions are off. */
  reduceMotion: boolean;
  direction: Direction;
  textScale: TextScale;
  targets: boolean;
}

/** The axes the harness itself applies, in place, without a reload. */
export type HarnessEnvironment = Pick<
  PreviewEnvironment,
  "reduceMotion" | "direction" | "textScale"
>;

export const DEFAULT_ENVIRONMENT: Readonly<PreviewEnvironment> = {
  theme: "auto",
  vision: "none",
  blurPx: 0,
  reduceMotion: false,
  direction: "ltr",
  textScale: 1,
  targets: true,
};

function oneOf<T extends string>(allowed: readonly T[], value: unknown, fallback: T): T {
  return allowed.find((entry) => entry === value) ?? fallback;
}

export function clampBlur(value: number): number {
  if (!Number.isFinite(value)) return BLUR_MIN;
  return Math.min(Math.max(Math.round(value), BLUR_MIN), BLUR_MAX);
}

/** Anything persisted by an older or hand-edited build falls back axis by axis. */
export function sanitizeEnvironment(raw: unknown): PreviewEnvironment {
  const r: Partial<Record<keyof PreviewEnvironment, unknown>> =
    raw && typeof raw === "object" ? raw : {};
  return {
    theme: oneOf(THEME_CHOICES, r.theme, DEFAULT_ENVIRONMENT.theme),
    vision: oneOf(VISION_FILTERS, r.vision, DEFAULT_ENVIRONMENT.vision),
    blurPx: typeof r.blurPx === "number" ? clampBlur(r.blurPx) : DEFAULT_ENVIRONMENT.blurPx,
    reduceMotion:
      typeof r.reduceMotion === "boolean" ? r.reduceMotion : DEFAULT_ENVIRONMENT.reduceMotion,
    direction: oneOf(DIRECTIONS, r.direction, DEFAULT_ENVIRONMENT.direction),
    textScale: TEXT_SCALES.find((entry) => entry === r.textScale) ?? DEFAULT_ENVIRONMENT.textScale,
    targets: typeof r.targets === "boolean" ? r.targets : DEFAULT_ENVIRONMENT.targets,
  };
}

function readPersisted(): PreviewEnvironment {
  try {
    const raw = window.localStorage.getItem(PREVIEW_ENVIRONMENT_STORAGE_KEY);
    return sanitizeEnvironment(raw ? JSON.parse(raw) : null);
  } catch {
    return { ...DEFAULT_ENVIRONMENT };
  }
}

function writePersisted(value: PreviewEnvironment): void {
  try {
    window.localStorage.setItem(PREVIEW_ENVIRONMENT_STORAGE_KEY, JSON.stringify(value));
  } catch {
    // Persistence is best-effort; the environment still applies this session.
  }
}

/** The CSS `filter` for the human-only simulations. Empty means none. */
export function simulationFilter(env: Pick<PreviewEnvironment, "vision" | "blurPx">): string {
  const parts: string[] = [];
  if (env.vision !== "none") parts.push(`url(#rcl-vision-${env.vision})`);
  if (env.blurPx > 0) parts.push(`blur(${env.blurPx}px)`);
  return parts.join(" ");
}

export function isDefaultEnvironment(env: PreviewEnvironment): boolean {
  return (Object.keys(DEFAULT_ENVIRONMENT) as Array<keyof PreviewEnvironment>).every(
    (key) => env[key] === DEFAULT_ENVIRONMENT[key],
  );
}

/** The surface a Fixtures tile sits on: `auto` is the workbench's own dark one. */
export function fixtureSurfaceFor(theme: ThemeChoice): FixtureSurface {
  return theme === "light" ? "light" : "dark";
}

export function paletteScheme(palette: TemplatePalette): FixtureSurface {
  const bg = parseCssColor(palette.bg);
  return bg && relativeLuminance(bg) > 0.45 ? "light" : "dark";
}

/**
 * Applies a theme choice over a page template: the neutrals (background, ink,
 * lines) follow the chosen scheme while the template's accents are kept, so
 * the page and the specimen inside it are repainted together. A template that
 * already is the chosen scheme is returned untouched.
 */
export function applyThemeChoice(template: Template, theme: ThemeChoice): Template {
  if (theme === "auto" || paletteScheme(template.palette) === theme) return template;
  return { ...template, palette: { ...template.palette, ...surfacePalette(theme) } };
}

export interface PreviewEnvironmentState {
  value: PreviewEnvironment;
  update: (patch: Partial<PreviewEnvironment>) => void;
  reset: () => void;
}

export function usePreviewEnvironment(): PreviewEnvironmentState {
  const [value, setValue] = useState<PreviewEnvironment>(readPersisted);

  useEffect(() => {
    writePersisted(value);
  }, [value]);

  const update = useCallback((patch: Partial<PreviewEnvironment>) => {
    setValue((current) => sanitizeEnvironment({ ...current, ...patch }));
  }, []);
  const reset = useCallback(() => setValue({ ...DEFAULT_ENVIRONMENT }), []);

  return useMemo(() => ({ value, update, reset }), [value, update, reset]);
}

/**
 * How far a popover must move sideways to sit inside the viewport. It anchors
 * to its trigger, so wherever the trigger wraps to on a narrow screen the
 * panel would otherwise open partly off the edge. A panel wider than the room
 * keeps its start edge visible.
 */
export function shiftIntoView(
  panel: { left: number; right: number },
  viewportWidth: number,
  margin = 8,
): number {
  let shift = 0;
  if (panel.right > viewportWidth - margin) shift = viewportWidth - margin - panel.right;
  if (panel.left + shift < margin) shift = margin - panel.left;
  return shift;
}
