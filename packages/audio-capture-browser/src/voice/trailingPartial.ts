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

  // If the partial is the running FULL hypothesis, strip the committed prefix;
  // otherwise it is already a pure current-segment tail.
  let tail = partial;
  if (committed && partial.startsWith(committed)) {
    tail = partial.slice(committed.length).trim();
  }
  if (!tail) return null;

  // Space-separate from a non-empty committed transcript unless the tail opens
  // with closing punctuation. Mirrors handleSegmentFinal's join rule.
  const needsSpace = committed.length > 0 && !/^[\s,.!?;:]/.test(tail);
  return needsSpace ? ` ${tail}` : tail;
}
