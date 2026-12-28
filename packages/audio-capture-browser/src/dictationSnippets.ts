/** Local plain text only. A phrase is matched against one complete turn. */
export interface DictationSnippet {
  readonly phrase: string;
  readonly text: string;
}

export function snippetKey(phrase: string): string {
  return phrase.normalize("NFC").trim().replace(/[.!。！]$/u, "").trim().replace(/\s+/gu, " ").toLowerCase();
}

export function validateSnippets(input: unknown): readonly DictationSnippet[] {
  if (!Array.isArray(input)) throw new Error("invalid");
  const keys = new Set<string>();
  return input.map(row => {
    if (typeof row?.phrase !== "string" || typeof row.text !== "string" ||
        /[\r\n]/.test(row.phrase) || !row.text.trim()) throw new Error("invalid");
    const key = snippetKey(row.phrase);
    if (!/[\p{L}\p{N}]/u.test(key)) throw new Error("invalid");
    if (keys.has(key)) throw new Error("duplicate");
    keys.add(key);
    return { phrase: row.phrase.trim(), text: row.text.replace(/\r\n?/g, "\n") };
  });
}

export function resolveSnippet(spoken: string, entries: readonly DictationSnippet[], mode: "expand" | "literal"): string {
  if (mode !== "expand" || /[\r\n]/.test(spoken)) return spoken;
  const key = snippetKey(spoken);
  const matches = entries.filter(entry => snippetKey(entry.phrase) === key);
  return matches.length === 1 ? matches[0]!.text : spoken;
}
