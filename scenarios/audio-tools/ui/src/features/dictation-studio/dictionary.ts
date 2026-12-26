export const dictionaryLimit = 512;

export function dictionaryTerms(text: string): string[] {
  const lines = text.normalize().split(/\r\n?|\n/).map(line => line.trim().replace(/\s+/g, " "));
  return [...new Set(lines.filter(Boolean))];
}

// Accept only a bounded plain-text list. Never truncate or replace an existing
// dictionary when a file is invalid or the combined list would overflow.
export async function mergeDictionary(current: string, file: File): Promise<string> {
  if (file.size > dictionaryLimit * 4) throw new Error("dictionary_size");
  const text = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
  if (/[^\P{Cc}\t\r\n]/u.test(text)) throw new Error("dictionary_control");
  const incoming = dictionaryTerms(text);
  const merged = dictionaryTerms([current, ...incoming].join("\n")).join("\n");
  if (!incoming.length || merged.length > dictionaryLimit) throw new Error("dictionary_size");
  return merged;
}
