import { expect, it } from "vitest";
import {
  headingMatchesPlanTitle,
  matchPlanChapter,
  parsePlan,
} from "./planAudit";
import { comparePlanToManuscript } from "./planComparison";

it("matches trimmed titles, chapter-number prefixes and exact numbered titles uniquely", () => {
  expect(headingMatchesPlanTitle(" 1. Biennial ", "Biennial", 1)).toBe(true);
  expect(headingMatchesPlanTitle("Biennial", "1. Biennial", 1)).toBe(true);
  expect(headingMatchesPlanTitle("1. Biennial", "1. Biennial", 1)).toBe(true);
  expect(headingMatchesPlanTitle("2. Biennial", "Biennial", 2)).toBe(true);
  expect(headingMatchesPlanTitle("2. Biennial", "Biennial", 1)).toBe(false);
  expect(headingMatchesPlanTitle("01. Biennial", "Biennial", 1)).toBe(false);
  expect(matchPlanChapter(["Biennial", "Load Limits"], "1. Biennial")).toEqual({
    status: "matched",
    chapter: 1,
  });
  expect(matchPlanChapter(["Biennial", "Load Limits"], "2. Biennial")).toEqual({
    status: "not-found",
  });
  expect(matchPlanChapter(["1. Biennial", "Biennial"], "Biennial")).toEqual({
    status: "ambiguous",
    chapters: [1, 2],
  });
});

it("reports structural, measured and repeated-text issues with excerpts", () => {
  const plan = parsePlan(
    JSON.stringify({
      title: "Book",
      continuity: "Ledger.",
      chapters: [
        {
          title: "One",
          brief: "b",
          carry: "c",
          minWords: 1,
          maxWords: 8,
          anchors: ["mark"],
        },
        { title: "Two", brief: "b", carry: "c", anchors: ["needed"] },
        { title: "Three", brief: "b", carry: "c" },
        { title: "Four", brief: "b", carry: "c" },
      ],
    }),
  );
  expect(plan).not.toBeNull();
  if (!plan) return;
  const repeated =
    "The bridge opened at dawn with a long repeated warning.";
  const comparison = comparePlanToManuscript(plan, [
    {
      id: "a",
      title: "1. One",
      text: `${repeated} More words make this chapter long. mark`,
    },
    {
      id: "b",
      title: "Three",
      text: `${repeated} Extra short copy.`,
    },
    { id: "c", title: "Two", text: "A different opening entirely here." },
    { id: "d", title: "Extra", text: "Unplanned chapter words." },
  ]);
  const kinds = new Set(comparison.findings.map((finding) => finding.kind));
  expect(kinds).toContain("missingChapter");
  expect(kinds).toContain("extraChapter");
  expect(kinds).toContain("reorderedChapters");
  expect(kinds).toContain("wordCount");
  expect(kinds).toContain("missingAnchor");
  expect(kinds).toContain("repeatedPassage");
  expect(kinds).toContain("recurringOpening");
  const word = comparison.findings.find((finding) => finding.kind === "wordCount");
  expect(word?.words).toBeGreaterThan(8);
  expect(word?.excerpt).toContain("The bridge opened");
  const anchor = comparison.findings.find(
    (finding) => finding.kind === "missingAnchor",
  );
  expect(anchor?.anchor).toBe("needed");
  expect(anchor?.chapter).toBe(2);
});

it("rejects ambiguous plan entries and headings in the book comparison", () => {
  const plan = parsePlan(
    JSON.stringify({
      title: "Book",
      continuity: "Ledger.",
      chapters: [
        { title: "One", brief: "b", carry: "c" },
        { title: "One", brief: "b", carry: "c" },
      ],
    }),
  );
  expect(plan).not.toBeNull();
  if (!plan) return;
  const comparison = comparePlanToManuscript(plan, [
    { id: "a", title: "One", text: "Text." },
  ]);
  expect(comparison.findings.filter((f) => f.kind === "ambiguousHeading")).toHaveLength(1);
  expect(comparison.findings.find((f) => f.kind === "ambiguousHeading")?.matchedChapters).toEqual([
    1, 2,
  ]);
});
