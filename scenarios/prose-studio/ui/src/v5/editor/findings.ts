import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import type { InspectionResult } from "../../features/inspection/client";
import type { Piece } from "../desk";
import type { reading } from "./reading";
import { sourceComparisons, type Comparison } from "./comparison";
export type Finding = {
  comparison?: Comparison;
  passages?: string;
  id: string;
  label: string;
  quote: string;
  detail: string;
  offset: number;
};
export type Stats = ReturnType<typeof reading>;
export const sections = [
  ["AI", strings.studioEditor.aiDetection],
  ["Evidence", strings.studioEditor.facts],
  ["Continuity", strings.studioEditor.continuity],
  ["Language", strings.studioEditor.language],
  ["Rhythm", strings.studioEditor.rhythm],
  ["Return", strings.studioEditor.handback],
] as const;
function citationChecks(
  p: Piece,
  analysis: InspectionResult | undefined,
  t: TFunction,
): Finding[] {
  const notes = new Map<number, string>();
  for (const line of p.source?.split("\n") ?? []) {
    const marker = line.trim().match(/^\[(\d+)\]\s/);
    if (marker) notes.set(Number(marker[1]), line);
  }
  return (analysis?.citationChecks ?? []).map((row, i) => {
    const offset =
      p.text.slice(row.offset, row.offset + row.text.length) === row.text
        ? row.offset
        : -1;
    return {
      id: "citation-" + String(i),
      quote: row.text,
      offset,
      label: t(strings.studioEditor.checkCitation),
      detail: row.reason,
      passages: row.citations
        ?.map((n) => notes.get(n))
        .filter(Boolean)
        .join("\n"),
    };
  });
}
export function findings(
  p: Piece,
  stats: Stats,
  analysis: InspectionResult | undefined,
  limit: number,
  threshold: number,
  t: TFunction,
) {
  const evidence = sourceComparisons(p, t),
    rhythm: Finding[] = [],
    signals: Finding[] = [];
  const compared = new Set(evidence.map((e) => e.offset));
  const number =
    /(?<![\p{L}\p{Nd}_])\p{Nd}+(?:[:.,٫٬]\p{Nd}+)*(?:[%٪]|(?![\p{L}\p{Nd}_]))/gu;
  const checks = citationChecks(p, analysis, t);
  for (const check of checks) {
    if (check.offset < 0) continue;
    for (const match of check.quote.matchAll(number))
      compared.add(check.offset + match.index);
  }
  const figures = new Set(p.source?.match(number));
  const first = new Map<string, number>();
  for (const line of stats.lines) {
    const opener = line.text.match(/^\p{L}+/u)?.[0].toLowerCase();
    if (opener) first.set(opener, (first.get(opener) ?? 0) + 1);
  }
  for (const line of stats.lines) {
    const value = {
      quote: line.text,
      offset: line.start,
      id: String(line.start),
    };
    const opener = line.text.match(/^\p{L}+/u)?.[0].toLowerCase();
    if (opener && (first.get(opener) ?? 0) >= threshold)
      signals.push({
        ...value,
        label: t(strings.studioEditor.repeatedOpening),
        detail: t(strings.studioEditor.severalSentencesStartWithThisWordRepeti),
      });
    if (line.words >= limit)
      rhythm.push({
        ...value,
        label: t(strings.studioEditor.longSentence),
        detail: t(
          strings.studioEditor.countWordsReadAloudAndListenForANatural,
          { count: line.words },
        ),
      });
    for (const match of line.text.matchAll(number)) {
      const offset = line.start + match.index;
      if (compared.has(offset)) continue;
      if (
        p.text[offset - 1] === "[" &&
        p.text[offset + match[0].length] === "]"
      )
        continue;
      const supported = figures.has(match[0]);
      evidence.push({
        id: String(offset),
        offset,
        quote: match[0],
        label: t(strings.studioEditor.checkThisFigure),
        detail: supported
          ? t(strings.studioEditor.alsoAppearsInYourSourceCheckWhatItRefer)
          : t(strings.studioEditor.exactFigureNotFoundInTheAttachedMateria),
      });
    }
  }
  const starts = [0];
  for (const newline of p.text.matchAll(/\n/g)) starts.push(newline.index + 1);
  const language = (analysis?.findings ?? [])
    .filter((f) => f.severity !== "info")
    .map((f) => {
      const quote = f.evidence ?? "";
      const line = f.line === undefined ? undefined : f.line - 1;
      const start = line === undefined ? 0 : starts[line];
      const scope =
        line === undefined
          ? p.text
          : start === undefined
            ? ""
            : p.text.slice(start, starts[line + 1]);
      const pos = quote ? scope.indexOf(quote) : -1;
      return {
        id: f.id,
        quote,
        offset:
          start === undefined || pos < 0 || scope.indexOf(quote, pos + 1) >= 0
            ? -1
            : start + pos,
        label: f.label,
        detail: f.detail,
      };
    });
  return {
    AI: signals,
    Evidence: [...checks, ...evidence],
    Language: language,
    Rhythm: rhythm,
    Return: [],
  };
}
