export declare const FIXTURE_CHECKS_SCHEMA: "rcl-fixture-checks/v2";
export type FixtureReadingKind = "natural" | "width" | "stress" | "squeeze" | "alias" | "rtl" | "reduce";

export type FixtureCheckVerdict = "pass" | "warn" | "fail" | "na" | "unmeasured";
/** The mark the preview bundler puts on every host element the subject asset's own source creates. */
export declare const OWNED_ATTRIBUTE: "data-rcl-owned";
export type FixtureCheckId = "render" | "size" | "touch" | "contrast" | "clip" | "contain" | "words" | "context" | "alias" | "gradient-worst-stop" | "unique-view-transition-name" | "near-miss-values" | "focus-ring-radius" | "edge-corners-zero" | "single-line-full-radius" | "input-edge-contrast" | "icon-text-match" | "big-number-one-line" | "red-budget" | "tooltip-width" | "toast-stack-count" | "tab-no-wrap" | "popover-viewport" | "drawer-width" | "mono-label-costume";

export type PageCheck = { id: FixtureCheckId; verdict: FixtureCheckVerdict; reason?: string; value?: Record<string, unknown> };
export declare function buildPageChecks(facts: StageFacts): { schema: "rcl-page-checks/v1"; checks: PageCheck[] };
export declare const DESIGN_KIT_SURFACE_PROFILES: Record<string, "operational" | "marketing" | "editorial">;

export type FixtureCheck = {
  id: FixtureCheckId;
  verdict: FixtureCheckVerdict;
  reason?: string;
  value?: Record<string, unknown>;
};

export type FixtureEnvironment = {
  theme: string;
  dir: "ltr" | "rtl";
  motion: "reduce" | "normal";
  textScale: 1 | 1.5 | 2;
  /** The viewport width of a reading taken by `readAtWidths`; absent at the natural size. */
  width?: number;
  /** True on the reading that appended an unbroken word to every text node (`readUnderStress`). */
  stress?: true;
  /** True on the reading taken with each row of the subject squeezed to half its width (`readUnderSqueeze`). */
  squeeze?: true;
  /** Present on a reading of a declared option alias (`readAliasProbes`): the option tried against `sameAs`. */
  alias?: { prop: string; option: string; sameAs: string };
};

export type FixtureChecks = {
  schema: typeof FIXTURE_CHECKS_SCHEMA;
  /** What this reading measures; width and alias also state their identity in environment. */
  reading: FixtureReadingKind;
  subject: { width: number; height: number };
  typography: { fontFamily: string; fontSize: string; label: string } | null;
  checks: FixtureCheck[];
  /** The conditions the facts were measured under; present when the caller supplied them. */
  environment?: FixtureEnvironment;
};

export type TargetBox = { x: number; y: number; width: number; height: number };

export type TextReading = {
  label: string;
  fontFamily: string;
  fontSize: string;
  /** WCAG ratio against the resolved opaque background; null when unresolved. */
  ratio: number | null;
  foreground: string;
  background: string;
  /** Why `ratio` is null: background-image | background-unresolved | background-covered | text-not-solid. */
  reason: string;
};

/** What `measureStage` reads from the rendered subject; no verdicts. */
export type StageFacts = {
  measured: boolean;
  surfaceProfile: "operational" | "marketing" | "editorial" | null;
  painted: { paintedNodes: number; renderedWidth: number; renderedHeight: number; renderedX: number; renderedY: number };
  /** `boxes` are the undersized targets relative to the painted origin (`max(0, left/top)` of the subject, the same origin as `renderedX/Y`), at most 12. */
  targets: { total: number; small: number; min: number | null; boxes: TargetBox[] };
  /** Visible text elements (the clip check applies when there are any). */
  textCount: number;
  /** Text elements eligible for contrast; `text` is an even sample of at most 80. */
  textEligible: number;
  /** Visible text that is part of an inactive control (its own text, its label, its aria-labelledby targets): exempt from contrast, counted here. Plain text in a disabled fieldset or aria-disabled container is not exempt. */
  exemptDisabled: number;
  text: TextReading[];
  typography: (TextReading & { color: string; backgroundStack: string[] }) | null;
  clipped: Array<{ sample: string }>;
  spillX: number;
  /** The node that spills furthest past its root, for the contain check's `sample`. */
  spillSample: string;
  /** How far the subject reaches past the viewport; null unless the reading states a viewport width. */
  viewportSpillX: number | null;
  /** The root that sticks out furthest past the viewport. */
  viewportSample: string;
  /** Present when a subject selector was given: what stands outside the asset's own root. */
  /** Fingerprint of the rendered subject roots (structure, attributes, text); empty when nothing was rendered. */
  domHash: string;
  /** The words of the subject's own text: how many were laid out, which ones a line split although there was room, and how many were too long for their room. */
  words: { read: number; split: string[]; overlong: number };
  /** Fingerprint of what is drawn: painted boxes, paint and text style, relative to the subject; empty when nothing was painted. */
  drawnHash: string;
  context: { direct: boolean; subjects: number; outsideText: number; outsideBoxes: number; sample: string[] } | null;
};

