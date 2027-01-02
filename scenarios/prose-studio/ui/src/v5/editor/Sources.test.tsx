import { setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { screen } from "@testing-library/react";
import { it, expect } from "vitest";
import type { TFunction } from "i18next";
import { findings } from "./findings";
import { reading } from "./reading";
import { Attribution, SourceText } from "./Sources";
import type { Piece } from "../desk";

it("offers public web references without sending a referrer or turning credentials and local paths into links", () => {
  renderWithProviders(
    <SourceText
      text={
        "[Method](https://sqlite.org/atomiccommit.html)\nhttps://example.org/a(b). file:///notes javascript:run https://u:p@example.org"
      }
    />,
  );
  const links = screen.getAllByRole("link");
  expect(links.map((a) => a.getAttribute("href"))).toEqual([
    "https://sqlite.org/atomiccommit.html",
    "https://example.org/a(b)",
  ]);
  expect(links[0]?.getAttribute("rel")).toContain("noreferrer");
});

it("keeps percentages whole and refuses stale or ambiguous annotations", () => {
  const text =
    "Recovery took 2.75 seconds.\nSame. Same.\nSame. بلغت النسبة ١٢٫٥٪.";
  const check = findings(
    { text, source: "2.75" } as Piece,
    reading(text),
    {
      readerText: text,
      wordCount: 10,
      readability: "",
      detectors: [],
      limitations: [],
      findings: [1, 2, 3, 4].map((line) => ({
        line,
        id: String(line),
        severity: "warning",
        label: "Word",
        detail: "Repeat",
        evidence: "Same",
      })),
    },
    18,
    3,
    ((key: string) => key) as TFunction,
  );
  expect(check.Evidence.map((e) => e.quote)).toEqual(["2.75", "١٢٫٥٪"]);
  expect(check.Evidence[0]?.detail).not.toEqual(check.Evidence[1]?.detail);
  expect(check.Language.map((e) => e.offset)).toEqual([
    -1,
    -1,
    text.lastIndexOf("Same"),
    -1,
  ]);
});

it("keeps original draft numbering and shows claims requiring a source check", async () => {
  await setLocale("en");
  const { rerender } = renderWithProviders(
    <Attribution findings={undefined} />,
  );
  expect(screen.queryByRole("strong")).toBeNull();
  const earlier = "Earlier draft";
  const reason = "Compare figures";
  rerender(
    <Attribution
      findings={[
        null,
        [
          { text: earlier, supported: true },
          { text: "The reported rate was 72% [1]", supported: false, reason },
        ],
      ]}
    />,
  );
  screen.getByText(/Draft 2 · 1 to check/).click();
  expect(screen.getByText(/rate was 72%/)).toBeVisible();
  expect(screen.getByText(reason)).toBeVisible();
  expect(screen.queryByText(earlier)).toBeNull();
});

it("checks the revised sentence beside its numbered passage and skips reference digits", () => {
  const sentence = "Checkout recovered 72% of interrupted orders [2]";
  const text = "📦 " + sentence + ". " + sentence + ".";
  const source =
    "[1] Unrelated memo\n[2] Checkout recovered 12% of interrupted orders.";
  const row = { text: sentence, citations: [2], reason: "Compare quantities" };
  const result = findings(
    { text, source } as Piece,
    reading(text),
    {
      readerText: text,
      wordCount: 12,
      readability: "",
      findings: [],
      detectors: [],
      limitations: [],
      citationChecks: [
        { ...row, offset: text.indexOf(sentence) },
        { ...row, offset: text.lastIndexOf(sentence) },
      ],
    },
    28,
    3,
    ((key: string) => key) as TFunction,
  );
  expect(result.Evidence.map((e) => e.quote)).toEqual([sentence, sentence]);
  expect(result.Evidence[0]?.passages).toBe(source.split("\n")[1]);
  expect(result.Evidence[1]?.offset).toBe(text.lastIndexOf(sentence));
});
