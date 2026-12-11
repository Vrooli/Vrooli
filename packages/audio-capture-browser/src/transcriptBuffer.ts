import { uncommittedRemainder } from "./voice/trailingPartial";

export interface TranscriptBufferSnapshot {
  /** Text that has crossed a segment-final or turn-end boundary. */
  readonly committedText: string;
  /** The latest replaceable hypothesis after the committed prefix. */
  readonly interimText: string;
  /** False when a duplicate segment-final was ignored. */
  readonly accepted: boolean;
}

function normalize(text: string): string {
  return text.trim();
}

/**
 * The one spacing rule every dictation surface must agree on: punctuation
 * attaches to the word before it, anything else gets a single separating space.
 *
 * Returns the separator rather than the joined string because the composer
 * overlays draw settled and unsettled text as two separate elements and need
 * the gap between them, while the buffer needs the concatenation. Both call
 * this so a surface can never drift from the transcript it is previewing.
 */
export function transcriptSeparator(left: string, right: string): string {
  if (!left || !right) return "";
  if (/\s$/.test(left)) return "";
  return /^[,.!?;:]/.test(right) ? "" : " ";
}

/** Join settled text to the text that follows it. See `transcriptSeparator`. */
export function joinTranscriptText(left: string, right: string): string {
  const a = normalize(left);
  const b = normalize(right);
  if (!a) return b;
  if (!b) return a;
  return `${a}${transcriptSeparator(a, b)}${b}`;
}

const words = /[\p{L}\p{M}\p{N}]+(?:['’‑-][\p{L}\p{M}\p{N}]+)*/gu;

/** Keep a legacy preview's surplus words only if its prefix matches the commit. */
function remainingPreview(interim: string, final: string): string {
  const committed = final.toLowerCase().match(words);
  if (!committed?.length) return interim.startsWith(final) ? interim.slice(final.length).trim() : "";
  const preview = interim.matchAll(words);
  for (const word of committed) {
    if (preview.next().value?.[0].toLowerCase() !== word) return "";
  }
  const firstNewWord = preview.next().value;
  if (!firstNewWord) return "";
  return interim.startsWith(final) ? interim.slice(final.length).trim() : interim.slice(firstNewWord.index);
}

/**
 * Stateful transcript boundary handling for streaming dictation.
 *
 * Segment-finals retire the active segment preview. Legacy rolling previews
 * can extend beyond the commit, so a matching uncovered suffix stays visible.
 */
export class TranscriptBuffer {
  private committed = "";
  private interim = "";
  private segmentLocal = false;
  private readonly finalizedSegments = new Set<number>();

  reset(): TranscriptBufferSnapshot {
    this.committed = "";
    this.interim = "";
    this.segmentLocal = false;
    this.finalizedSegments.clear();
    return this.snapshot();
  }

  snapshot(): TranscriptBufferSnapshot {
    return { committedText: this.committed, interimText: this.interim, accepted: true };
  }

  /** Replace the current interim hypothesis; never append it. */
  partial(text: string, segmentLocal = false): TranscriptBufferSnapshot {
    this.segmentLocal = segmentLocal;
    const remainder = segmentLocal ? text : uncommittedRemainder({
      committedText: this.committed,
      latestPartial: text,
    });
    this.interim = normalize(remainder ?? "");
    return this.snapshot();
  }

  /**
   * Commit one server segment and retain an identifiable legacy preview tail.
   * Duplicate segment indexes are harmless and produce no delivery.
   */
  segmentFinal(text: string, segmentIndex: number): TranscriptBufferSnapshot {
    if (this.finalizedSegments.has(segmentIndex)) return { ...this.snapshot(), accepted: false };
    this.finalizedSegments.add(segmentIndex);
    const finalText = normalize(text);
    if (!finalText) return this.snapshot();

    this.committed = joinTranscriptText(this.committed, finalText);
    this.interim = this.segmentLocal ? "" : remainingPreview(this.interim, finalText);
    return this.snapshot();
  }

  /**
   * Accept the provider's turn-end text. Providers may send either the pure
   * tail or a full running hypothesis, so committed-prefix subtraction is
   * applied before delivery.
   */
  result(text: string): string | null {
    const finalText = normalize(text);
    // A terminal result replaces speculative text, including stale partials
    // that disagree with the committed casing, punctuation or wording.
    this.interim = "";
    if (!finalText) return null;

    const delta = uncommittedRemainder({
      committedText: this.committed,
      latestPartial: finalText,
    });
    const delivered = normalize(delta ?? "");
    this.committed = joinTranscriptText(this.committed, delivered);
    return delivered || null;
  }
}
