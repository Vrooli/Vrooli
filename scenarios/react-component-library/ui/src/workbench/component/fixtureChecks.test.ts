import { describe, expect, it } from "vitest";

import { translateStub as t } from "../../test-utils";
import { buildFitRows, parseFixtureChecks, smallTargetsOf } from "./fixtureChecks";
import { DEFAULT_ENVIRONMENT, type PreviewEnvironment } from "./previewEnvironment";

const payload = {
  schema: "rcl-fixture-checks/v2",
  reading: "natural",
  subject: { width: 360, height: 283 },
  typography: { fontFamily: "Inter, sans-serif", fontSize: "15px", label: "Adoption health" },
  checks: [
    { id: "render", verdict: "pass", reason: "rendered" },
    { id: "size", verdict: "pass", value: { width: 360, height: 283 } },
    { id: "touch", verdict: "warn", value: { small: 1, total: 3, min: 40, threshold: 44 } },
    { id: "contrast", verdict: "pass", value: { ratio: 16.43, label: "Adoption health" } },
    { id: "clip", verdict: "fail", value: { clipped: 2, sample: "Adoption h" } },
    { id: "contain", verdict: "pass", value: { overflowX: 0 } },
  ],
};

function rowsById(reading: ReturnType<typeof parseFixtureChecks>) {
  return Object.fromEntries(buildFitRows(reading, t).map((row) => [row.id, row]));
}

describe("parseFixtureChecks", () => {
  it("reads the rcl-fixture-checks/v2 payload", () => {
    const parsed = parseFixtureChecks(payload);
    expect(parsed?.subject).toEqual({ width: 360, height: 283 });
    expect(parsed?.typography).toEqual({
      fontFamily: "Inter, sans-serif",
      fontSize: "15px",
    });
    expect(parsed?.checks.map((check) => `${check.id}:${check.verdict}`)).toEqual([
      "render:pass",
      "size:pass",
      "touch:warn",
      "contrast:pass",
      "clip:fail",
      "contain:pass",
    ]);
  });

  it("treats an unknown schema or shape as unmeasured, never a pass", () => {
    expect(parseFixtureChecks(null)).toBeNull();
    expect(parseFixtureChecks("pass")).toBeNull();
    expect(parseFixtureChecks({ ...payload, schema: "rcl-fixture-checks/v1" })).toBeNull();
    expect(parseFixtureChecks({ ...payload, checks: "all good" })).toBeNull();
  });

  const env = { theme: "dark", dir: "ltr", motion: "normal", textScale: 1 };

  it.each(["natural", "stress", "squeeze"])(
    "reads what the harness says a %s reading is",
    (reading) => {
      expect(parseFixtureChecks({ ...payload, reading })?.reading).toBe(reading);
    },
  );

  it("reads a width reading's width and an alias reading's claim from the environment", () => {
    expect(
      parseFixtureChecks({ ...payload, reading: "width", environment: { ...env, width: 320 } })
        ?.environment?.width,
    ).toBe(320);
    const alias = { prop: "tone", option: "primary", sameAs: "default" };
    const parsed = parseFixtureChecks({
      ...payload,
      reading: "alias",
      environment: { ...env, alias },
    });
    expect(parsed?.reading).toBe("alias");
    expect(parsed?.environment?.alias).toEqual(alias);
  });

  it("will not read a payload whose kind is missing, unknown, or names what it lacks", () => {
    const { reading: _omitted, ...unstated } = payload;
    expect(parseFixtureChecks(unstated)).toBeNull();
    expect(parseFixtureChecks({ ...payload, reading: "wide" })).toBeNull();
    // The environment never states a kind: these booleans of the old schema mean nothing now.
    expect(parseFixtureChecks({ ...unstated, environment: { ...env, stress: true } })).toBeNull();
    expect(parseFixtureChecks({ ...payload, reading: "width", environment: env })).toBeNull();
    expect(parseFixtureChecks({ ...payload, reading: "alias", environment: env })).toBeNull();
  });

  it("reads an unknown verdict as unmeasured, keeps unknown ids, and drops repeated checks", () => {
    const parsed = parseFixtureChecks({
      ...payload,
      checks: [
        { id: "size", verdict: "great" },
        { id: "size", verdict: "fail" },
        { id: "vibes", verdict: "pass" },
      ],
    });
    expect(parsed?.checks).toEqual([
      { id: "size", verdict: "unmeasured", reason: "", value: {} },
      { id: "vibes", verdict: "pass", reason: "", value: {} },
    ]);
  });

  it("drops half a type sample and an unreadable subject box", () => {
    const parsed = parseFixtureChecks({
      ...payload,
      subject: { width: "wide" },
      typography: { fontFamily: "Inter" },
    });
    expect(parsed?.subject).toBeNull();
    expect(parsed?.typography).toBeNull();
  });
});

