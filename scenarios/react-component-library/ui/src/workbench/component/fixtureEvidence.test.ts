import { describe, expect, it } from "vitest";

import { translateStub as t } from "../../test-utils";
import type { ComponentTestReport, ComponentTestResult } from "../../api/componentTests";
import {
  failingStories,
  flagLabel,
  persistedFixtureChecks,
  responsiveFailures,
  responsiveLine,
  readingLabel,
  rollupFixtureEvidence,
  rollupLine,
  aliasContradictions,
  aliasLine,
  squeezeFailures,
  squeezeLine,
  stressFailures,
  stressLine,
  UNCHECKED_ROLLUP,
} from "./fixtureEvidence";

/**
 * Stand-in for the backend rule that decides a reading's verdict (fail, then
 * warn, then not-measured, then pass, then n/a), so a fixture payload carries
 * one the way a stored report does. The UI under test never derives it.
 */
function backendVerdict(verdicts: Record<string, string>): string {
  const all = Object.values(verdicts);
  for (const candidate of ["fail", "warn", "unmeasured", "pass"]) {
    if (all.includes(candidate)) return candidate;
  }
  return all.length > 0 ? "na" : "unmeasured";
}

function checks(
  verdicts: Record<string, string>,
  verdict: string | null = backendVerdict(verdicts),
) {
  return {
    schema: "rcl-fixture-checks/v2",
    reading: "natural",
    subject: { width: 10, height: 10 },
    typography: null,
    checks: Object.entries(verdicts).map(([id, verdict]) => ({ id, verdict })),
    ...(verdict === null ? {} : { verdict }),
  };
}

function storyResult(
  subject: string,
  verdicts: Record<string, string> | null,
  overrides: Partial<ComponentTestResult> = {},
): ComponentTestResult {
  return {
    stage: "fixture_checks",
    assetLibraryId: "lib:Card",
    version: "1.3.1",
    subject,
    verdict: "passed",
    message: "",
    remediation: "",
    evidence: verdicts
      ? [
          {
            kind: "fixture-checks",
            json: JSON.stringify({ kind: "fixture-checks", fixtureChecks: checks(verdicts) }),
          },
        ]
      : [],
    ...overrides,
  };
}

function declaredResult(subject: string, verdict: string): ComponentTestResult {
  return { ...storyResult(subject, null, { verdict }), stage: "declared_behavior" };
}

function report(
  id: string,
  createdAt: string,
  results: ComponentTestResult[],
  overrides: Partial<ComponentTestReport> = {},
): ComponentTestReport {
  return {
    id,
    rootLibraryId: "lib:Card",
    rootVersion: "1.3.1",
    includeClosure: false,
    verdict: "passed",
    results,
    createdAt,
    ...overrides,
  };
}

const ALIAS = { prop: "tone", option: "primary", sameAs: "default" };

/** The same stored row, restated as another kind of reading of its story, the way the harness states it. */
function asReading(
  row: ReturnType<typeof storyResult>,
  reading: string,
  environment: Record<string, unknown> = {},
) {
  const evidence = row.evidence?.[0];
  if (!evidence) throw new Error("fixture has no evidence");
  const payload = JSON.parse(evidence.json) as { fixtureChecks: Record<string, unknown> };
  payload.fixtureChecks.reading = reading;
  payload.fixtureChecks.environment = {
    theme: "dark",
    dir: "ltr",
    motion: "normal",
    textScale: 1,
    ...environment,
  };
  return { ...row, evidence: [{ ...evidence, json: JSON.stringify(payload) }] };
}

