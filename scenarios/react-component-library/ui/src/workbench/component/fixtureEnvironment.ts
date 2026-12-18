import type { Translate } from "../translate";
import type { ContextCheckRow } from "./contextChecks";
import { record, text } from "./fixtureValue";
import type { PreviewEnvironment } from "./previewEnvironment";

/**
 * The conditions the harness measured a fixture under, as it reports them in
 * `fixtureChecks.environment`. Shown beside a reading so a verdict is never
 * ambiguous about whether it describes RTL, a larger text size or a dark page.
 */
/** An option the story contract says draws the same as another: `prop`=`option` claims to be `prop`=`sameAs`. */
export interface FixtureAlias {
  prop: string;
  option: string;
  sameAs: string;
}

export interface FixtureEnvironmentReading {
  theme: "system" | "light" | "dark";
  dir: "ltr" | "rtl";
  motion: "reduce" | "normal";
  textScale: number;
  /** The frame width (CSS px) of a width reading; absent on every other kind. */
  width?: number;
  /** The option alias an alias reading tried; absent on every other kind. */
  alias?: FixtureAlias;
}

const THEMES = ["system", "light", "dark"] as const;
const DIRS = ["ltr", "rtl"] as const;
const MOTIONS = ["reduce", "normal"] as const;

function oneOf<T extends string>(allowed: readonly T[], value: unknown): T | undefined {
  return allowed.find((entry) => entry === value);
}

/** Absent or malformed means the harness did not say: null, never a guess. */
export function parseFixtureEnvironment(value: unknown): FixtureEnvironmentReading | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const raw = value as Record<string, unknown>;
  const theme = oneOf(THEMES, raw.theme);
  const dir = oneOf(DIRS, raw.dir);
  const motion = oneOf(MOTIONS, raw.motion);
  const scale = raw.textScale;
  if (!theme || !dir || !motion || typeof scale !== "number" || !(scale > 0)) return null;
  const width = raw.width;
  const reading: FixtureEnvironmentReading = { theme, dir, motion, textScale: scale };
  if (typeof width === "number" && Number.isInteger(width) && width > 0) reading.width = width;
  const alias = record(raw.alias);
  const prop = text(alias?.prop);
  const option = text(alias?.option);
  const sameAs = text(alias?.sameAs);
  if (prop && option && sameAs) reading.alias = { prop, option, sameAs };
  return reading;
}

/**
 * Whether a reading was taken under the environment the toolbar now asks for.
 * Theme "Auto" asks for whatever the app resolved, so it accepts any theme; a
 * chosen theme, direction, animation and text size must match exactly.
 */
export function measuredUnder(
  reading: FixtureEnvironmentReading,
  requested: PreviewEnvironment,
): boolean {
  return (
    (requested.theme === "auto" || reading.theme === requested.theme) &&
    reading.dir === requested.direction &&
    reading.motion === (requested.reduceMotion ? "reduce" : "normal") &&
    reading.textScale === requested.textScale
  );
}

/** The ordinary conditions: the app's own theme, left to right, animated, normal text. */
function isDefault(environment: FixtureEnvironmentReading): boolean {
  return (
    environment.theme === "system" &&
    environment.dir === "ltr" &&
    environment.motion === "normal" &&
    environment.textScale === 1
  );
}

function describe(
  environment: Pick<FixtureEnvironmentReading, "theme" | "dir" | "motion" | "textScale">,
  t: Translate,
): string {
  const theme = {
    system: t("workbench.component.fitEnvThemeSystem", { defaultValue: "system theme" }),
    light: t("workbench.component.fitEnvThemeLight", { defaultValue: "light theme" }),
    dark: t("workbench.component.fitEnvThemeDark", { defaultValue: "dark theme" }),
  }[environment.theme];
  const motion =
    environment.motion === "reduce"
      ? t("workbench.component.fitEnvMotionReduce", { defaultValue: "animation frozen" })
      : t("workbench.component.fitEnvMotionNormal", { defaultValue: "animation on" });
  return t("workbench.component.fitEnvSummary", {
    defaultValue: "{{theme}}, {{direction}}, text {{scale}}%, {{motion}}",
    theme,
    direction: environment.dir.toUpperCase(),
    scale: Math.round(environment.textScale * 100),
    motion,
  });
}

/** What the toolbar asks for, in the same words, for comparing against a reading. */
function requestedReading(requested: PreviewEnvironment): FixtureEnvironmentReading {
  return {
    theme: requested.theme === "auto" ? "system" : requested.theme,
    dir: requested.direction,
    motion: requested.reduceMotion ? "reduce" : "normal",
    textScale: requested.textScale,
  };
}

/**
 * The footnote row; unscored, like the type sample. It appears when the
 * reading was taken under something other than ordinary conditions, so a
 * reading from RTL, 200% text or a chosen theme can never pass for an ordinary
 * one, and when the toolbar has moved on since the reading, so verdicts that
 * describe another environment say so until the harness answers again.
 */
export function environmentRow(
  environment: FixtureEnvironmentReading | null | undefined,
  t: Translate,
  requested?: PreviewEnvironment,
): ContextCheckRow | null {
  const summary = environmentNote(environment, t, requested);
  if (!environment || !summary) return null;
  const moved = requested !== undefined && !measuredUnder(environment, requested);
  return {
    id: "environment",
    label: t("workbench.component.fitLabelEnvironment", { defaultValue: "Measured under" }),
    detail: moved
      ? t("workbench.component.fitDetailEnvironmentMoved", {
          defaultValue:
            "Measured under: {{measured}}. The preview is now {{requested}}; these results update when it re-measures.",
          measured: describe(environment, t),
          requested: describe(requestedReading(requested), t),
        })
      : t("workbench.component.fitDetailEnvironment", {
          defaultValue: "Measured under: {{environment}}",
          environment: describe(environment, t),
        }),
    verdict: "unmeasured",
    scored: false,
    group: "info",
    summary,
  };
}

/** The short form for the header line: shown whenever the reading is not an ordinary one. */
export function environmentNote(
  environment: FixtureEnvironmentReading | null | undefined,
  t: Translate,
  requested?: PreviewEnvironment,
): string | null {
  if (!environment) return null;
  const moved = requested !== undefined && !measuredUnder(environment, requested);
  if (!moved && isDefault(environment)) return null;
  return t("workbench.component.fitNoteMeasuredUnder", {
    defaultValue: "measured under {{environment}}",
    environment: describe(environment, t),
  });
}
