import { headingMatchesPlanTitle, type ParsedPlan } from "./planAudit";

export type ComparisonPiece = {
  id: string;
  title: string;
  text: string;
};

export type PlanFindingKind =
  | "missingChapter"
  | "extraChapter"
  | "ambiguousHeading"
  | "ambiguousChapter"
  | "reorderedChapters"
  | "wordCount"
  | "missingAnchor"
  | "repeatedPassage"
  | "recurringOpening";

export type PlanOccurrence = {
  chapter?: number;
  chapterTitle?: string;
  pieceOrder: number;
  pieceTitle: string;
  excerpt: string;
};

export type PlanComparisonFinding = {
  id: string;
  kind: PlanFindingKind;
  chapter?: number;
  chapterTitle?: string;
  pieceOrder?: number;
  pieceTitle?: string;
  excerpt?: string;
  words?: number;
  minWords?: number;
  maxWords?: number;
  anchor?: string;
  matchedChapters?: number[];
  occurrences?: PlanOccurrence[];
  expected?: { chapter: number; title: string }[];
  actual?: PlanOccurrence[];
  phrase?: string;
};

export type PlanComparison = {
  plannedChapters: number;
  manuscriptChapters: number;
  findings: PlanComparisonFinding[];
};

const MIN_REPEATED_WORDS = 8;
const OPENING_WORDS = 3;

function countWords(text: string) {
  return text.match(/\S+/gu)?.length ?? 0;
}

function excerpt(text: string, limit = 220) {
  const clean = text.trim();
  if (clean.length <= limit) return clean;
  const cut = clean.slice(0, limit);
  const space = cut.lastIndexOf(" ");
  return (space > limit * 0.6 ? cut.slice(0, space) : cut).trimEnd() + "…";
}

function normalizePassage(text: string) {
  return text.replace(/\s+/gu, " ").trim().toLowerCase();
}

function isLongPassage(text: string) {
  const trimmed = text.trim();
  return (
    trimmed.length >= 30 && countWords(trimmed) >= MIN_REPEATED_WORDS
  );
}

