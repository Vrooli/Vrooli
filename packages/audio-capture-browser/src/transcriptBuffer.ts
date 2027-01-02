import { closingPunctuation, transcriptSeparator, uncommittedRemainder } from "./voice/trailingPartial";
import { transcriptRevisionWarnings, type RevisionWarnings } from "./transcriptRevision";

export interface TranscriptBufferSnapshot {
  /** Text that has crossed a segment-final or turn-end boundary. */
  readonly committedText: string;
  /** The latest replaceable hypothesis after the committed prefix. */
  readonly interimText: string;
  /** False for a duplicate segment or a revision after turn completion. */
  readonly accepted: boolean;
}

function normalize(text: string): string {
  return text.trim();
}

export { transcriptSeparator } from "./voice/trailingPartial";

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
  private finished = false;
  private committed = "";
  private interim = "";
  private segmentLocal = false;
  private readonly finalizedSegments = new Set<number>();

  reset(): TranscriptBufferSnapshot {
    this.finished = false;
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
    if (this.finished) return { ...this.snapshot(), accepted: false };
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
    if (this.finished || this.finalizedSegments.has(segmentIndex)) return { ...this.snapshot(), accepted: false };
    this.finalizedSegments.add(segmentIndex);
    const finalText = normalize(text);
    if (!finalText) return this.snapshot();

    this.committed = joinTranscriptText(this.committed, finalText);
    this.interim = this.segmentLocal ? "" : remainingPreview(this.interim, finalText);
    return this.snapshot();
  }

  /** Return the full draft once. A revised final supersedes earlier segments.
   * An empty envelope or the server's space-joined echo keeps the preview's
   * segment spacing. Null means the turn has already been delivered.
   */
  finishTurn(text: string): string | null {
    return this.finish(text, "whole");
  }

  /** Compare the accepted segments before the terminal replaces them.
   * A provider's review-only text takes precedence over the segment echo.
   */
  finishForReview(text: string, review?: string): { text: string; revision: RevisionWarnings | null } | null {
    const settled = this.committed;
    const draft = this.finishTurn(text);
    if (draft === null) return null;
    const suggestion = review || draft;
    return { text: suggestion, revision: transcriptRevisionWarnings(settled, suggestion) };
  }

  /** Incremental consumers have already delivered committed segments. */
  result(text: string): string | null {
    return this.finish(text, "incremental") || null;
  }

  private finish(text: string, mode: "whole" | "incremental"): string | null {
    if (this.finished) return null;
    this.finished = true;
    this.interim = "";
    const remainder = uncommittedRemainder({
      committedText: this.committed,
      latestPartial: text,
    });
    if (mode === "whole") {
      if (remainder !== null) this.committed = normalize(text);
      return this.committed;
    }
    const delivered = normalize(remainder ?? "");
    this.committed = joinTranscriptText(this.committed, delivered);
    return delivered;
  }
}

/** UTF-16 offsets captured together with the destination at activation. */
export interface TranscriptTarget {
  readonly value: string;
  readonly start: number;
  readonly end: number;
}

export function validTranscriptTarget(target: TranscriptTarget): boolean {
  const { value, start, end } = target;
  const valid = (offset: number) => Number.isInteger(offset) && offset >= 0 && offset <= value.length &&
    !(/[\uD800-\uDBFF]/.test(value.charAt(offset - 1)) && /[\uDC00-\uDFFF]/.test(value.charAt(offset)));
  return start <= end && valid(start) && valid(end);
}

/** Return a single controlled-field edit, or leave delivery to explicit recovery. */
export function insertTranscript(target: TranscriptTarget, current: string, transcript: string, mode: "dictation" | "literal" | "review" = "dictation") {
  const { value, start, end } = target;
  if (value !== current || !validTranscriptTarget(target)) return null;
  const left = value.slice(0, start);
  const right = value.slice(end);
  if (mode === "literal") return { value: left + transcript + right, caret: start + transcript.length };
  // Reviewed drafts can contain intentional paragraph breaks and indentation.
  // Raw recognizer output still needs boundary whitespace normalized.
  let words = mode === "review" ? transcript : transcript.trim();
  if (right && closingPunctuation.test(right) && words.endsWith(right[0]!)) words = words.slice(0, -1).trimEnd();
  if (!words.trim()) return null;
  const prefix = left + transcriptSeparator(left, words, "field") + words;
  const gap = transcriptSeparator(prefix, right, "field");
  return { value: prefix + gap + right, caret: prefix.length };
}
