/**
 * How the story contract spec mounts a story, kept in step with the preview
 * harness that really renders it.
 *
 *  - Which element a story mounts is `mountingPlan`, defined once in the
 *    harness's own `story-evaluator.js` and used by both.
 *  - The props a story mounts with are its args plus the contract's field
 *    defaults, applied exactly as the API does before the harness sees them
 *    (`resolveStoryArgs` in api/internal/components/story_contract.go). The
 *    harness never adds defaults itself, so jsdom has to receive them here.
 */
export { mountingPlan } from "../api/handlers/preview/assets/story-evaluator.js";

export interface StoryField {
  path?: unknown;
  default?: unknown;
}

const isObject = (value: unknown): value is Record<string, unknown> =>
  Boolean(value) && typeof value === "object" && !Array.isArray(value);

/**
 * The story's args with each declared field default filled in, only where the
 * field is absent. Parents precede nested paths whatever the declaration order;
 * an explicit value (including null) is never overwritten, and a default that
 * would have to cross a non-object value is a contract error, as in the API.
 */
export function applyFieldDefaults(
  args: Record<string, unknown>,
  fields: readonly StoryField[] | undefined,
): Record<string, unknown> {
  const props = structuredClone(args);
  const ordered = (fields ?? [])
    .filter(
      (field): field is StoryField & { path: string } =>
        typeof field.path === "string",
    )
    .map((field) => ({ ...field, path: field.path.trim() }))
    .sort(
      (left, right) =>
        left.path.split(".").length - right.path.split(".").length,
    );
  for (const field of ordered) {
    if (!("default" in field) || field.default === undefined) continue;
    const segments = field.path.split(".");
    let object: Record<string, unknown> = props;
    for (const segment of segments.slice(0, -1)) {
      if (!(segment in object)) object[segment] = {};
      const next = object[segment];
      if (!isObject(next)) {
        throw new Error(
          `default for ${field.path} crosses an explicit non-object value`,
        );
      }
      object = next;
    }
    const leaf = segments[segments.length - 1] ?? "";
    if (!(leaf in object)) object[leaf] = structuredClone(field.default);
  }
  return props;
}
