import { expect, it } from "vitest";
import { formatDate, formatListTime, formatShortDuration } from "./localeFormat";

it.each(["en", "ja", "ar"])("keeps archived dates distinct in %s", locale => {
  const now = new Date(2026, 11, 14, 12).getTime();
  const old = new Date(2025, 10, 23).toISOString();
  const recent = new Date(2026, 10, 23);
  expect(formatListTime(old, locale, now)).toBe(formatDate(old, locale));
  expect(formatListTime(recent.toISOString(), locale, now)).toBe(
    recent.toLocaleDateString(locale, { month: "short", day: "numeric" }));
  expect(formatListTime(new Date(now - 60000).toISOString(), locale, now)).toBe(formatShortDuration(60000, locale));
  expect(formatListTime("invalid", locale, now)).toBe("");
});

it("keeps date-only provenance on its stated calendar day", () => {
  expect(formatDate("2026-12-14", "en-US")).toMatch(/Dec 14, 2026/);
});