describe("rollupFixtureEvidence", () => {
  it("rolls the newest report for the selected version up per declared story", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("old", "2026-11-20T10:00:00Z", [storyResult("default", { size: "fail" })]),
        report("new", "2026-11-26T10:00:00Z", [
          storyResult("default", { size: "pass", touch: "pass" }),
          storyResult("compact", { size: "pass", touch: "warn" }),
          storyResult("broken", { size: "pass", clip: "fail" }),
          storyResult("icon", { size: "pass", touch: "na", clip: "na" }),
        ]),
        report("other-version", "2026-11-27T10:00:00Z", [storyResult("x", { size: "fail" })], {
          rootVersion: "1.4.0",
        }),
      ],
      "1.3.1",
      ["default", "compact", "broken", "icon"],
    );
    expect(rollup.reportId).toBe("new");
    expect(rollup.total).toBe(4);
    expect(rollup.stories).toEqual({
      default: "pass",
      compact: "warn",
      broken: "fail",
      icon: "pass",
    });
    expect(rollup.counts).toMatchObject({ pass: 2, warn: 1, fail: 1, na: 0, unmeasured: 0 });
    expect(failingStories(rollup, ["fail", "warn"])).toEqual(["broken", "compact"]);
  });

  it("counts a fixture whose every check does not apply as n/a", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T10:00:00Z", [storyResult("empty", { touch: "na", clip: "na" })])],
      "1.3.1",
      ["empty"],
    );
    expect(rollup.stories.empty).toBe("na");
    expect(rollup.counts.na).toBe(1);
  });

  it("falls back to the runner's verdict when a result carries no readable payload", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          storyResult("failed", null, { verdict: "failed" }),
          storyResult("blocked", null, { verdict: "blocked" }),
          storyResult("garbled", null, {
            evidence: [{ kind: "fixture-checks", json: "{not json" }],
            verdict: "failed",
          }),
        ]),
      ],
      "1.3.1",
      ["failed", "blocked", "garbled"],
    );
    expect(rollup.stories).toEqual({ failed: "fail", blocked: "unmeasured", garbled: "fail" });
  });

  it("does not read stories that failed to render as a clean run", () => {
    const ids = ["rendered", "did-not-render", "no-chrome"];
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          storyResult("rendered", { size: "pass" }),
          declaredResult("rendered", "passed"),
          declaredResult("did-not-render", "failed"),
          declaredResult("no-chrome", "blocked"),
        ]),
      ],
      "1.3.1",
      ids,
    );
    expect(rollup.stories).toEqual({
      rendered: "pass",
      "did-not-render": "fail",
      "no-chrome": "unmeasured",
    });
    expect(rollup.total).toBe(3);
    expect(rollup.counts).toMatchObject({ pass: 1, fail: 1, unmeasured: 1 });
    expect(failingStories(rollup, ["fail", "unmeasured"])).toEqual(["did-not-render", "no-chrome"]);
  });

  it("names declared stories the last report has nothing about, outside the count", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T10:00:00Z", [storyResult("old", { size: "pass" })])],
      "1.3.1",
      ["old", "added-a", "added-b"],
    );
    expect(rollup.notInRun).toEqual(["added-a", "added-b"]);
    expect(rollup.total).toBe(1);
    expect(rollup.counts).toMatchObject({ pass: 1, unmeasured: 0 });
    // Each reads not-measured per fixture, so the bench marks it and the list names it.
    expect(rollup.stories).toEqual({
      old: "pass",
      "added-a": "unmeasured",
      "added-b": "unmeasured",
    });
    expect(failingStories(rollup, ["unmeasured"])).toEqual(["added-a", "added-b"]);
  });

  it("says the report is out of date only when the server said it is no longer current", () => {
    const line = (overrides: Partial<ComponentTestReport>) =>
      rollupLine(
        rollupFixtureEvidence(
          [report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" })], overrides)],
          "1.3.1",
          ["a"],
        ),
        t,
      );
    // A report the server could not explain gets the plain line; it never guesses a cause.
    expect(line({ current: false })).toContain("out of date, run the tests again");
    expect(line({ current: false })).not.toContain("source");
    expect(line({ current: false, staleReason: "REPORT_STALE_REASON_UNSPECIFIED" })).toContain(
      "out of date, run the tests again",
    );
    expect(line({ current: false, staleReason: "A_REASON_FROM_A_NEWER_SERVER" })).toContain(
      "out of date, run the tests again",
    );
    expect(line({ current: true })).not.toContain("out of date");
    // An older server does not send the field; that is unknown, never "out of date".
    expect(line({})).not.toContain("out of date");
  });

  it.each([
    ["REPORT_STALE_REASON_SOURCE_CHANGED", "the component changed since this run"],
    ["REPORT_STALE_REASON_MEASUREMENT_CHANGED", "the measuring rules changed since this run"],
    ["REPORT_STALE_REASON_POLICY_CHANGED", "the test policy changed since this run"],
    ["REPORT_STALE_REASON_EXECUTOR_UNAVAILABLE", "the test runner was unavailable for this run"],
  ])("names what moved when the server says %s", (staleReason, expected) => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" })], {
          current: false,
          staleReason,
        }),
      ],
      "1.3.1",
      ["a"],
    );
    // Currency leads; the counts are what the last run said, not the standing answer.
    expect(rollup.currency).toBe("stale");
    expect(rollupLine(rollup, t)).toMatch(
      new RegExp(`^out of date: ${expected}, run the tests again · last run 1/1 pass`),
    );
  });

  it("says the report could not be compared, rather than out of date or current, when the server could not tell", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" })], {
          current: false,
          staleReason: "REPORT_STALE_REASON_NOT_COMPARABLE",
        }),
      ],
      "1.3.1",
      ["a"],
    );
    expect(rollup.currency).toBe("unknown");
    expect(rollupLine(rollup, t)).toMatch(
      /^could not be compared to the current source, run the tests again · last run 1\/1 pass/,
    );
    expect(rollupLine(rollup, t)).not.toContain("out of date");
  });

  it("carries no reason on a report that is still current", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" })], {
          current: true,
          staleReason: "REPORT_STALE_REASON_SOURCE_CHANGED",
        }),
      ],
      "1.3.1",
      ["a"],
    );
    expect(rollup.currency).toBe("current");
    expect(rollup.staleReason).toBeUndefined();
  });

  describe("width readings", () => {
    const widthRow = (story: string, width: number, verdicts: Record<string, string>) =>
      asReading(storyResult(story, verdicts), "width", { width });
    const ids = ["a", "b"];

    it("takes the row without a width as the story reading and groups the rest separately", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            storyResult("a", { size: "pass", clip: "pass", contain: "pass" }),
            widthRow("a", 320, { clip: "pass", contain: "fail" }),
            storyResult("b", { size: "pass", clip: "pass", contain: "pass" }),
            widthRow("b", 320, { clip: "pass", contain: "pass" }),
            widthRow("b", 390, { clip: "na", contain: "na" }),
          ]),
        ],
        "1.3.1",
        ids,
      );
      // A failing width never changes the story's own verdict or the totals.
      expect(rollup.stories).toEqual({ a: "pass", b: "pass" });
      expect(rollup.total).toBe(2);
      expect(rollup.counts).toMatchObject({ pass: 2, fail: 0 });
      expect(
        Object.fromEntries(
          Object.entries(rollup.responsive).map(([story, byWidth]) => [
            story,
            Object.fromEntries(
              Object.entries(byWidth).map(([width, reading]) => [width, reading.verdict]),
            ),
          ]),
        ),
      ).toEqual({
        a: { 320: "fail" },
        b: { 320: "pass", 390: "na" },
      });
      expect(rollup.responsive.a?.[320]?.checks.map((check) => check.id)).toEqual([
        "clip",
        "contain",
      ]);
      expect(responsiveLine(rollup, t)).toBe("At 320 px: 1/2 pass · At 390 px: n/a");
      expect(responsiveFailures(rollup)).toEqual([{ storyId: "a", widths: [320] }]);
    });

    it("says nothing responsive when the report took no width readings", () => {
      const rollup = rollupFixtureEvidence(
        [report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" })])],
        "1.3.1",
        ["a"],
      );
      expect(rollup.responsive).toEqual({});
      expect(responsiveLine(rollup, t)).toBe("");
    });

    it("does not promote a width row to the story reading when the natural row is missing", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            storyResult("a", { size: "pass" }),
            widthRow("b", 320, { clip: "pass", contain: "pass" }),
            declaredResult("b", "failed"),
          ]),
        ],
        "1.3.1",
        ids,
      );
      expect(rollup.stories.b).toBe("fail");
    });
  });

  describe("the verdict the backend carried", () => {
    const withVerdict = (verdicts: Record<string, string>, verdict: string | null) =>
      storyResult("a", verdicts, {
        evidence: [
          {
            kind: "fixture-checks",
            json: JSON.stringify({ fixtureChecks: checks(verdicts, verdict) }),
          },
        ],
      });
    const rollupOf = (row: ComponentTestResult) =>
      rollupFixtureEvidence([report("r", "2026-11-26T10:00:00Z", [row])], "1.3.1", ["a"]);

    it("reads a fixture with a pass and a missing measurement as not measured, never as a pass", () => {
      const rollup = rollupOf(withVerdict({ size: "pass", contrast: "unmeasured" }, null));
      expect(rollup.stories.a).toBe("unmeasured");
      const carried = rollupOf(withVerdict({ size: "pass", contrast: "unmeasured" }, "unmeasured"));
      expect(carried.stories.a).toBe("unmeasured");
      expect(carried.counts).toMatchObject({ pass: 0, unmeasured: 1 });
      expect(rollupLine(carried, t)).not.toContain("1/1 pass");
    });

    it("displays the carried verdict even when the checks beside it would say otherwise", () => {
      expect(rollupOf(withVerdict({ size: "pass", clip: "pass" }, "warn")).stories.a).toBe("warn");
      expect(rollupOf(withVerdict({ size: "pass", clip: "fail" }, "pass")).stories.a).toBe("pass");
    });

    it("reads a report from before the verdict was carried as not measured", () => {
      expect(rollupOf(withVerdict({ size: "pass", clip: "pass" }, null)).stories.a).toBe(
        "unmeasured",
      );
    });

    it("takes a width reading's verdict from its payload too, so a missing width check is not a pass", () => {
      const row = asReading(
        withVerdict({ clip: "pass", contain: "unmeasured" }, "unmeasured"),
        "width",
        {
          width: 320,
        },
      );
      const rollupWithWidth = rollupFixtureEvidence(
        [report("r", "2026-11-26T10:00:00Z", [storyResult("a", { size: "pass" }), row])],
        "1.3.1",
        ["a"],
      );
      expect(rollupWithWidth.responsive.a?.[320]?.verdict).toBe("unmeasured");
    });
  });

  describe("stress readings", () => {
    const stressRow = (story: string, verdicts: Record<string, string>) =>
      asReading(storyResult(story, verdicts), "stress");
    const natural = { size: "pass", clip: "pass", contain: "pass" };

    it("never takes a stress row for the story reading, wherever it sits in the report", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            stressRow("a", { clip: "fail", contain: "pass" }),
            storyResult("a", natural),
            storyResult("b", natural),
            stressRow("b", { clip: "pass", contain: "pass" }),
          ]),
        ],
        "1.3.1",
        ["a", "b"],
      );
      expect(rollup.stories).toEqual({ a: "pass", b: "pass" });
      expect(rollup.counts).toMatchObject({ pass: 2, fail: 0 });
      expect(rollup.responsive).toEqual({});
    });

    it("keeps clip and contain of the stress row apart and counts them separately", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            storyResult("a", natural),
            stressRow("a", { clip: "fail", contain: "pass", contrast: "pass" }),
            storyResult("b", natural),
            stressRow("b", { clip: "pass", contain: "pass" }),
            storyResult("c", natural),
            stressRow("c", { clip: "na", contain: "na" }),
          ]),
        ],
        "1.3.1",
        ["a", "b", "c"],
      );
      expect(
        Object.fromEntries(Object.entries(rollup.stress).map(([id, r]) => [id, r.verdict])),
      ).toEqual({
        a: "fail",
        b: "pass",
        c: "na",
      });
      expect(rollup.stress.a?.checks.map((check) => check.id)).toEqual(["clip", "contain"]);
      expect(stressLine(rollup, t)).toBe("Long unbroken text: 1/2 pass");
      expect(stressFailures(rollup)).toEqual(["a"]);
    });

    it("says nothing when the report took no stress readings", () => {
      const rollup = rollupFixtureEvidence(
        [report("r", "2026-11-26T10:00:00Z", [storyResult("a", natural)])],
        "1.3.1",
        ["a"],
      );
      expect(rollup.stress).toEqual({});
      expect(stressLine(rollup, t)).toBe("");
    });
  });

  describe("squeezed readings", () => {
    const squeezeRow = (story: string, verdicts: Record<string, string>) =>
      asReading(storyResult(story, verdicts), "squeeze");
    const natural = { size: "pass", clip: "pass", contain: "pass", words: "pass" };

    it("never takes a squeezed row for the story reading, wherever it sits in the report", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            squeezeRow("a", { words: "fail" }),
            storyResult("a", natural),
            storyResult("b", natural),
            squeezeRow("b", { words: "pass" }),
          ]),
        ],
        "1.3.1",
        ["a", "b"],
      );
      expect(rollup.stories).toEqual({ a: "pass", b: "pass" });
      expect(rollup.counts).toMatchObject({ pass: 2, fail: 0 });
      expect(rollup.responsive).toEqual({});
      expect(rollup.stress).toEqual({});
    });

    it("keeps only the words check of the squeezed row and counts it apart from the others", () => {
      const rollup = rollupFixtureEvidence(
        [
          report("r", "2026-11-26T10:00:00Z", [
            storyResult("a", natural),
            squeezeRow("a", { words: "fail", clip: "pass" }),
            storyResult("b", natural),
            squeezeRow("b", { words: "pass" }),
            storyResult("c", natural),
            squeezeRow("c", { words: "na" }),
          ]),
        ],
        "1.3.1",
        ["a", "b", "c"],
      );
      expect(
        Object.fromEntries(Object.entries(rollup.squeeze).map(([id, r]) => [id, r.verdict])),
      ).toEqual({ a: "fail", b: "pass", c: "na" });
      expect(rollup.squeeze.a?.checks.map((check) => check.id)).toEqual(["words"]);
      expect(squeezeLine(rollup, t)).toBe("In a row that gives it half its width: 1/2 pass");
      expect(squeezeFailures(rollup)).toEqual(["a"]);
    });

    it("says nothing when the report took no squeezed readings", () => {
      const rollup = rollupFixtureEvidence(
        [report("r", "2026-11-26T10:00:00Z", [storyResult("a", natural)])],
        "1.3.1",
        ["a"],
      );
      expect(rollup.squeeze).toEqual({});
      expect(squeezeLine(rollup, t)).toBe("");
    });
  });

  it("labels a fixture the last run never saw differently from a measured not-measured one", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          storyResult("old", { size: "unmeasured" }),
          declaredResult("blocked", "blocked"),
        ]),
      ],
      "1.3.1",
      ["old", "blocked", "added"],
    );
    expect(flagLabel(rollup, "added", t)).toBe("Not in last run");
    expect(flagLabel(rollup, "old", t)).not.toBe("Not in last run");
    expect(flagLabel(rollup, "blocked", t)).not.toBe("Not in last run");
  });

  it("never counts one story twice when it has a failed declared row and a failed fixture row", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          storyResult("both", { size: "fail" }),
          declaredResult("both", "failed"),
          storyResult("fine", { size: "pass" }),
        ]),
      ],
      "1.3.1",
      ["both", "fine"],
    );
    expect(rollup.counts).toMatchObject({ pass: 1, fail: 1 });
    expect(rollup.counts.fail + rollup.counts.pass).toBe(rollup.total);
    expect(rollup.total).toBe(2);
  });

  it("reads a report that covers none of the declared stories as not checked", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T10:00:00Z", [storyResult("renamed-away", { size: "pass" })])],
      "1.3.1",
      ["new-name"],
    );
    expect(rollup).toBe(UNCHECKED_ROLLUP);
  });

  it("drops rows for stories the version no longer declares", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          storyResult("kept", { size: "pass" }),
          storyResult("renamed-away", { size: "fail" }),
        ]),
      ],
      "1.3.1",
      ["kept"],
    );
    expect(rollup.stories).toEqual({ kept: "pass" });
    expect(rollup.total).toBe(1);
  });

  it("reads a report without the stage as not checked yet, not as zero failures", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T10:00:00Z", [declaredResult("default", "passed")])],
      "1.3.1",
      ["default"],
    );
    expect(rollup).toBe(UNCHECKED_ROLLUP);
    expect(rollup.checked).toBe(false);
    expect(rollupFixtureEvidence([], "1.3.1", ["default"])).toBe(UNCHECKED_ROLLUP);
  });

  it("does not let a newer report without the stage fall back to an older one", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("old", "2026-11-20T10:00:00Z", [storyResult("default", { size: "pass" })]),
        report("new", "2026-11-26T10:00:00Z", []),
      ],
      "1.3.1",
      ["default"],
    );
    expect(rollup.checked).toBe(false);
  });

  it("counts only the root asset when a closure report also tested its dependencies", () => {
    const rollup = rollupFixtureEvidence(
      [
        report(
          "closure",
          "2026-11-26T10:00:00Z",
          [
            storyResult("default", { size: "pass" }),
            storyResult("default", { size: "fail" }, { assetLibraryId: "lib:Icon" }),
          ],
          { includeClosure: true },
        ),
      ],
      "1.3.1",
      ["default"],
    );
    expect(rollup.total).toBe(1);
    expect(rollup.stories).toEqual({ default: "pass" });
  });
});