describe("checks the harness adds", () => {
  const withChecks = (extra: Array<Record<string, unknown>>) =>
    rowsById(parseFixtureChecks({ ...payload, checks: [...payload.checks, ...extra] }));

  it("shows the context check after the core checks, with its measured detail", () => {
    const rows = withChecks([
      {
        id: "context",
        verdict: "fail",
        reason: "outside-subject",
        value: { text: 2, boxes: 1, sample: ["Dashboard", "Settings"] },
      },
    ]);
    expect(Object.keys(rows).indexOf("context")).toBeGreaterThan(Object.keys(rows).indexOf("contain"));
    expect(Object.keys(rows).indexOf("context")).toBeLessThan(Object.keys(rows).indexOf("type"));
    expect(rows.context).toMatchObject({ verdict: "fail", group: "fit" });
    expect(rows.context!.detail).toBe(
      "2 text and 1 boxes sit outside the component: “Dashboard · Settings”",
    );
  });

  it("shows the words check between contain and context, with the words it counted", () => {
    const rows = withChecks([
      {
        id: "words",
        verdict: "fail",
        reason: "split-word",
        value: { words: 12, split: 2, overlong: 0, sample: "Quarterly, revenue" },
      },
      { id: "context", verdict: "pass" },
    ]);
    const order = Object.keys(rows);
    expect(order.indexOf("words")).toBeGreaterThan(order.indexOf("contain"));
    expect(order.indexOf("words")).toBeLessThan(order.indexOf("context"));
    expect(order.indexOf("context")).toBeGreaterThan(order.indexOf("words"));
    expect(order.indexOf("context")).toBeLessThan(order.indexOf("type"));
    expect(rows.words).toMatchObject({ verdict: "fail", group: "fit", label: "Words stay whole" });
    expect(rows.words!.detail).toBe("2 word(s) split across lines: “Quarterly, revenue”");
  });

  it("reads a words check on text-free content as not applicable, not as a pass", () => {
    const rows = withChecks([{ id: "words", verdict: "na", reason: "no-text" }]);
    expect(rows.words!.verdict).toBe("na");
    expect(rows.words!.detail).toBe("No readable text.");
  });

  it("does not invent a words check for a payload that never reported one", () => {
    expect(withChecks([])).not.toHaveProperty("words");
  });

  it("says a fixture that paints nothing of the component's own fails, and how to fix it", () => {
    const rows = withChecks([
      { id: "context", verdict: "fail", reason: "no-owned-root", value: { painted: 4 } },
    ]);
    expect(rows.context).toMatchObject({ verdict: "fail", group: "fit" });
    expect(rows.context!.detail).toBe(
      "The fixture paints content, but none of it is this component's own. Declare that it renders nothing and paint nothing, or render the component itself.",
    );
  });

  it("says nothing was checked when the fixture painted nothing", () => {
    const rows = withChecks([{ id: "context", verdict: "na", reason: "nothing-rendered" }]);
    expect(rows.context!.detail).toBe("The fixture painted nothing, so there is nothing to check.");
    expect(rows.context!.detail).not.toContain("by design");
  });

  it("reads a context reason this build does not know as not reported, never as a pass", () => {
    const rows = withChecks([{ id: "context", verdict: "unmeasured", reason: "something-new" }]);
    expect(rows.context!.detail).toBe("The preview harness did not report this check.");
  });

  it("never invents the context check for a payload from an older harness", () => {
    expect(rowsById(parseFixtureChecks(payload)).context).toBeUndefined();
  });

  it("shows a check this build has no copy for, instead of dropping it", () => {
    const rows = withChecks([{ id: "focus-ring", verdict: "warn" }]);
    expect(rows["focus-ring"]).toMatchObject({ label: "focus-ring", verdict: "warn" });
    expect(rows["focus-ring"]!.detail).toBe("The harness flagged this check.");
  });
});