function passageSegments(text: string) {
  const segments: string[] = [];
  const paragraphs = text.split(/\n\s*\n/u);
  for (const rawParagraph of paragraphs) {
    const paragraph = rawParagraph.trim();
    if (!paragraph) continue;
    if (isLongPassage(paragraph)) segments.push(paragraph);
    for (const rawSentence of paragraph.split(/(?<=[.!?…])["'”’)]*\s+/u)) {
      const sentence = rawSentence.trim();
      if (!sentence || sentence === paragraph) continue;
      if (isLongPassage(sentence)) segments.push(sentence);
    }
  }
  return segments;
}

function openingPhrase(text: string) {
  const leading = text.trimStart();
  const matches = [...leading.matchAll(/[\p{L}\p{N}]+(?:['’][\p{L}]+)?/gu)];
  if (matches.length < OPENING_WORDS) return null;
  const first = matches.slice(0, OPENING_WORDS);
  const last = first[first.length - 1];
  if (!last) return null;
  const end = last.index + last[0].length;
  return {
    key: first.map((match) => match[0].toLowerCase()).join(" "),
    phrase: leading.slice(0, end).replace(/\s+/gu, " ").trim(),
  };
}

function occurrenceFor(
  piece: ComparisonPiece,
  order: number,
  chapterForOrder: Map<number, number>,
  plan: ParsedPlan,
  limit = 220,
): PlanOccurrence {
  const chapter = chapterForOrder.get(order);
  return {
    chapter,
    chapterTitle: chapter ? plan.chapters[chapter - 1]?.title : undefined,
    pieceOrder: order,
    pieceTitle: piece.title,
    excerpt: excerpt(piece.text, limit),
  };
}

export function comparePlanToManuscript(
  plan: ParsedPlan,
  pieces: readonly ComparisonPiece[],
): PlanComparison {
  const findings: PlanComparisonFinding[] = [];
  const assignments = new Map<number, { piece: ComparisonPiece; order: number }[]>();
  const ambiguousTouched = new Set<number>();

  pieces.forEach((piece, index) => {
    const order = index + 1;
    const matches: number[] = [];
    plan.chapters.forEach((chapter, chapterIndex) => {
      if (
        headingMatchesPlanTitle(piece.title, chapter.title, chapterIndex + 1)
      )
        matches.push(chapterIndex + 1);
    });
    if (matches.length === 0) {
      findings.push({
        id: `extra:${order}`,
        kind: "extraChapter",
        pieceOrder: order,
        pieceTitle: piece.title,
        excerpt: excerpt(piece.text),
      });
      return;
    }
    if (matches.length > 1) {
      matches.forEach((chapter) => ambiguousTouched.add(chapter));
      findings.push({
        id: `ambiguous-heading:${order}`,
        kind: "ambiguousHeading",
        pieceOrder: order,
        pieceTitle: piece.title,
        matchedChapters: matches,
        occurrences: matches.map((chapter) => ({
          chapter,
          chapterTitle: plan.chapters[chapter - 1]?.title,
          pieceOrder: order,
          pieceTitle: piece.title,
          excerpt: excerpt(piece.text, 160),
        })),
        excerpt: excerpt(piece.text),
      });
      return;
    }
    const chapter = matches[0];
    if (chapter === undefined) return;
    const list = assignments.get(chapter) ?? [];
    list.push({ piece, order });
    assignments.set(chapter, list);
  });

  plan.chapters.forEach((chapter, index) => {
    const number = index + 1;
    const list = assignments.get(number) ?? [];
    if (list.length === 0) {
      if (!ambiguousTouched.has(number)) {
        findings.push({
          id: `missing:${number}`,
          kind: "missingChapter",
          chapter: number,
          chapterTitle: chapter.title,
        });
      }
    } else if (list.length > 1) {
      findings.push({
        id: `ambiguous-chapter:${number}`,
        kind: "ambiguousChapter",
        chapter: number,
        chapterTitle: chapter.title,
        occurrences: list.map((item) => ({
          chapter: number,
          chapterTitle: chapter.title,
          pieceOrder: item.order,
          pieceTitle: item.piece.title,
          excerpt: excerpt(item.piece.text, 160),
        })),
        excerpt: excerpt(list[0]?.piece.text ?? ""),
      });
    }
  });

  const chapterForOrder = new Map<number, number>();
  for (const [chapter, list] of assignments) {
    const only = list[0];
    if (list.length === 1 && only) chapterForOrder.set(only.order, chapter);
  }

  const matchedOrder = [...chapterForOrder.entries()]
    .map(([order, chapter]) => {
      const list = assignments.get(chapter) ?? [];
      const item = list[0];
      if (!item) return null;
      return {
        chapter,
        chapterTitle: plan.chapters[chapter - 1]?.title ?? "",
        piece: item.piece,
        order,
      };
    })
    .filter((item): item is NonNullable<typeof item> => item !== null)
    .sort((a, b) => a.order - b.order);
  const plannedOrder = [...matchedOrder].sort((a, b) => a.chapter - b.chapter);
  if (
    matchedOrder.length > 1 &&
    matchedOrder.some((item, index) => item.chapter !== plannedOrder[index]?.chapter)
  ) {
    const actual = matchedOrder.map((item) => ({
      chapter: item.chapter,
      chapterTitle: item.chapterTitle,
      pieceOrder: item.order,
      pieceTitle: item.piece.title,
      excerpt: excerpt(item.piece.text, 140),
    }));
    findings.push({
      id: "reordered",
      kind: "reorderedChapters",
      expected: plannedOrder.map((item) => ({
        chapter: item.chapter,
        title: item.chapterTitle,
      })),
      actual,
      occurrences: actual,
    });
  }

  plan.chapters.forEach((chapter, index) => {
    const number = index + 1;
    const list = assignments.get(number) ?? [];
    if (list.length !== 1) return;
    const only = list[0];
    if (!only) return;
    const { piece, order } = only;
    const words = countWords(piece.text);
    if (chapter.minWords && chapter.minWords > 0 && words < chapter.minWords) {
      findings.push({
        id: `words:${number}`,
        kind: "wordCount",
        chapter: number,
        chapterTitle: chapter.title,
        pieceOrder: order,
        pieceTitle: piece.title,
        words,
        minWords: chapter.minWords,
        maxWords: chapter.maxWords,
        excerpt: excerpt(piece.text),
      });
    } else if (
      chapter.maxWords &&
      chapter.maxWords > 0 &&
      words > chapter.maxWords
    ) {
      findings.push({
        id: `words:${number}`,
        kind: "wordCount",
        chapter: number,
        chapterTitle: chapter.title,
        pieceOrder: order,
        pieceTitle: piece.title,
        words,
        minWords: chapter.minWords,
        maxWords: chapter.maxWords,
        excerpt: excerpt(piece.text),
      });
    }
    chapter.anchors.forEach((anchor, anchorIndex) => {
      if (!anchor.trim() || piece.text.includes(anchor)) return;
      findings.push({
        id: `anchor:${number}:${anchorIndex}`,
        kind: "missingAnchor",
        chapter: number,
        chapterTitle: chapter.title,
        pieceOrder: order,
        pieceTitle: piece.title,
        anchor,
        excerpt: excerpt(piece.text),
      });
    });
  });

  const repeated = new Map<
    string,
    { text: string; byPiece: Map<number, PlanOccurrence> }
  >();
  pieces.forEach((piece, index) => {
    const order = index + 1;
    for (const segment of passageSegments(piece.text)) {
      const key = normalizePassage(segment);
      if (!key) continue;
      const group = repeated.get(key) ?? {
        text: segment,
        byPiece: new Map<number, PlanOccurrence>(),
      };
      if (!group.byPiece.has(order)) {
        group.byPiece.set(
          order,
          occurrenceFor(piece, order, chapterForOrder, plan, 240),
        );
      }
      repeated.set(key, group);
    }
  });
  const repeatedGroups = [...repeated.entries()]
    .filter(([, group]) => group.byPiece.size > 1)
    .sort((a, b) => b[0].length - a[0].length);
  const keptRepeated: typeof repeatedGroups = [];
  for (const [key, group] of repeatedGroups) {
    const contained = keptRepeated.some(
      ([longerKey, longer]) =>
        longerKey.includes(key) &&
        [...group.byPiece.keys()].every((order) => longer.byPiece.has(order)),
    );
    if (!contained) keptRepeated.push([key, group]);
  }
  keptRepeated
    .sort(
      (a, b) =>
        Math.min(...a[1].byPiece.keys()) - Math.min(...b[1].byPiece.keys()) ||
        b[0].length - a[0].length,
    )
    .forEach(([key, group]) => {
      const repeatExcerpt = excerpt(group.text, 240);
      const occurrences = [...group.byPiece.values()]
        .map((occurrence) => ({ ...occurrence, excerpt: repeatExcerpt }))
        .sort((a, b) => a.pieceOrder - b.pieceOrder);
      findings.push({
        id: `repeated:${key.slice(0, 48)}:${occurrences.length}`,
        kind: "repeatedPassage",
        phrase: excerpt(group.text, 180),
        excerpt: occurrences[0]?.excerpt,
        occurrences,
      });
    });

  const openings = new Map<
    string,
    { phrase: string; occurrences: PlanOccurrence[] }
  >();
  pieces.forEach((piece, index) => {
    const order = index + 1;
    const opening = openingPhrase(piece.text);
    if (!opening) return;
    const group = openings.get(opening.key) ?? {
      phrase: opening.phrase,
      occurrences: [],
    };
    group.occurrences.push(occurrenceFor(piece, order, chapterForOrder, plan, 160));
    openings.set(opening.key, group);
  });
  for (const [key, group] of openings) {
    if (group.occurrences.length < 2) continue;
    const occurrences = group.occurrences.sort(
      (a, b) => a.pieceOrder - b.pieceOrder,
    );
    findings.push({
      id: `opening:${key}`,
      kind: "recurringOpening",
      phrase: group.phrase,
      excerpt: occurrences[0]?.excerpt,
      occurrences,
    });
  }

  return {
    plannedChapters: plan.chapters.length,
    manuscriptChapters: pieces.length,
    findings,
  };
}