describe("persistedFixtureChecks", () => {
  it("ignores evidence of other kinds", () => {
    const result = storyResult("default", null, {
      evidence: [
        { kind: "console", json: JSON.stringify({ fixtureChecks: checks({ size: "pass" }) }) },
      ],
    });
    expect(persistedFixtureChecks(result)).toBeNull();
  });

  it("reads the same parsed shape the live path produces", () => {
    expect(persistedFixtureChecks(storyResult("default", { size: "pass" }))?.checks).toEqual([
      { id: "size", verdict: "pass", reason: "", value: {} },
    ]);
  });
});

describe("readingLabel", () => {
  const base = () => storyResult("a", { clip: "pass" });

  it("names the width, stress, squeeze and alias readings, and nothing for the natural one", () => {
    expect(readingLabel(asReading(base(), "width", { width: 390 }))).toBe("390px");
    expect(readingLabel(asReading(base(), "stress"))).toBe("stress");
    expect(readingLabel(asReading(base(), "squeeze"))).toBe("squeeze");
    expect(readingLabel(asReading(base(), "alias", { alias: ALIAS }))).toBe("alias");
    expect(readingLabel(asReading(base(), "natural"))).toBeNull();
  });

  it("names nothing for a row that cannot be read, or says a kind it does not know", () => {
    expect(readingLabel(storyResult("a", null))).toBeNull();
    expect(readingLabel(declaredResult("a", "passed"))).toBeNull();
    expect(readingLabel(asReading(base(), "wide"))).toBeNull();
    // A width reading with no width, or an alias reading with no alias, describes nothing.
    expect(readingLabel(asReading(base(), "width"))).toBeNull();
    expect(readingLabel(asReading(base(), "alias"))).toBeNull();
  });
});