export type Rgba = { r: number; g: number; b: number; a: number };

/** `layerRoot` is the portal host (`#rcl-layer-root`), measured together with the stage. */
/** `context.owned` tells the asset's own elements (OWNED_ATTRIBUTE, and what they render) from the story around them and `context.host` names the declared required host element; `context.direct` says the harness mounted the bare component, so no wrapper can exist. */
export declare function measureStage(stage: Element | null, doc: Document, layerRoot?: Element | null, context?: { owned?: boolean; host?: string | null; direct?: boolean } | null): StageFacts;
export declare function buildFixtureChecks(facts: StageFacts, story: { rendersNothing?: boolean }, environment?: FixtureEnvironment, reading?: FixtureReadingKind): FixtureChecks;
export declare const TEXT_SCALES: readonly [1, 1.5, 2];
export declare function readEnvironment(doc: Document): FixtureEnvironment;
/** Applies dir, motion and textScale (ignoring invalid values) and returns the environment now in effect. */
export declare function applyEnvironment(doc: Document, change: { dir?: string; motion?: string; textScale?: number; width?: number }): FixtureEnvironment;
/** Measures the same mounted story once in RTL and once with reduced motion, restoring its page environment afterward. */
export declare function readEnvironmentChecks(options: { doc: Document; story: { rendersNothing?: boolean }; measure: () => StageFacts; settle: () => Promise<void> }): Promise<FixtureChecks[]>;
/** The one cut every quoted sample goes through: whitespace collapsed, cut on a word boundary when one falls in the back half, ended with "…" (counted in `length`). */
export declare function cutLabel(text: string, length?: number): string;
export declare function contrastRatio(foreground: Rgba, background: Rgba): number;
/** One element's computed background and its own opacity, innermost first. */
export type BackgroundLayer = { color: string; image: boolean; opacity?: number };
/** The opaque text and backdrop colours a person compares, or why they cannot be known. */
export declare function resolvePixels<Layer extends BackgroundLayer>(
  layers: Layer[],
  textColour: Rgba,
  parse: (value: string) => Rgba | null,
): { text: Rgba; background: Rgba; through: Layer } | { text: null; reason: "background-image" | "background-unresolved" };

/** JSON for the BAS mirror with every number rounded so BAS redaction cannot corrupt it. */
export declare function mirrorJSON(result: unknown): string;
/** Re-derives the text scale after a theme changed text tokens, so neither clobbers the other. */
export declare function refreshTextScale(doc: Document, changedTokens: string[]): void;
/** Listens for rcl-theme-apply from the host window, sets its tokens on :root and calls `applied(themeId)`. */
export declare function installThemeBridge(win: Window, applied: (themeId: string) => void): void;
/** Listens for rcl-preview-environment, applies it, replies with rcl-preview-environment-applied and calls `measure`. */
export declare function installEnvironmentBridge(win: Window, identity: { id: string; story: string; version: string }, measure: () => void): void;

