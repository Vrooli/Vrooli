/// <reference lib="es2022.intl" />

export const closingPunctuation = /^[,.!?;:、。，！？：；）】」』]/u;
const listItem = /^(?:[0-9]+[.)]|[-*•]) /u;
const compactStart = /^[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}ー]/u;
const compactEnd = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}ー、。，！？：；）】」』]$/u;

/** Share segment spacing between preview, final delivery and field insertion. */
export function transcriptSeparator(left: string, right: string, boundary: "segment" | "field" = "segment"): string {
  if (!left || !right || /\s$/u.test(left) || /^\s/u.test(right) || closingPunctuation.test(right)) return "";
  if (boundary === "field" && (/[\p{Ps}\p{Pi}]$/u.test(left) || /^[\p{Pe}\p{Pf}]/u.test(right))) return "";
  if ((boundary === "field" || compactStart.test(right)) && compactEnd.test(left)) return "";
  if (listItem.test(right) && listItem.test(left.slice(left.lastIndexOf("\n") + 1))) return "\n";
  return " ";
}

/** Subtract the committed prefix from a running speech hypothesis. */
export interface UncommittedRemainderInput {
  /** The durable transcript committed this turn (segment-finals joined). */
  committedText: string;
  /** Latest interim hypothesis for the uncommitted tail. */
  latestPartial: string;
}

/**
 * Returns the durable text delta to append for the uncommitted tail beyond the
 * committed transcript, or null when there is no new text (empty
 * tail, or the partial adds nothing past what segment-finals already committed).
 */
export function uncommittedRemainder(input: UncommittedRemainderInput): string | null {
  const partial = input.latestPartial.trim();
  if (!partial) return null;
  const committed = input.committedText.trim();

  const end = committedPrefixEnd(committed, partial);
  const tail = partial.slice(end).trim();
  return tail ? transcriptSeparator(committed, tail) + tail : null;
}

// Segment joins on the server may leave a space before closing punctuation.
// Compare only the prefix so spacing and punctuation in new text survive.
function committedPrefixEnd(committed: string, partial: string): number {
  if (!committed) return 0;
  let end = committed.length;
  if (!partial.startsWith(committed)) {
    end = 0;
    for (let i = 0; i < committed.length; i++) {
      if (/^[,.!?;:]$/.test(committed[i]!)) {
        while (end < partial.length && /\s/.test(partial[end]!)) end++;
      }
      if (partial[end] !== committed[i]) return 0;
      end++;
    }
  }
  // A tail can start with the same letters as the commit ("go" / "good").
  // Consult word boundaries only for ambiguous joins, including languages
  // where two consecutive words can be written without a space.
  if (/[\p{L}\p{M}\p{N}_]$/u.test(committed)) {
    const next = partial.slice(end);
    if (/^['’‑-][\p{L}\p{M}\p{N}_]/u.test(next)) return 0;
    if (/^[\p{L}\p{M}\p{N}_]/u.test(next) &&
        wordBoundaries?.segment(partial).containing(end)?.index !== end) return 0;
  }
  return end;
}

const wordBoundaries = typeof Intl.Segmenter === "function"
  ? new Intl.Segmenter(undefined, { granularity: "word" })
  : undefined;
