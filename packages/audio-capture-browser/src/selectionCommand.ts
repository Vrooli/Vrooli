import { structureDictation } from "./dictationFormatting";
import { smallDollarAmount, units } from "./englishNumbers";
import { validTranscriptTarget, type TranscriptTarget } from "./transcriptBuffer";

/** A proposal has no authority to change an editor or dispatch an action. */
export interface SelectionProposal {
  readonly target: TranscriptTarget;
  readonly spoken: string;
  readonly before: string;
  readonly after: string;
  readonly rule: "case" | "replace" | "format";
}

const phrase = /^[\p{L}\p{N}][\p{L}\p{M}\p{N}'’_-]*(?: [\p{L}\p{N}][\p{L}\p{M}\p{N}'’_-]*)*$/u;

export function proposeSelectionEdit(target: TranscriptTarget, spoken: string): SelectionProposal | null {
  if (!validTranscriptTarget(target) || /[\r\n]/.test(spoken)) return null;
  const before = target.value.slice(target.start, target.end);
  if (!before.trim()) return null;
  const words = spoken.trim().replace(/\.$/, "");
  const format = /^format selection as (?:an? )?(message|email|bullet list|numbered list)$/i.exec(words)?.[1].toLowerCase();
  if (format) {
    let after: string | undefined;
    if (format === "message" || format === "email") {
      after = structureDictation(before, format)?.after;
    } else {
      const lines = before.split("\n");
      if (lines.length < 2 || lines.some(line => !line.trim() || /^(?:\s|(?:[-*•]|\d+[.)]) )/.test(line))) return null;
      after = lines.map((line, i) => (format === "bullet list" ? "- " : `${i + 1}. `) + line).join("\n");
    }
    return after ? { target, spoken, before, after, rule: "format" } : null;
  }
  const casing = /^(upper|lower) ?case selection$/i.exec(words);
  let after: string;
  if (casing) {
    after = casing[1].toLowerCase() === "upper" ? before.toUpperCase() : before.toLowerCase();
  } else {
    const command = /^(change|replace) (.+)$/i.exec(words);
    if (!command) return null;
    const parts = command[2].split(command[1].toLowerCase() === "change" ? / to /i : / with /i);
    if (parts.length !== 2 || /\b(?:or|maybe|possibly|instead|sorry)\b/i.test(parts[1])) return null;
    const amount = smallDollarAmount(before);
    if (amount !== null) {
      const next = smallDollarAmount(parts[1]);
      if (smallDollarAmount(parts[0]) !== amount || next === null || next === amount) return null;
      after = before.startsWith("$") ? "$" + next : units[next] + (next === 1 ? " dollar" : " dollars");
    } else {
      if (!parts.every(part => phrase.test(part))) return null;
      if (parts[0].normalize().toLowerCase() !== before.normalize().toLowerCase()) return null;
      after = parts[1];
    }
  }
  if (after === before) return null;
  return { target, spoken, before, after, rule: casing ? "case" : "replace" };
}