describe("measured environment", () => {
  const environment = { theme: "dark", dir: "rtl", motion: "reduce", textScale: 1.5 };

  it("keeps the environment the harness measured under", () => {
    expect(parseFixtureChecks({ ...payload, environment })?.environment).toEqual(environment);
  });

  it("keeps a reading's frame width, and drops one that is not a whole number of pixels", () => {
    expect(
      parseFixtureChecks({ ...payload, environment: { ...environment, width: 320 } })?.environment
        ?.width,
    ).toBe(320);
    expect(
      parseFixtureChecks({ ...payload, environment: { ...environment, width: 3.5 } })?.environment
        ?.width,
    ).toBeUndefined();
    expect(parseFixtureChecks({ ...payload, environment })?.environment?.width).toBeUndefined();
  });

  it("reads an absent or malformed environment as not reported, never as a guess", () => {
    expect(parseFixtureChecks(payload)?.environment).toBeNull();
    expect(
      parseFixtureChecks({ ...payload, environment: { ...environment, dir: "up" } })?.environment,
    ).toBeNull();
    expect(
      parseFixtureChecks({ ...payload, environment: { ...environment, textScale: "big" } })
        ?.environment,
    ).toBeNull();
  });

  it("states it beside the reading as an unscored footnote", () => {
    const rows = rowsById(parseFixtureChecks({ ...payload, environment }));
    expect(rows.environment).toMatchObject({ group: "info", scored: false });
    expect(rows.environment!.detail).toBe(
      "Measured under: dark theme, RTL, text 150%, animation frozen",
    );
  });

  it("adds no footnote when the harness did not report one", () => {
    expect(rowsById(parseFixtureChecks(payload)).environment).toBeUndefined();
  });

  it("stays quiet for a reading taken under the defaults, and speaks for any one axis", () => {
    const rowFor = (patch: Record<string, unknown>) =>
      rowsById(
        parseFixtureChecks({
          ...payload,
          environment: { ...environment, dir: "ltr", motion: "normal", textScale: 1, ...patch },
        }),
      ).environment;
    expect(rowFor({ theme: "system" })).toBeUndefined();
    // Contrast depends on the theme, so a chosen theme is never a quiet reading.
    expect(rowFor({ theme: "light" })?.detail).toContain("light theme");
    expect(rowFor({})?.detail).toContain("dark theme");
    expect(rowFor({ dir: "rtl" })?.detail).toContain("RTL");
    expect(rowFor({ motion: "reduce" })?.detail).toContain("animation frozen");
    expect(rowFor({ textScale: 2 })?.detail).toContain("text 200%");
  });
});

describe("a reading measured under another environment than the toolbar's", () => {
  const measured = { theme: "system", dir: "ltr", motion: "normal", textScale: 1 };
  const rowsFor = (environment: Record<string, unknown>, requested: Partial<PreviewEnvironment>) =>
    Object.fromEntries(
      buildFitRows(parseFixtureChecks({ ...payload, environment }), t, {
        ...DEFAULT_ENVIRONMENT,
        ...requested,
      }).map((row) => [row.id, row]),
    );

  it("says what it was measured under and what the preview is now", () => {
    const rows = rowsFor(measured, { direction: "rtl", textScale: 1.5 });
    expect(rows.environment!.detail).toBe(
      "Measured under: system theme, LTR, text 100%, animation on. The preview is now system theme, RTL, text 150%, animation on; these results update when it re-measures.",
    );
    expect(rows.environment!.summary).toBe(
      "measured under system theme, LTR, text 100%, animation on",
    );
  });

  it("stays quiet when the reading matches the toolbar and both are ordinary", () => {
    expect(rowsFor(measured, {}).environment).toBeUndefined();
  });

  it("treats theme Auto as whatever the app resolved, and a chosen theme as exact", () => {
    const dark = { ...measured, theme: "dark" };
    expect(rowsFor(dark, { theme: "auto" }).environment!.detail).not.toContain("is now");
    expect(rowsFor(dark, { theme: "light" }).environment!.detail).toContain("is now light theme");
    expect(rowsFor({ ...measured, theme: "light" }, { theme: "light" }).environment!.detail).toBe(
      "Measured under: light theme, LTR, text 100%, animation on",
    );
  });

  it("notices animation as well as direction and text size", () => {
    expect(rowsFor(measured, { reduceMotion: true }).environment!.detail).toContain(
      "is now system theme, LTR, text 100%, animation frozen",
    );
  });
});

