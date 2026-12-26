import { afterEach, describe, expect, it } from "vitest";
import { i18n } from "./index";
import { strings } from "../consts/strings";
import {
  formatDate,
  formatNumber,
  formatRelativeTime,
} from "./format";

describe("locale-aware Intl formatters", () => {
  it("uses English fallback for an unavailable locale", async () => {
    await i18n.changeLanguage("zz");
    expect(i18n.t(strings.errorBoundary.retry)).toBe("Try again");
  });

  it("interpolates values into real English copy", async () => {
    await i18n.changeLanguage("en");
    // A literal expectation intentionally pins this small editorial contract.
    expect(i18n.t(strings.pages.sharing.expiryValue, { time: "Friday" })).toBe("Expires Friday");
  });

  it("returns a missing key rather than silently rendering an empty label", async () => {
    const withoutCatalog = i18n.createInstance();
    await withoutCatalog.init({ ...i18n.options, lng: "zz", fallbackLng: false, resources: { zz: { translation: {} } } });
    expect(withoutCatalog.exists(strings.errorBoundary.retry)).toBe(false);
    expect(withoutCatalog.t(strings.errorBoundary.retry)).toBe(strings.errorBoundary.retry);
  });

  afterEach(async () => {
    // The setup file resets to cimode before each test; nothing to do here,
    // but be defensive about leaking locale state into following suites.
    await i18n.changeLanguage("cimode");
  });

  describe("formatNumber", () => {
    it("uses Intl defaults when called from cimode (pseudo-locale)", () => {
      // cimode is not a valid BCP-47 tag; the helper falls back to the
      // runtime default, so the result must at least contain the digits.
      expect(formatNumber(12345.6)).toMatch(/12.?345/);
    });

    it("respects an explicit locale override", () => {
      // German uses '.' as thousands separator and ',' as decimal.
      expect(formatNumber(12345.6, undefined, "de-DE")).toBe("12.345,6");
      // English uses the inverse.
      expect(formatNumber(12345.6, undefined, "en-US")).toBe("12,345.6");
    });

    it("switches output when i18n.language changes", async () => {
      // Using a locale pair whose Intl output actually diverges (en-US uses
      // ',' as thousands separator + '.' as decimal; de-DE inverts both) so
      // the assertion proves `i18n.language` drives the formatter — not just
      // that the call doesn't throw. en + ja would both produce "1,234.5"
      // and silently pass even if the language-switch path were broken.
      await i18n.changeLanguage("en-US");
      expect(formatNumber(1234.5)).toBe("1,234.5");
      await i18n.changeLanguage("de-DE");
      expect(formatNumber(1234.5)).toBe("1.234,5");
    });

    it("forwards Intl.NumberFormatOptions to the constructor", () => {
      expect(
        formatNumber(0.42, { style: "percent", maximumFractionDigits: 0 }, "en-US"),
      ).toBe("42%");
    });
  });

  describe("formatDate", () => {
    it("produces locale-shaped output for en vs de", () => {
      const date = new Date(Date.UTC(2026, 4, 1, 12, 0, 0));
      const en = formatDate(date, { dateStyle: "medium" }, "en-US");
      const de = formatDate(date, { dateStyle: "medium" }, "de-DE");
      // We don't assert exact strings (CLDR varies between Node versions);
      // we assert they're *different* shapes — that's the locale signal.
      expect(en).not.toBe(de);
      expect(en).toMatch(/2026/);
      expect(de).toMatch(/2026/);
    });
  });

  describe("formatRelativeTime", () => {
    it("formats negative offsets as past in en-US", () => {
      expect(formatRelativeTime(-3, "day", undefined, "en-US")).toBe("3 days ago");
    });

    it("formats positive offsets as future in en-US", () => {
      expect(formatRelativeTime(2, "hour", undefined, "en-US")).toBe("in 2 hours");
    });
  });

});