describe("unknown reading kinds", () => {
  const natural = { size: "pass", clip: "pass", contain: "pass" };

  it("never read as the story's natural reading, and read not-measured", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          asReading(storyResult("a", natural), "sideways"),
          storyResult("b", natural),
        ]),
      ],
      "1.3.1",
      ["a", "b"],
    );
    expect(rollup.stories).toEqual({ a: "unmeasured", b: "pass" });
  });

  it("do not hide a real natural row, wherever they sit", () => {
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          asReading(storyResult("a", { clip: "fail" }), "sideways"),
          storyResult("a", natural),
        ]),
      ],
      "1.3.1",
      ["a"],
    );
    expect(rollup.stories).toEqual({ a: "pass" });
  });

  it("read a stored report from before readings were stated as not-measured", () => {
    const row = storyResult("a", natural);
    const evidence = row.evidence?.[0];
    if (!evidence) throw new Error("fixture has no evidence");
    const payload = JSON.parse(evidence.json) as { fixtureChecks: Record<string, unknown> };
    payload.fixtureChecks.schema = "rcl-fixture-checks/v1";
    delete payload.fixtureChecks.reading;
    const rollup = rollupFixtureEvidence(
      [
        report("r", "2026-11-26T10:00:00Z", [
          { ...row, evidence: [{ ...evidence, json: JSON.stringify(payload) }] },
        ]),
      ],
      "1.3.1",
      ["a"],
    );
    expect(rollup.stories).toEqual({ a: "unmeasured" });
  });
});

