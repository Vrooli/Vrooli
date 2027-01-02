import { describe, expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { FindingCard } from "./FindingCard";
import { findingContext } from "./findingContext";
import type { Finding } from "./findings";
import type { Piece } from "../desk";
import type { Workspace } from "./useDraft";
import { chapter } from "./editorFixture";

function hasLoneSurrogate(value: string) {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff) {
      const next = value.charCodeAt(i + 1);
      if (!(next >= 0xdc00 && next <= 0xdfff)) return true;
      i++;
    } else if (code >= 0xdc00 && code <= 0xdfff) return true;
  }
  return false;
}

describe("findingContext", () => {
  it("trims long context at word boundaries and marks truncation with ellipses", () => {
    const text =
      "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty twentyone twentytwo twentythree twentyfour twentyfive twentysix twentyseven";
    const quote = "fourteen fifteen sixteen";
    const offset = text.indexOf(quote);
    const { before, after } = findingContext(text, offset, quote);
    const beforeText = text.slice(0, offset);
    const afterText = text.slice(offset + quote.length);
    expect(before.startsWith("…")).toBe(true);
    expect(before).not.toMatch(/^\s|…\s*$/);
    const left = before.slice(1);
    expect(beforeText.endsWith(left)).toBe(true);
    const leftStart = beforeText.length - left.length;
    expect(leftStart === 0 || /\s/.test(beforeText.charAt(leftStart - 1))).toBe(true);
    expect(after.endsWith("…")).toBe(true);
    const right = after.slice(0, -1);
    expect(afterText.startsWith(right)).toBe(true);
    expect(right === "" || /\s/.test(afterText.charAt(right.length))).toBe(true);
  });

  it("keeps short context intact without ellipses", () => {
    const text = "Short quote here.";
    const quote = "quote";
    expect(findingContext(text, text.indexOf(quote), quote)).toEqual({
      before: "Short ",
      after: " here.",
    });
  });

  it("crosses nearby paragraphs when the quote sits at a paragraph start", () => {
    const text =
      "First paragraph ends with a long clause about the old cutoff.\n\nSecond paragraph starts here and cites the changing cutoff before the next sentence.";
    const quote = "the changing cutoff";
    const { before } = findingContext(text, text.indexOf(quote), quote);
    expect(before).toContain("old cutoff.");
    expect(before).toContain("\n\n");
    expect(before).not.toMatch(/^\s*…\s*$/);
  });

  it("bounds no-space languages without splitting surrogate pairs", () => {
    const han = "一二三四五六七八九十".repeat(12);
    const quote = "中间引用";
    const text = han + quote + han;
    const result = findingContext(text, han.length, quote);
    expect(result.before.startsWith("…")).toBe(true);
    expect(Array.from(result.before).length).toBe(56);
    expect(result.after.endsWith("…")).toBe(true);
    expect(Array.from(result.after).length).toBe(56);

    const emoji = "😀".repeat(40);
    const target = "🎯";
    const emojiText = emoji + " target " + emoji + target + emoji;
    const emojiResult = findingContext(
      emojiText,
      emojiText.indexOf(target),
      target,
    );
    expect(hasLoneSurrogate(emojiResult.before)).toBe(false);
    expect(hasLoneSurrogate(emojiResult.after)).toBe(false);
    expect(emojiResult.before).not.toBe("");
    expect(emojiResult.after).not.toBe("");
  });
});

it("renders the exact highlighted quote with readable surrounding context", () => {
  const quote = "Changing the cutoff changes which team gets the first share";
  const text =
    "The opening paragraph explains the shore timetable in detail before the change. Changing the cutoff changes which team gets the first share. A later review of the cutoff changes which team gets the first pick.";
  const piece: Piece = { ...chapter, text };
  const finding: Finding = {
    id: "cutoff",
    label: "Check this claim",
    quote,
    detail: "Verify the number.",
    offset: text.indexOf(quote),
  };
  const w = {
    piece,
    busy: false,
    propose: () => undefined,
  } as unknown as Workspace;
  renderWithProviders(
    <FindingCard
      w={w}
      finding={finding}
      index={0}
      total={1}
      step={() => undefined}
      evidence={false}
    />,
  );
  const box = document.querySelector(".pfQuote") as HTMLElement;
  expect(box.querySelector("mark")?.textContent).toBe(quote);
  const rendered = box.textContent;
  const beforeText = text.slice(0, finding.offset);
  const afterText = text.slice(finding.offset + quote.length);
  const left = rendered.slice(1, rendered.indexOf(quote));
  const right = rendered.slice(rendered.indexOf(quote) + quote.length, -1);
  expect(rendered.startsWith("…")).toBe(true);
  expect(rendered.endsWith("…")).toBe(true);
  expect(beforeText.endsWith(left)).toBe(true);
  expect(afterText.startsWith(right)).toBe(true);
  const leftStart = beforeText.length - left.length;
  expect(leftStart === 0 || /\s/.test(beforeText.charAt(leftStart - 1))).toBe(true);
  expect(/\s/.test(afterText.charAt(right.length))).toBe(true);
  expect(box.style.overflowWrap).toBe("anywhere");
});
