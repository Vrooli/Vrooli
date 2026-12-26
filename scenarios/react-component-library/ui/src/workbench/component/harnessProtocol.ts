import type { FixturePaint } from "./fixtureBench";
import { parseFixtureChecks, type FixtureChecks } from "./fixtureChecks";

/**
 * The parent ⇄ harness message channel. The harness posts on `window.parent`
 * and the parent only accepts frames it mounted (`event.source`), so these are
 * the only messages that can move the status:
 *
 *   harness → parent  preview-ready · rcl-preview-props-applied
 *                     rcl-preview-props-error · preview-error
 *                     rcl-story-result · rcl-story-measure
 *   parent → harness  rcl-preview-props-override · rcl-preview-props-reset
 *                     rcl-theme-apply · rcl-resolved-theme · rcl-preview-measure
 *
 * `allow-same-origin` is required: the harness runs on the API origin so it can
 * import its own modules and read its design tokens, and an opaque sandbox
 * origin fails every same-origin fetch before it can post `preview-ready`.
 * Scripts stay sandboxed and the parent never reads the frame's DOM, so this
 * grants no capability beyond the harness's own document.
 */
export const HARNESS_SANDBOX = "allow-scripts allow-same-origin allow-forms";

/**
 * The parent side of the channel. Every message crosses an iframe boundary, so a frame's payload is read here, field
 * by field, into a closed set of events; nothing downstream sees raw `data`.
 */
export type HarnessEvent =
  /** A measurement. `paint` is absent while the specimen has no box yet. */
  | { kind: "measure"; paint?: FixturePaint; checks: FixtureChecks | null }
  | { kind: "ready"; story: string; version: string }
  | { kind: "applied" }
  | { kind: "failed"; message: string };

/** The event a harness message carries for component `assetId`, or null if it is not one. */
export function parseHarnessMessage(raw: unknown, assetId: string): HarnessEvent | null {
  if (!raw || typeof raw !== "object") return null;
  const data = raw as Record<string, unknown>;
  if (data.id !== assetId) return null;
  const text = (value: unknown) => (typeof value === "string" ? value : "");

  switch (data.type) {
    case "rcl-story-result":
    case "rcl-story-measure": {
      const width = Number(data.renderedWidth) || 0;
      const height = Number(data.renderedHeight) || 0;
      return {
        kind: "measure",
        paint:
          width > 0 && height > 0
            ? {
                x: Math.max(0, Number(data.renderedX) || 0),
                y: Math.max(0, Number(data.renderedY) || 0),
                width,
                height,
              }
            : undefined,
        checks: parseFixtureChecks(data.fixtureChecks),
      };
    }
    case "preview-ready":
      return { kind: "ready", story: text(data.story), version: text(data.version) };
    case "rcl-preview-props-applied":
      return { kind: "applied" };
    case "rcl-preview-props-error":
    case "preview-error":
      return { kind: "failed", message: text(data.message) };
    default:
      return null;
  }
}

interface FrameTarget {
  componentId: string;
  story: string;
  version: string;
}

/** Ask the harness for one fresh measurement, e.g. after the page theme landed. */
export function requestMeasure(frame: HTMLIFrameElement | null, target: FrameTarget): void {
  frame?.contentWindow?.postMessage({ type: "rcl-preview-measure", ...target }, "*");
}

/** Apply (or, with a null override, clear) a prop override on the mounted specimen. */
export function sendOverride(
  frame: HTMLIFrameElement | null,
  target: FrameTarget,
  override: Record<string, unknown> | null | undefined,
): void {
  frame?.contentWindow?.postMessage(
    override
      ? { type: "rcl-preview-props-override", ...target, props: override }
      : { type: "rcl-preview-props-reset", ...target },
    "*",
  );
}

export interface HarnessTheme {
  id: string;
  tokens: Record<string, string>;
  resolved: "light" | "dark";
}

/** The harness's token and colour-scheme bridges; no theme resets both. */
export function sendTheme(frame: HTMLIFrameElement | null, theme: HarnessTheme | undefined): void {
  const target = frame?.contentWindow;
  if (!target) return;
  if (!theme) {
    target.postMessage({ type: "rcl-theme-apply", themeId: "", tokens: {} }, "*");
    return;
  }
  target.postMessage({ type: "rcl-resolved-theme", theme: theme.resolved }, "*");
  target.postMessage({ type: "rcl-theme-apply", themeId: theme.id, tokens: theme.tokens }, "*");
}

interface EnvironmentSetting {
  direction: string;
  reduceMotion: boolean;
  textScale: number;
}

const environmentKey = (env: EnvironmentSetting) =>
  `${env.direction}|${env.reduceMotion ? "reduce" : "normal"}|${env.textScale}`;

/** What a frame was loaded under, read back from the URL it was created with. */
function loadedEnvironmentKey(src: string): string | undefined {
  try {
    const params = new URL(src).searchParams;
    const direction = params.get("dir");
    if (!direction) return undefined;
    return environmentKey({
      direction,
      reduceMotion: params.get("motion") === "reduce",
      textScale: Number(params.get("textScale") ?? 1),
    });
  } catch {
    return undefined;
  }
}

const postedEnvironment = new WeakMap<HTMLIFrameElement, string>();

/**
 * Applies direction, animation and text size inside a live frame, no reload.
 * The harness broadcasts the change, ignores invalid values, and sends a fresh
 * measurement that carries the environment it measured under. A frame already
 * under the setting (loaded with it, or told it last) is left alone, so a
 * status change never causes a redundant re-measure.
 */
export function sendEnvironment(frame: HTMLIFrameElement | null, env: EnvironmentSetting): void {
  const target = frame?.contentWindow;
  if (!frame || !target) return;
  const key = environmentKey(env);
  if ((postedEnvironment.get(frame) ?? loadedEnvironmentKey(frame.src)) === key) return;
  postedEnvironment.set(frame, key);
  target.postMessage(
    {
      type: "rcl-preview-environment",
      dir: env.direction,
      motion: env.reduceMotion ? "reduce" : "normal",
      textScale: env.textScale,
    },
    "*",
  );
}