describe("alias readings", () => {
  const natural = { size: "pass", clip: "pass", contain: "pass" };
  const aliasRow = (verdict: string, reason: string, claimed = ALIAS) => {
    const row = asReading(storyResult("anatomy", { alias: verdict }), "alias", { alias: claimed });
    const [evidence] = row.evidence;
    if (!evidence) throw new Error("fixture has no evidence");
    const payload = JSON.parse(evidence.json) as {
      fixtureChecks: { checks: Array<Record<string, unknown>>; verdict?: string };
    };
    payload.fixtureChecks.checks = [{ id: "alias", verdict, reason }];
    payload.fixtureChecks.verdict = verdict;
    return { ...row, evidence: [{ ...evidence, json: JSON.stringify(payload) }] };
  };
  const rollup = rollupFixtureEvidence(
    [
      report("r", "2026-11-26T10:00:00Z", [
        aliasRow("fail", "draws-differently"),
        storyResult("anatomy", natural),
        aliasRow("pass", "", { prop: "tone", option: "quiet", sameAs: "default" }),
        aliasRow("unmeasured", "unstable-render", {
          prop: "size",
          option: "md",
          sameAs: "default",
        }),
      ]),
    ],
    "1.3.1",
    ["anatomy"],
  );

  it("are kept apart from the story's reading, whichever row comes first", () => {
    expect(rollup.stories).toEqual({ anatomy: "pass" });
    expect(rollup.counts).toMatchObject({ pass: 1, fail: 0 });
    expect(rollup.responsive).toEqual({});
    expect(rollup.stress).toEqual({});
    expect(rollup.squeeze).toEqual({});
  });

  it("keep one reading per claimed alias, with the verdict and reason the backend stated", () => {
    expect(rollup.alias.anatomy).toEqual([
      { ...ALIAS, verdict: "fail", reason: "draws-differently" },
      { prop: "tone", option: "quiet", sameAs: "default", verdict: "pass", reason: "" },
      {
        prop: "size",
        option: "md",
        sameAs: "default",
        verdict: "unmeasured",
        reason: "unstable-render",
      },
    ]);
  });

  it("tally held, contradicted and untried, and name the story with a contradiction", () => {
    expect(aliasLine(rollup, t)).toBe(
      "Claimed-same options: 1 held · 1 contradicted · 1 could not be tried",
    );
    expect(aliasContradictions(rollup)).toEqual(["anatomy"]);
  });

  it("say nothing when the report tried no alias", () => {
    const none = rollupFixtureEvidence(
      [report("r", "2026-11-26T10:00:00Z", [storyResult("a", natural)])],
      "1.3.1",
      ["a"],
    );
    expect(aliasLine(none, t)).toBe("");
    expect(aliasContradictions(none)).toEqual([]);
  });
});