export declare const MIN_READING_WIDTH_PX: 200;
export declare const MAX_READING_WIDTH_PX: 1920;
/** The checks that depend on the viewport width; a width reading answers only these. */
export declare const WIDTH_CHECK_IDS: readonly ["clip", "contain"];
/** The checks the squeezed reading answers. */
export declare const SQUEEZE_CHECK_IDS: readonly ["words"];
/** The widths a harness URL asks for (`widths=320,390`): in-range integers, no repeats, at most four. */
export declare function parseReadingWidths(raw: string | null | undefined): number[];
export type WidthSubject = { width: number; height: number };
/** Every width check `unmeasured` with the given reason. */
export declare function unmeasuredWidthReading(width: number, subject: WidthSubject, environment: FixtureEnvironment, reason: string): FixtureChecks;
/**
 * One reading per width, in the order given. The story is always opened in a hidden same-origin
 * frame of that width (`probeURL(width)`) and that frame's own reading is taken: a layout may depend on
 * the viewport (vw, %, media queries), so a fixture narrower than the width is not assumed to fit.
 * A frame that never answers within `timeoutMs` reads `unmeasured` (`width-probe-timeout`).
 */
export declare function readAtWidths(
  win: Window,
  options: { widths: number[]; subject: WidthSubject; environment: FixtureEnvironment; probeURL: (width: number) => string; timeoutMs?: number },
): Promise<FixtureChecks[]>;

/**
 * Opens the width probe frames now and returns how to collect them: `readings(subject, environment)`
 * resolves to what `readAtWidths` returns (the subject and environment only stand in for a frame that
 * answered nothing), and `cancel()` removes the frames of a visit that no longer wants them. A host
 * starts the frames when its own visit starts, so the frames' waits overlap its own.
 */
export declare function startWidthReadings(
  win: Window,
  options: { widths: number[]; probeURL: (width: number) => string; timeoutMs?: number },
): { readings(subject: WidthSubject, environment: FixtureEnvironment): Promise<FixtureChecks[]>; cancel(): void };

/** Length of the unbroken word the stress reading appends to every visible text node. */
export declare const STRESS_TOKEN_LENGTH: 48;
/**
 * The reading with an unbroken word appended to every visible text node of the subject (the page is
 * restored): `clip` and `contain` only, `environment.stress` true. A check the natural reading
 * already fails reads `na` (`already-failing`). A subject with no text to lengthen answers `na: stress-no-text`, never null.
 */
export declare function readUnderStress(options: {
  containers: Array<Element | null>;
  /** A story composed the component among its own chrome: only text inside the component is stressed. */
  owned?: boolean;
  doc: Document;
  measure: () => StageFacts;
  story: { rendersNothing?: boolean };
  environment: FixtureEnvironment;
  natural: FixtureChecks;
}): FixtureChecks | null;

/**
 * The reading with each row of the subject (the parent of what the story mounted) made a flex row of
 * half its natural width, so items shrink to the least their content allows, as in a consumer's toolbar:
 * a word whole at the natural size and split now fails `words`. A word that was already split there
 * is not charged twice. `environment.squeeze` is true. A subject with no text, or in no row, answers `na`.
 * The page is restored.
 */
export declare function readUnderSqueeze(options: {
  containers: Array<Element | null>;
  /** A story composed the component among its own chrome: only text inside the component is read. */
  owned?: boolean;
  doc: Document;
  environment: FixtureEnvironment;
  natural: FixtureChecks;
}): FixtureChecks;

/** The checks an alias reading answers. */
export declare const ALIAS_CHECK_IDS: readonly ["alias"];
export type StoryAliasClaim = { prop: string; options: string[]; sameAs: string };

/**
 * Tries each declared option alias: re-renders the story with the prop set to `sameAs` and to each
 * aliased option and compares what is drawn (`drawnHash`). One reading per aliased option, stating
 * `environment.alias`: `pass` when they draw the same, `fail` (`draws-differently`) when they do not,
 * `unmeasured` (`render-failed`, `unstable-render`) when it could not be tried. The story is
 * re-rendered as it was before returning.
 */
export declare function readAliasProbes(options: {
  aliases: StoryAliasClaim[];
  render: (override: Record<string, unknown>) => void;
  settle: () => Promise<void>;
  measure: () => StageFacts;
  current: (path: string) => unknown;
  environment: FixtureEnvironment;
  natural: FixtureChecks;
}): Promise<FixtureChecks[]>;
