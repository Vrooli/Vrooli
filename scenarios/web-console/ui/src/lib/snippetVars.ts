// Snippet variable substitution.
//
// This module deliberately has zero dependencies. It only recognizes names
// and supplied string values; it cannot learn what a value means or grow a
// branch for a workflow, file shape, session type, or destination.
// DOC: docs/internal/SNIPPETS-AND-MESSAGE-ACTIONS-UX.md

/** Named tokens may carry a single-line example after a pipe. */
export const VARIABLE_PATTERN = /\{\{([a-z][a-z0-9_]*)(?:\|([^{}\r\n]+))?\}\}/g;

/** The closed set the composer may populate without asking the operator. */
export const AUTO_VARIABLES = Object.freeze([
  "payload",
  "cwd",
  "session",
  "selection",
] as const);

/** Returns each variable in order, using its first supplied example. */
export function snippetVariables(body: string): { name: string; example?: string }[] {
  const examples = new Map<string, string | undefined>();
  for (const [, name, rawExample] of body.matchAll(VARIABLE_PATTERN)) {
    if (name && examples.get(name) === undefined) {
      examples.set(name, rawExample?.trim() || undefined);
    }
  }
  return Array.from(examples, ([name, example]) => ({ name, example }));
}

export function distinctVariables(body: string): string[] {
  return snippetVariables(body).map(({ name }) => name);
}

/**
 * Substitutes only explicitly supplied names. An absent name stays visible as a plain token so
 * unfinished text remains honest; an explicitly supplied empty string is a
 * deliberate value and therefore replaces the token.
 */
export function renderSnippet(body: string, values: Record<string, string>): string {
  return body.replace(VARIABLE_PATTERN, (_token, name: string) =>
    Object.prototype.hasOwnProperty.call(values, name) ? values[name] as string : `{{${name}}}`,
  );
}
