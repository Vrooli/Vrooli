import { tens, units, wholeQuantity } from "./englishNumbers";

export type RevisionWarnings = { changedNegation?: true; changedNumber?: true };

const quantities = new Set([...units, ...tens, "hundred", "thousand", "million", "billion", "trillion"]);
const negation = /^(?:no|not|never|cannot|without|neither|nor|none|nothing|nobody|nowhere|[a-z]+n't)$/;
const sign = /^(?:minus|negative|plus|positive)$/;

function isNumber(word: string) {
  return quantities.has(word) || /\p{Nd}/u.test(word);
}

// Keep signs, fractions, dates, decimal separators and percentages attached.
// Ignore sentence punctuation and differences in spacing or apostrophe style.
function tokens(text: string): string[] {
  return text.normalize("NFKC").toLowerCase().replace(/’/g, "'").replace(/−/g, "-")
    .match(/[-+]?[.٫]?\p{Nd}+(?:[.,:/٫٬-]\p{Nd}+)*[%٪]?|[\p{L}\p{M}]+(?:'[\p{L}\p{M}]+)*/gu) ?? [];
}

/**
 * Compare settled segments with the final draft of the same turn. A preview
 * may be wrong by design, and a final may simply add the last segment.
 * Return review reasons only, never the superseded recognition.
 */
export function transcriptRevisionWarnings(settled: string, final: string): RevisionWarnings | null {
  if (!settled || !final || settled === final) return null;
  const before = tokens(settled);
  const after = tokens(final);
  let start = 0;
  while (start < before.length && before[start] === after[start]) start++;
  if (start === before.length) return null;

  let left = before.length;
  let right = after.length;
  while (left > start && right > start && before[left - 1] === after[right - 1]) {
    left--;
    right--;
  }

  // Allow a small, unambiguous quantity to switch between words and digits.
  // Leave codes with leading zeros, decimals and longer sequences intact.
  if (left - start <= 2 && right - start <= 2) {
    const original = wholeQuantity(before.slice(start, left).join(" "));
    if (original !== null && original === wholeQuantity(after.slice(start, right).join(" "))) return null;
  }

  const warnings: RevisionWarnings = {};
  for (const [words, end] of [[before, left], [after, right]] as const) {
    for (let i = start; i < end; i++) {
      const word = words[i]!;
      if (negation.test(word)) warnings.changedNegation = true;
      if (isNumber(word) || (sign.test(word) && isNumber(words[i + 1] ?? ""))) warnings.changedNumber = true;
    }
  }
  return warnings.changedNumber || warnings.changedNegation ? warnings : null;
}
