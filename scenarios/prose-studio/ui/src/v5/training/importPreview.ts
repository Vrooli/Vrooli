import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import type { RowSource } from "./importDocuments";
import { importCopy, type ImportCopy } from "./importCopy";
import { bytes, type Row } from "./rows";

export type PreviewIssue = {
  kind: "error" | "duplicate" | "passage" | "split";
  message: string;
  row?: number;
  file?: string;
  line?: number;
  excerpt?: string;
  peer?: { row: number; file?: string; excerpt?: string };
};

const MAX_ISSUES = 25;
const MIN_SHARED_PASSAGE = 48;

export function chunkRows(rows: Row[], maxBytes = 950000): Row[][] {
  const chunks: Row[][] = [];
  let current: Row[] = [];
  let size = 0;
  for (const row of rows) {
    const sizeOfRow = bytes(row) + 1;
    if (sizeOfRow > maxBytes) {
      throw new Error(i18n.t(strings.studioTraining.splitLong));
    }
    if (size + sizeOfRow > maxBytes) {
      if (current.length) chunks.push(current);
      current = [];
      size = 0;
    }
    current.push(row);
    size += sizeOfRow;
  }
  if (current.length) chunks.push(current);
  return chunks;
}

function clip(text: string, max = 180): string {
  const normalized = text.replace(/\s+/g, " ").trim();
  return normalized.length > max
    ? normalized.slice(0, max).trimEnd() + "…"
    : normalized;
}

function rowText(row: Row | undefined): string {
  return typeof row?.text === "string" ? row.text : "";
}

function normalizedText(row: Row): string {
  return typeof row.text === "string"
    ? row.text.replace(/\s+/g, " ").trim()
    : "";
}

function sourceKey(row: Row): string {
  const kind = typeof row.sourceKind === "string" ? row.sourceKind : "";
  const id = typeof row.sourceId === "string" ? row.sourceId : "";
  return id ? kind + ":" + id : "";
}

function makeIssue(
  rows: Row[],
  sources: RowSource[],
  kind: PreviewIssue["kind"],
  message: string,
  index: number,
  peerIndex?: number,
  excerpt?: string,
  peerExcerpt?: string,
): PreviewIssue {
  const peer =
    peerIndex === undefined
      ? undefined
      : {
          row: peerIndex + 1,
          file: sources[peerIndex]?.file,
          excerpt: peerExcerpt ?? clip(rowText(rows[peerIndex])),
        };
  return {
    kind,
    message,
    row: index + 1,
    file: sources[index]?.file,
    line: sources[index]?.line,
    excerpt: excerpt ?? clip(rowText(rows[index])),
    ...(peer ? { peer } : {}),
  };
}

function sourceIssues(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy,
): PreviewIssue[] {
  const first = new Map<string, number>();
  const issues: PreviewIssue[] = [];
  rows.forEach((row, index) => {
    const key = sourceKey(row);
    if (!key) return;
    const seen = first.get(key);
    if (seen === undefined) {
      first.set(key, index);
      return;
    }
    issues.push(
      makeIssue(rows, sources, "duplicate", copy.duplicateSource, index, seen),
    );
  });
  return issues;
}

function textIssues(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy,
): PreviewIssue[] {
  const first = new Map<string, number>();
  const issues: PreviewIssue[] = [];
  rows.forEach((row, index) => {
    const key = normalizedText(row);
    if (!key) return;
    const seen = first.get(key);
    if (seen === undefined) {
      first.set(key, index);
      return;
    }
    issues.push(
      makeIssue(rows, sources, "duplicate", copy.duplicateText, index, seen),
    );
  });
  return issues;
}

function paragraphKeys(row: Row): string[] {
  if (typeof row.text !== "string") return [];
  return row.text
    .split(/\n\s*\n/)
    .map((part) => part.replace(/\s+/g, " ").trim())
    .filter((part) => part.length >= MIN_SHARED_PASSAGE);
}

function passageIssues(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy,
): PreviewIssue[] {
  const first = new Map<string, { index: number; excerpt: string }>();
  const issues: PreviewIssue[] = [];
  rows.forEach((row, index) => {
    for (const paragraph of paragraphKeys(row)) {
      const seen = first.get(paragraph);
      if (!seen) {
        first.set(paragraph, { index, excerpt: clip(paragraph) });
        continue;
      }
      if (seen.index === index) continue;
      issues.push(
        makeIssue(
          rows,
          sources,
          "passage",
          copy.sharedPassage,
          index,
          seen.index,
          clip(paragraph),
          seen.excerpt,
        ),
      );
      if (issues.length >= MAX_ISSUES) return;
    }
  });
  return issues;
}

function threadOf(row: Row): string {
  return typeof row.threadId === "string" ? row.threadId : "";
}

function recordSide(
  side: { train?: number; holdout?: number },
  use: unknown,
  index: number,
) {
  if (use === "train") side.train ??= index;
  if (use === "holdout") side.holdout ??= index;
}

function splitIssue(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy,
  side: { train?: number; holdout?: number },
  use: unknown,
  index: number,
): PreviewIssue | undefined {
  if (side.train === undefined || side.holdout === undefined) return undefined;
  const current = use === "holdout" ? side.holdout : side.train;
  if (current !== index) return undefined;
  const peer = use === "holdout" ? side.train : side.holdout;
  return makeIssue(rows, sources, "split", copy.splitConflict, index, peer);
}

function splitIssues(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy,
): PreviewIssue[] {
  const sides = new Map<string, { train?: number; holdout?: number }>();
  const issues: PreviewIssue[] = [];
  rows.forEach((row, index) => {
    const thread = threadOf(row);
    if (!thread) return;
    const side = sides.get(thread) ?? {};
    recordSide(side, row.use, index);
    sides.set(thread, side);
    const conflict = splitIssue(rows, sources, copy, side, row.use, index);
    if (conflict) issues.push(conflict);
  });
  return issues;
}

/** Local review warnings with row addresses, source names and both excerpts. */
export function duplicateIssues(
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy = importCopy(),
): PreviewIssue[] {
  return [
    ...sourceIssues(rows, sources, copy),
    ...textIssues(rows, sources, copy),
    ...passageIssues(rows, sources, copy),
    ...splitIssues(rows, sources, copy),
  ]
    .sort((a, b) => (a.row ?? 0) - (b.row ?? 0))
    .slice(0, MAX_ISSUES);
}

/** Attach server row findings to the exact imported row and its source file. */
export function mapServerIssues(
  messages: string[],
  rows: Row[],
  sources: RowSource[],
  copy: ImportCopy = importCopy(),
): PreviewIssue[] {
  return messages.map((raw) => {
    const match = /^Row\s+(\d+)\s*:\s*(.*)$/i.exec(raw);
    if (!match) {
      return { kind: "error" as const, message: raw };
    }
    const rowNumber = Number(match[1]);
    const index = rowNumber - 1;
    if (index < 0 || index >= rows.length) {
      return { kind: "error" as const, message: raw };
    }
    const message = match[2] ?? raw;
    return makeIssue(
      rows,
      sources,
      "error",
      message.trim() || copy.duplicateSource,
      index,
    );
  });
}