describe("not-applicable copy follows the harness's reason", () => {
  const na = (check: Record<string, unknown>) =>
    rowsById(parseFixtureChecks({ ...payload, checks: [check] }));
  const EMPTY = "This fixture renders no visible content by design.";

  it("calls only renders-nothing an empty fixture", () => {
    expect(na({ id: "context", verdict: "na", reason: "renders-nothing" }).context!.detail).toBe(
      EMPTY,
    );
    expect(na({ id: "size", verdict: "na", reason: "renders-nothing" }).size!.detail).toBe(EMPTY);
    expect(na({ id: "contain", verdict: "na", reason: "renders-nothing" }).contain!.detail).toBe(
      EMPTY,
    );
  });

  it("says the preview mounts the component itself when the context check was skipped for that", () => {
    for (const reason of ["harness-mounted", "not-a-component"]) {
      const detail = na({ id: "context", verdict: "na", reason }).context!.detail;
      expect(detail).toBe(
        "The preview mounts this component itself, so nothing else is drawn around it.",
      );
      expect(detail).not.toContain("by design");
    }
  });

  it("never reads an unknown reason as a declared-empty fixture", () => {
    expect(na({ id: "size", verdict: "na", reason: "something-new" }).size!.detail).toBe(
      "This check does not apply to this fixture.",
    );
  });
});

describe("what each fit check says it checked", () => {
  const row = (check: Record<string, unknown>) =>
    rowsById(parseFixtureChecks({ ...payload, checks: [check] }))[String(check.id)]!;

  it("names the size rule as a usable rendered box, not a frame", () => {
    const pass = row({ id: "size", verdict: "pass", value: { width: 360, height: 283 } });
    expect(pass.label).toBe("Renders at a usable size");
    expect(pass.detail).toBe("360 × 283 px rendered.");
    expect(row({ id: "size", verdict: "fail", value: { width: 0, height: 40 } }).detail).toBe(
      "Rendered at 0 × 40 px, which has no usable area.",
    );
  });

  it("says why contrast could not be measured, for each reason the harness gives", () => {
    const detail = (reason: string) =>
      row({ id: "contrast", verdict: "unmeasured", reason }).detail;
    expect(detail("background-image")).toContain("over an image");
    expect(detail("background-covered")).toContain("between the text and its background");
    expect(detail("text-not-solid")).toContain("not a solid colour");
    expect(detail("background-unresolved")).toContain("could not be resolved");
  });

  it("separates no text from only-inactive-controls, and reports skipped samples", () => {
    expect(row({ id: "contrast", verdict: "na", reason: "no-text" }).detail).toContain(
      "No readable text",
    );
    expect(
      row({ id: "contrast", verdict: "na", reason: "no-text", value: { exemptDisabled: 2 } })
        .detail,
    ).toBe("Only inactive controls carry text, and those are exempt.");
    expect(
      row({ id: "contrast", verdict: "pass", value: { ratio: 7.1, label: "Title", unresolved: 3 } })
        .detail,
    ).toBe("7.1:1 · Title. 3 more text samples sit over something unmeasurable and were skipped.");
  });
});

