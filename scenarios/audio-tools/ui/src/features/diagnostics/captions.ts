/// <reference lib="es2022.intl" />

import type { WordTimestamp } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";

type TimedWord = Pick<WordTimestamp, "word" | "startSeconds" | "endSeconds"> & { speakerId?: string };
type Cue = { start: number; end: number; textOffset: number; speakerId: string };
const graphemes = typeof Intl.Segmenter === "function" ? new Intl.Segmenter(undefined, { granularity: "grapheme" }) : undefined;

function lexicalText(text: string, normalization: "NFKC" | "NFKD" = "NFKC"): string {
  return text.normalize(normalization).toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, "");
}

export function wordsMatchTranscript(text: string, words: readonly TimedWord[]): boolean {
  const expected = lexicalText(text);
  return !!expected && lexicalText(words.map(({ word }) => word).join("")) === expected;
}

export function speakerNumber(id: string) {
  return /^speaker_(\d+)$/u.exec(id)?.[1];
}

export function speakerLabel(id: string) {
  const number = speakerNumber(id);
  return number ? "Speaker " + number : "Speaker unclear";
}

// Measure offsets in decomposed lexical text so a combining mark can share
// a displayed grapheme even if the timestamp provider reports a separate token.
function transcriptBoundaries(text: string) {
  const lexicalLength = lexicalText(text, "NFKD").length;
  const offsets = new Int32Array(lexicalLength + 1).fill(-1);
  const breaks = new Uint8Array(lexicalLength + 1);
  const ascii = /^\p{ASCII}*$/u.test(text);
  let consumed = 0;
  let lastEnd = 0;
  const record = (segment: string, index: number, length: number) => {
    if (!length) return;
    offsets[consumed] = index;
    if (lastEnd < index) {
      const separator = text.slice(lastEnd, index);
      const space = /\s\S*$/u.exec(separator)?.index ?? -1;
      const opener = separator.match(/[\p{Ps}\p{Pi}]+$/u)?.[0].length ?? 0;
      offsets[consumed] = space >= 0 ? lastEnd + space : index - opener;
      if (space >= 0 || /[.!?。！？]/u.test(separator)) breaks[consumed] = 1;
    }
    if (!ascii && /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u.test(segment)) breaks[consumed] = 1;
    consumed += length;
    lastEnd = index + segment.length;
  };
  if (ascii) {
    for (let i = 0; i < text.length; i++) {
      const ch = text.charAt(i);
      if (/[a-z0-9]/i.test(ch)) record(ch, i, 1);
    }
  } else if (graphemes) {
    for (const { segment, index } of graphemes.segment(text)) {
      record(segment, index, lexicalText(segment, "NFKD").length);
    }
  } else {
    for (const match of text.matchAll(/\P{M}\p{M}*|\p{M}+/gu)) {
      record(match[0], match.index, lexicalText(match[0], "NFKD").length);
    }
  }
  offsets[0] = 0;
  offsets[lexicalLength] = text.length;
  return consumed === lexicalLength ? { offsets, breaks, lexicalLength } : null;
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
  speakerAttributionAvailable = false,
  speakerAttributionPartial = false,
): string | null {
  if (!Number.isFinite(durationSeconds) || durationSeconds < 0 || !wordsMatchTranscript(transcript, words)) return null;

  // Blank lines delimit WebVTT cues, so keep source spacing on one cue line.
  const displayText = transcript.trim().replace(/[\r\n\u2028\u2029]+/gu, " ");
  const boundaries = transcriptBoundaries(displayText);
  if (!boundaries) return null;
  const { offsets, breaks, lexicalLength } = boundaries;
  const duration = durationSeconds > 0 ? Math.round(durationSeconds * 1000) : Infinity;
  const cues: string[] = [];
  const cueAt = (cue: Cue, text: string) => {
    let body = cueText(text);
    if (speakerAttributionAvailable) {
      body = `<v ${speakerLabel(cue.speakerId)}>${body}`;
    }
    return cueTime(cue.start) + " --> " + cueTime(cue.end) + "\n" + body;
  };
  let cue: Cue | undefined;
  let previousStart = 0;
  let consumed = 0;
  for (const { word, startSeconds, endSeconds, speakerId = "" } of words) {
    const length = lexicalText(word, "NFKD").length;
    if (!length) continue;
    const start = Math.round(startSeconds * 1000);
    const end = Math.round(endSeconds * 1000);
    if (!Number.isSafeInteger(start) || !Number.isSafeInteger(end) ||
        startSeconds < 0 || start < previousStart || endSeconds < startSeconds || end > duration) return null;
    previousStart = start;

    const cut = offsets[consumed] ?? -1;
    const canBreak = breaks[consumed] === 1;
    consumed += length;
    const tokenEnd = offsets[consumed] ?? -1;
    if (cue && speakerAttributionAvailable && cue.speakerId !== speakerId && cut >= 0) {
      const text = displayText.slice(cue.textOffset, cut).trim();
      if (text) cues.push(cueAt(cue, text));
      cue = undefined;
    }
    if (cue && cut >= 0 && canBreak && start >= cue.end) {
      const gap = start - cue.end;
      const text = displayText.slice(cue.textOffset, cut).trim();
      if (cue.start === cue.end) {
        if (gap >= 2000) return null;
      } else if (gap >= 2000 || (cue.end - cue.start >= 450 &&
          (gap >= 1000 || end - cue.start > 6000 || tokenEnd - cue.textOffset > 80 ||
            /[.!?。！？]$/u.test(text)))) {
        cues.push(cueAt(cue, text));
        cue = undefined;
      }
    }
    if (cue) {
      cue.end = Math.max(cue.end, end);
    } else {
      cue = { start, end, textOffset: cut, speakerId };
    }
  }
  if (!cue || cue.start === cue.end || consumed !== lexicalLength) return null;
  cues.push(cueAt(cue, displayText.slice(cue.textOffset).trim()));
  // Keep provenance in metadata so playback and cue timing stay unchanged.
  const note = speakerAttributionUnavailable
    ? "NOTE Speaker attribution unavailable\n\n"
    : speakerAttributionPartial ? "NOTE Speaker attribution is incomplete\n\n" : "";
  return "WEBVTT\n\n" + note + cues.join("\n\n") + "\n";
}
