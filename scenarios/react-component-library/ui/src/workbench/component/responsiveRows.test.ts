import { describe, expect, it } from "vitest";

import { translateStub as t } from "../../test-utils";
import type { FixtureRollup } from "./fixtureEvidence";
import { UNCHECKED_ROLLUP } from "./fixtureEvidence";
import { aliasRows, responsiveRows, squeezeRows, stressRows } from "./responsiveRows";

const check = (id: string, verdict: string, reason = "", value = {}) =>
  ({ id, verdict, reason, value }) as never;

const rollup: FixtureRollup = {
  ...UNCHECKED_ROLLUP,
  checked: true,
  responsive: {
    card: {
      320: {
        verdict: "fail",
        checks: [
          check("clip", "fail", "", { clipped: 2, sample: "Quarterly revenue" }),
          check("contain", "pass"),
        ],
      },
      390: {
        verdict: "na",
        checks: [check("clip", "na", "narrower-than-width"), check("contain", "na")],
      },
    },
    slow: {
      320: { verdict: "unmeasured", checks: [check("clip", "unmeasured", "width-probe-timeout")] },
    },
  },
};

describe("responsiveRows", () => {
  it("names the width and the failed check, with the harness's own measurement", () => {
    const rows = responsiveRows(rollup, "card", t);
    expect(rows.map((row) => `${row.label}|${row.verdict}`)).toEqual([
      "At 320 px · Text is not clipped|fail",
      "At 320 px · Stays inside its box|pass",
    ]);
    expect(rows[0]?.detail).toContain("Quarterly revenue");
  });

  it("keeps them out of the live fit group and its score", () => {
    for (const row of responsiveRows(rollup, "card", t)) {
      expect(row).toMatchObject({ group: "responsive", scored: false });
    }
  });

  it("leaves out a width the fixture is narrower than", () => {
    expect(responsiveRows(rollup, "card", t).some((row) => row.label.includes("390"))).toBe(false);
  });

  it("says a width the frame never answered was not measured", () => {
    const [row] = responsiveRows(rollup, "slow", t);
    expect(row).toMatchObject({ verdict: "unmeasured" });
    expect(row?.detail).toBe("The frame did not answer in time at this width.");
  });

  it("has nothing for a fixture with no width readings", () => {
    expect(responsiveRows(rollup, "other", t)).toEqual([]);
  });
});

describe("stressRows", () => {
  const stressed: FixtureRollup = {
    ...UNCHECKED_ROLLUP,
    checked: true,
    stress: {
      card: {
        verdict: "fail",
        checks: [
          check("clip", "fail", "", { clipped: 1, sample: "Averyveryl…" }),
          check("contain", "na"),
        ],
      },
    },
  };

  it("names the reading, in its own group and out of the score", () => {
    const rows = stressRows(stressed, "card", t);
    expect(rows.map((row) => `${row.label}|${row.verdict}`)).toEqual([
      "Long unbroken text · Text is not clipped|fail",
    ]);
    expect(rows[0]).toMatchObject({ group: "stress", scored: false });
    expect(rows[0]?.detail).toContain("Averyveryl…");
  });

  it("has nothing for a fixture without a stress reading", () => {
    expect(stressRows(stressed, "other", t)).toEqual([]);
  });
});

describe("squeezeRows", () => {
  const squeezed: FixtureRollup = {
    ...UNCHECKED_ROLLUP,
    checked: true,
    squeeze: {
      card: {
        verdict: "fail",
        checks: [check("words", "fail", "split-word", { words: 9, split: 1, sample: "revenue" })],
      },
      icon: { verdict: "na", checks: [check("words", "na", "no-text")] },
    },
  };

  it("names the reading, in its own group and out of the score", () => {
    const rows = squeezeRows(squeezed, "card", t);
    expect(rows.map((row) => `${row.label}|${row.verdict}`)).toEqual([
      "In a half-width row · Words stay whole|fail",
    ]);
    expect(rows[0]).toMatchObject({ group: "squeeze", scored: false });
    expect(rows[0]?.detail).toContain("revenue");
  });

  it("leaves out a fixture with no text and a fixture without a squeezed reading", () => {
    expect(squeezeRows(squeezed, "icon", t)).toEqual([]);
    expect(squeezeRows(squeezed, "other", t)).toEqual([]);
  });
});

describe("aliasRows", () => {
  const claim = { prop: "tone", option: "primary", sameAs: "default" };
  const tried: FixtureRollup = {
    ...UNCHECKED_ROLLUP,
    checked: true,
    alias: {
      anatomy: [
        { ...claim, verdict: "pass", reason: "" },
        { ...claim, option: "quiet", verdict: "fail", reason: "draws-differently" },
        { ...claim, option: "loud", verdict: "unmeasured", reason: "render-failed" },
        { ...claim, option: "soft", verdict: "unmeasured", reason: "unstable-render" },
        { ...claim, option: "odd", verdict: "unmeasured", reason: "" },
        { ...claim, option: "nada", verdict: "na", reason: "" },
      ],
    },
  };

  it("says for each claim whether it held, was contradicted, or could not be tried, and why", () => {
    const rows = aliasRows(tried, "anatomy", t);
    expect(rows.map((row) => `${row.label}|${row.verdict}|${row.detail}`)).toEqual([
      "tone primary, claimed same as default|pass|Held: it draws the same as default.",
      "tone quiet, claimed same as default|fail|Contradicted: it draws differently from default.",
      "tone loud, claimed same as default|unmeasured|Couldn't try: the fixture failed to render with this option.",
      "tone soft, claimed same as default|unmeasured|Couldn't try: the drawing kept changing, so two draws could not be compared.",
      "tone odd, claimed same as default|unmeasured|Couldn't try.",
    ]);
    expect(rows.every((row) => row.group === "alias" && !row.scored)).toBe(true);
  });

  it("has nothing for a fixture with no claimed alias", () => {
    expect(aliasRows(tried, "other", t)).toEqual([]);
  });
});
