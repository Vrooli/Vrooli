export type StoryEnvironment = {
  browser?: boolean;
  wait?: (milliseconds: number) => Promise<void>;
  flush?: () => Promise<void>;
  /** Waits for the page to finish laying out (fonts, a frame, finite animations); used when a subject renders into the host layer root. */
  settle?: () => Promise<void>;
  actInteraction?: (dispatch: () => void) => Promise<void>;
  skipKinds?: ReadonlySet<string>;
  queries?: Record<string, unknown>;
  report?: (passed: boolean, failures: unknown[], skipped: unknown[]) => void;
};

export type StoryFailure = {
  kind?: string;
  message?: string;
  expectation?: unknown;
  selector?: string;
  [key: string]: unknown;
};

/** Which element a story mounts: harness, specimen, hook fixture or the component itself. */
export type MountingPlan = "harness" | "specimen" | "hook" | "component";
export declare function mountingPlan(story: {
  kind?: string;
  composition?: { harness?: unknown; specimen?: unknown } | null;
}): MountingPlan;
/** True for a function or a React element type (memo, forwardRef, lazy). */
export declare function isRenderableComponent(value: unknown): boolean;
/**
 * Resolves the JSON-safe value language of story args (`$text`, `$handler`,
 * `$rowKey`, `$icon`, `$node`, `$columns`, `$filters`) into real values.
 */
export declare function createNodeFactory(
  React: unknown,
  Icons: Record<string, unknown>,
  log: (name: string, ...args: unknown[]) => unknown,
): (value: unknown) => unknown;
/** Resolves a story's raw args into the props it mounts with (array children keyed). */
export declare function resolveStoryProps(
  React: unknown,
  Icons: Record<string, unknown>,
  log: (name: string, ...args: unknown[]) => unknown,
  rawProps: Record<string, unknown>,
): Record<string, unknown>;
/** `base` with `override` merged in, objects deeply and everything else replaced. */
export declare function mergeStoryProps(base: unknown, override: unknown): Record<string, unknown>;
/** What an override breaks of the story's declared fields (type, enum, range, required). */
export declare function validateOverride(
  previewStory: { props?: unknown; args?: { fields?: Array<Record<string, unknown>> } },
  override: Record<string, unknown>,
): Array<{ path: string; rule: string; message: string }>;
/** The fixtures a specimen or harness receives, from the declared schema and the story's environment. */
export declare function resolveFixtures(
  environmentSchema: { fixtures?: Array<{ key: string; adapter?: unknown; options?: unknown[] }> } | null | undefined,
  environment: Record<string, unknown> | null | undefined,
): Record<string, { adapter?: unknown; value: unknown }>;
/** The first exported `use*` function of a module, with its name. */
export declare function hookEntryOf(
  module: Record<string, unknown>,
): [string, (...args: any[]) => any] | undefined;
/** A component that drives a hook story's hook; throws when the hook has no registered fixture. */
export declare function hookFixture(
  React: unknown,
  hookEntry: [string, (...args: any[]) => any],
  hookProps: Record<string, unknown>,
  environment: unknown,
): () => unknown;
export declare const browserEnv: StoryEnvironment;
export declare const jsdomEnv: StoryEnvironment;
export declare function runStory(
  previewStory: Record<string, unknown>,
  modules: { document: Document; window?: Window },
  env?: StoryEnvironment,
): Promise<{ passed: boolean; failures: StoryFailure[]; skipped: unknown[] }>;