describe("buildFitRows", () => {
  it("renders harness verdicts as fit rows without recomputing any threshold", () => {
    const rows = rowsById(parseFixtureChecks(payload));
    expect(Object.keys(rows)).toEqual(["size", "touch", "contrast", "clip", "contain", "gradient-worst-stop", "unique-view-transition-name", "near-miss-values", "focus-ring-radius", "edge-corners-zero", "single-line-full-radius", "input-edge-contrast", "icon-text-match", "big-number-one-line", "red-budget", "tooltip-width", "toast-stack-count", "tab-no-wrap", "popover-viewport", "drawer-width", "type"]);
    expect(rows.size).toMatchObject({ verdict: "pass", group: "fit", scored: true });
    expect(rows.size!.detail).toBe("360 × 283 px rendered.");
    expect(rows.touch).toMatchObject({ verdict: "warn", group: "fit" });
    expect(rows.touch!.label).toBe("Touch targets ≥ 44 px");
    expect(rows.touch!.detail).toBe("1 of 3 interactive elements are under the minimum size.");
    expect(rows.contrast).toMatchObject({ verdict: "pass" });
    expect(rows.contrast!.detail).toBe("16.4:1 · Adoption health");
    expect(rows.clip).toMatchObject({ verdict: "fail" });
    expect(rows.clip!.detail).toContain("Adoption h");
    expect(rows.contain).toMatchObject({ verdict: "pass" });
    expect(rows["gradient-worst-stop"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["unique-view-transition-name"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["near-miss-values"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["focus-ring-radius"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["edge-corners-zero"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["single-line-full-radius"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["input-edge-contrast"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["icon-text-match"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["big-number-one-line"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["red-budget"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["tooltip-width"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["toast-stack-count"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["tab-no-wrap"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["popover-viewport"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows["drawer-width"]).toMatchObject({ verdict: "unmeasured" });
    expect(rows.type).toMatchObject({ group: "info", scored: false });
    expect(rows.type!.detail).toBe("Type: Inter 15px");
  });

  it("names no touch minimum the harness did not report", () => {
    const rows = rowsById(
      parseFixtureChecks({
        ...payload,
        checks: [{ id: "touch", verdict: "warn", value: { small: 1, total: 3, min: 40 } }],
      }),
    );
    expect(rows.touch!.label).toBe("Touch targets");
  });

  it("shows the harness's verdict even where a TS threshold would disagree", () => {
    const rows = rowsById(
      parseFixtureChecks({
        ...payload,
        checks: [{ id: "contrast", verdict: "pass", value: { ratio: 1.2, label: "x" } }],
      }),
    );
    expect(rows.contrast).toMatchObject({ verdict: "pass" });
  });

  it("marks a check that does not apply as n/a with its reason, and hides type with no text", () => {
    const rows = rowsById(
      parseFixtureChecks({
        ...payload,
        typography: null,
        checks: [
          { id: "size", verdict: "pass", value: { width: 40, height: 40 } },
          { id: "touch", verdict: "na", reason: "no-interactive" },
          { id: "contrast", verdict: "na", reason: "no-text" },
          { id: "clip", verdict: "na", reason: "no-text" },
          { id: "contain", verdict: "pass", value: { overflowX: 0 } },
        ],
      }),
    );
    expect(rows.touch).toMatchObject({ verdict: "na" });
    expect(rows.touch!.detail).toBe("No interactive elements.");
    expect(rows.contrast).toMatchObject({ verdict: "na" });
    expect(rows.contrast!.detail).toContain("No readable text");
    expect(rows.clip).toMatchObject({ verdict: "na" });
    expect(rows.type).toBeUndefined();
  });

  it("explains a fixture that declares it renders nothing, and an unresolved background", () => {
    const rows = rowsById(
      parseFixtureChecks({
        ...payload,
        checks: [
          { id: "render", verdict: "na", reason: "renders-nothing" },
          { id: "size", verdict: "na", reason: "renders-nothing" },
          { id: "contrast", verdict: "unmeasured", reason: "background-unresolved" },
          { id: "contain", verdict: "na", reason: "renders-nothing" },
        ],
      }),
    );
    expect(rows.render).toMatchObject({ verdict: "na" });
    expect(rows.size).toMatchObject({ verdict: "na" });
    expect(rows.size!.detail).toContain("by design");
    expect(rows.contain!.detail).toContain("by design");
    expect(rows.contrast).toMatchObject({ verdict: "unmeasured" });
    expect(rows.contrast!.detail).toContain("background");
  });

  it("says a fixture failed to render, and that a missing stage left nothing to measure", () => {
    const rows = rowsById(
      parseFixtureChecks({
        ...payload,
        checks: [
          { id: "render", verdict: "fail", reason: "not-rendered" },
          { id: "touch", verdict: "unmeasured", reason: "no-stage" },
          { id: "clip", verdict: "unmeasured", reason: "something-new" },
        ],
      }),
    );
    expect(rows.render).toMatchObject({ verdict: "fail" });
    expect(rows.render!.detail).toContain("failed to render");
    expect(rows.touch).toMatchObject({ verdict: "unmeasured" });
    expect(rows.touch!.detail).toContain("Nothing was rendered");
    // An unknown reason is neutral and never a pass.
    expect(rows.clip).toMatchObject({ verdict: "unmeasured" });
    expect(rows.clip!.detail).toContain("did not report");
  });

  it("surfaces render only when the fixture drew nothing", () => {
    const failed = rowsById(
      parseFixtureChecks({ ...payload, checks: [{ id: "render", verdict: "fail" }] }),
    );
    expect(failed.render).toMatchObject({ verdict: "fail", group: "fit" });
    expect(rowsById(parseFixtureChecks(payload)).render).toBeUndefined();
  });

  it("leaves a check the payload omitted unmeasured rather than skipped", () => {
    const rows = rowsById(
      parseFixtureChecks({ ...payload, checks: [{ id: "size", verdict: "pass", value: {} }] }),
    );
    expect(rows.touch).toMatchObject({ verdict: "unmeasured" });
    expect(rows.contain).toMatchObject({ verdict: "unmeasured" });
  });

  it("is empty until the frame has reported, and unmeasured when it reported nothing readable", () => {
    expect(buildFitRows(undefined, t)).toEqual([]);
    const rows = buildFitRows(null, t);
    expect(rows).toHaveLength(20);
    expect(rows.every((row) => row.verdict === "unmeasured")).toBe(true);
  });
});

describe("smallTargetsOf", () => {
  const touch = (value: Record<string, unknown>) =>
    parseFixtureChecks({ ...payload, checks: [{ id: "touch", verdict: "warn", value }] });

  it("is the undersized boxes the harness reported, relative to the subject", () => {
    expect(
      smallTargetsOf(
        touch({
          small: 2,
          total: 3,
          min: 30,
          threshold: 44,
          targets: [
            [4, 6, 30, 30],
            [80, 6, 24, 24],
          ],
        }),
      ),
    ).toEqual([
      { x: 4, y: 6, width: 30, height: 30 },
      { x: 80, y: 6, width: 24, height: 24 },
    ]);
  });

  it("drops unusable boxes and never trusts more than the harness's bound", () => {
    const many = Array.from({ length: 20 }, (_, index) => ({
      x: index,
      y: 0,
      width: 10,
      height: 10,
    }));
    expect(smallTargetsOf(touch({ targets: many }))).toHaveLength(12);
    expect(
      smallTargetsOf(
        touch({
          targets: [
            { x: 1, y: 1, width: 0, height: 10 },
            { x: "1", y: 1, width: 10, height: 10 },
            { x: 1, y: 1, width: 10, height: -3 },
            null,
            { x: 2, y: 3, width: 4, height: 5 },
          ],
        }),
      ),
    ).toEqual([{ x: 2, y: 3, width: 4, height: 5 }]);
  });

  it("is empty when the harness reported no boxes or there is no reading", () => {
    expect(smallTargetsOf(touch({ small: 1, total: 1, min: 40 }))).toEqual([]);
    expect(smallTargetsOf(touch({ targets: "nope" }))).toEqual([]);
    expect(smallTargetsOf(null)).toEqual([]);
    expect(smallTargetsOf(undefined)).toEqual([]);
  });
});
