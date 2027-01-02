import { setLocale } from "../../i18n";
import { beforeEach, expect, it } from "vitest";
import type { RowSource } from "./importDocuments";
import { importCopy } from "./importCopy";
import {
  chunkRows,
  duplicateIssues,
  mapServerIssues,
} from "./importPreview";
import type { Row } from "./rows";

const copy = importCopy("en");

beforeEach(async () => {
  await setLocale("en");
});

it("chunks rows under the server limit and rejects oversized rows", () => {
  const rows: Row[] = Array.from({ length: 3 }, (_, index) => ({
    text: "x".repeat(400_000),
    index,
  }));
  expect(chunkRows(rows).map((chunk) => chunk.length)).toEqual([2, 1]);
  expect(() => chunkRows([{ text: "潮".repeat(320000) }])).toThrow(/950 KB/);
});

it("reports row-addressable duplicate and split issues with both excerpts", () => {
  const shared = "A shared passage that is long enough to surface in review.";
  const rows: Row[] = [
    {
      sourceKind: "file",
      sourceId: "a.md",
      text: shared,
      threadId: "thread-1",
      use: "train",
    },
    {
      sourceKind: "file",
      sourceId: "b.md",
      text: shared,
      threadId: "thread-1",
      use: "holdout",
    },
    {
      sourceKind: "file",
      sourceId: "a.md",
      text: "Different text",
      threadId: "other",
      use: "exclude",
    },
  ];
  const sources: RowSource[] = [
    { file: "a.md", kind: "file" },
    { file: "b.md", kind: "file", line: 4 },
    { file: "c.md", kind: "file" },
  ];
  const issues = duplicateIssues(rows, sources, copy);
  expect(issues.map((issue) => issue.kind)).toEqual(
    expect.arrayContaining(["duplicate", "passage", "split"]),
  );
  const duplicateText = issues.find((issue) => issue.message === copy.duplicateText);
  expect(duplicateText).toMatchObject({
    row: 2,
    file: "b.md",
    line: 4,
    excerpt: shared,
    peer: { row: 1, file: "a.md", excerpt: shared },
  });
  const repeatSource = issues.find((issue) => issue.message === copy.duplicateSource);
  expect(repeatSource).toMatchObject({
    row: 3,
    file: "c.md",
    peer: { row: 1, file: "a.md" },
  });
  const split = issues.find((issue) => issue.message === copy.splitConflict);
  expect(split).toMatchObject({
    row: 2,
    file: "b.md",
    peer: { row: 1, file: "a.md", excerpt: shared },
  });
});

it("maps server row issues onto the matching source and excerpt", () => {
  const rows: Row[] = [
    { text: "First document." },
    { text: "Second document." },
  ];
  const sources: RowSource[] = [
    { file: "one.md", kind: "file" },
    { file: "two.jsonl", kind: "jsonl", line: 3 },
  ];
  const issues = mapServerIssues(
    ["Row 2: repeated source ID", "General problem"],
    rows,
    sources,
    copy,
  );
  expect(issues[0]).toMatchObject({
    kind: "error",
    message: "repeated source ID",
    row: 2,
    file: "two.jsonl",
    line: 3,
    excerpt: "Second document.",
  });
  expect(issues[1]).toEqual({ kind: "error", message: "General problem" });
});
