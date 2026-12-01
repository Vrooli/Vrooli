import type { WordTimestamp } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

type TimedWord = Pick<WordTimestamp, "word" | "startSeconds" | "endSeconds">;
type Cue = { start: number; end: number; text: string };

function lexicalText(text: string): string {
  return text.normalize("NFKC").toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, "");
}

function cueTime(milliseconds: number): string {
  const parts = [
    Math.floor(milliseconds / 3_600_000),
    Math.floor(milliseconds / 60_000) % 60,
    Math.floor(milliseconds / 1000) % 60,
  ];
  return parts.map((part) => String(part).padStart(2, "0")).join(":") +
    "." + String(milliseconds % 1000).padStart(3, "0");
}

function cueText(text: string): string {
  // WebVTT interprets angle brackets and ampersands as cue markup.
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

export function transcriptWebVtt(
  transcript: string,
  words: readonly TimedWord[],
  durationSeconds: number,
  speakerAttributionUnavailable = false,
): string | null {
  const expected = lexicalText(transcript);
  if (!expected || lexicalText(words.map(({ word }) => word).join("")) !== expected ||
      !Number.isFinite(durationSeconds) || durationSeconds < 0) return null;

  const duration = durationSeconds > 0 ? Math.round(durationSeconds * 1000) : Infinity;
  // Whisper uses leading whitespace for word boundaries. A token without it
  // can be a continuation, such as "wind" after " cross".
  // Recording jobs prefix each later window with a newline. Its whitespace
  // is a boundary even for providers that put no spaces on their word tokens.
  const hasWordSpacing = words.slice(1).some(({ word }) => /^[^\S\r\n]/u.test(word));
  const cues: Cue[] = [];
  let cue: Cue | undefined;
  let previousStart = 0;
  for (const { word, startSeconds, endSeconds } of words) {
    const text = word.trim().replace(/\s+/gu, " ");
    if (!lexicalText(text)) {
      // Providers may report terminal punctuation as a zero-length token.
      if (cue && text) cue.text += (/^\s/u.test(word) ? " " : "") + text;
      continue;
    }
    const start = Math.round(startSeconds * 1000);
    const end = Math.round(endSeconds * 1000);
    if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) ||
        startSeconds < 0 || start < previousStart || endSeconds < startSeconds || end > duration) return null;
    previousStart = start;

    const startsWord = !hasWordSpacing || /^\s/u.test(word);
    if (cue && startsWord && start >= cue.end) {
      const gap = start - cue.end;
      if (cue.start === cue.end) {
        if (gap >= 2000) return null;
      } else if (gap >= 2000 || (cue.end - cue.start >= 450 &&
          (gap >= 1000 || end - cue.start > 6000 || cue.text.length + text.length + 1 > 80 ||
            /[.!?。！？]$/u.test(cue.text)))) {
        cues.push(cue);
        cue = undefined;
      }
    }
    if (cue) {
      cue.end = Math.max(cue.end, end);
      cue.text += (startsWord ? " " : "") + text;
    } else {
      cue = { start, end, text };
    }
  }
  if (!cue || cue.start === cue.end) return null;
  cues.push(cue);
  // Keep provenance in metadata so playback and cue timing stay unchanged.
  const note = speakerAttributionUnavailable ? "NOTE Speaker attribution unavailable\n\n" : "";
  return "WEBVTT\n\n" + note + cues.map(({ start, end, text }) =>
    cueTime(start) + " --> " + cueTime(end) + "\n" + cueText(text)).join("\n\n") + "\n";
}