describe("rollupLine", () => {
  it("reads like the target design and leaves zero counts out", () => {
    const results = [
      ...Array.from({ length: 14 }, (_, index) => storyResult(`ok-${index}`, { size: "pass" })),
      storyResult("bad", { clip: "fail" }),
      storyResult("icon-a", { touch: "na" }),
      storyResult("icon-b", { touch: "na" }),
    ];
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T12:00:00Z", results)],
      "1.3.1",
      results.map((result) => result.subject),
    );
    const line = rollupLine(rollup, t);
    expect(line).toMatch(/^14\/15 pass · 1 fail · 2 n\/a · tested /);
    expect(line).not.toContain("warn");
  });

  it("adds a quiet suffix for fixtures added since the last run", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T12:00:00Z", [storyResult("old", { size: "pass" })])],
      "1.3.1",
      ["old", "new-a", "new-b"],
    );
    expect(rollupLine(rollup, t)).toMatch(/^1\/1 pass · 2 fixtures not in last run · tested /);
  });

  it("does not print a pass fraction when no check applies to any fixture", () => {
    const rollup = rollupFixtureEvidence(
      [report("r", "2026-11-26T12:00:00Z", [storyResult("only", { touch: "na" })])],
      "1.3.1",
      ["only"],
    );
    expect(rollupLine(rollup, t)).toMatch(/^1 n\/a · tested /);
  });

  it("says plainly that nothing has been checked", () => {
    expect(rollupLine(UNCHECKED_ROLLUP, t)).toBe("Not checked yet.");
  });
});
