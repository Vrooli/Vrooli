import { describe, expect, it } from "vitest";

import {
  applyEnvironment,
  buildFixtureChecks,
  contrastRatio,
  FIXTURE_READING_WIDTHS,
  cutLabel,
  mirrorJSON,
  parseReadingWidths,
  readEnvironment,
  unmeasuredWidthReading,
  resolvePixels,
  type FixtureCheckId,
  type FixtureEnvironment,
  type FixtureChecks,
  type Rgba,
  type StageFacts,
  type TextReading,
} from "../api/handlers/preview/assets/fixture-checks.js";

// The DOM walk needs a layout engine: api/handlers/preview runs it in real
// Chrome (fixture_checks_browser_test.go). These cover the rule owner: facts in,
// verdicts out.

const painted = { paintedNodes: 4, renderedWidth: 360, renderedHeight: 283, renderedX: 0, renderedY: 0 };

function facts(overrides: Partial<StageFacts> = {}): StageFacts {
  return {
    measured: true,
    painted,
    targets: { total: 0, small: 0, min: null, boxes: [] },
    textCount: 0,
    textEligible: 0,
    exemptDisabled: 0,
    text: [],
    typography: null,
    clipped: [],
    spillX: 0,
    spillSample: "",
    viewportSpillX: null,
    viewportSample: "",
    context: null,
    domHash: "",
    drawnHash: "",
    words: { read: 0, split: [], overlong: 0 },
    ...overrides,
  };
}

const reading = (ratio: number | null, label = "Adoption health"): TextReading => ({
  label,
  fontFamily: "Inter",
  fontSize: "15px",
  ratio,
  foreground: "rgb(0, 0, 0)",
  background: "rgb(255, 255, 255)",
  reason: ratio === null ? "background-image" : "",
});

function verdicts(result: FixtureChecks): Record<string, string> {
  return Object.fromEntries(result.checks.map((check) => [check.id, check.verdict]));
}

const check = (result: FixtureChecks, id: FixtureCheckId) => result.checks.find((candidate) => candidate.id === id);

const rgb = (r: number, g: number, b: number, a = 1): Rgba => ({ r, g, b, a });
const parse = (value: string) => {
  const colours: Record<string, Rgba> = {
    white: rgb(255, 255, 255),
    black: rgb(0, 0, 0),
    clear: rgb(0, 0, 0, 0),
    half: rgb(0, 0, 0, 0.5),
  };
  return colours[value] ?? null;
};

describe("contrastRatio", () => {
  it("matches the WCAG reference values", () => {
    expect(contrastRatio(rgb(0, 0, 0), rgb(255, 255, 255))).toBeCloseTo(21, 5);
    expect(contrastRatio(rgb(119, 119, 119), rgb(255, 255, 255))).toBeCloseTo(4.48, 2);
    expect(contrastRatio(rgb(255, 255, 255), rgb(255, 255, 255))).toBeCloseTo(1, 5);
  });

  it("flattens a translucent foreground over the background first", () => {
    expect(contrastRatio(rgb(0, 0, 0, 0.5), rgb(255, 255, 255))).toBeCloseTo(
      contrastRatio(rgb(128, 128, 128), rgb(255, 255, 255)),
      1,
    );
  });
});

describe("resolvePixels", () => {
  const layer = (color: string, image = false, opacity?: number) => ({ color, image, opacity });
  const black = rgb(0, 0, 0);

  it("skips transparent layers down to the first opaque one and names it", () => {
    const opaque = layer("white");
    expect(resolvePixels([layer("clear"), opaque], black, parse)).toEqual({ text: black, background: rgb(255, 255, 255), through: opaque });
  });

  it("blends a translucent layer over the surface beneath it", () => {
    expect(resolvePixels([layer("half"), layer("white")], black, parse)).toMatchObject({ background: rgb(127.5, 127.5, 127.5) });
  });

  it("composites a translucent text colour over the backdrop it sits on", () => {
    expect(resolvePixels([layer("white")], rgb(0, 0, 0, 0.5), parse)).toMatchObject({ text: rgb(127.5, 127.5, 127.5) });
  });

  it("fades an element's text and background together, once", () => {
    // A 50% white card with black text on a black page: both the card and its
    // text are faded in one group, so the text is black on mid grey (5.25:1).
    const faded = resolvePixels([layer("white", false, 0.5), layer("black")], black, parse);
    expect(faded).toMatchObject({ text: rgb(0, 0, 0), background: rgb(127.5, 127.5, 127.5) });
    if (!faded.text) throw new Error("expected a resolved backdrop");
    expect(contrastRatio(faded.text, faded.background)).toBeCloseTo(5.25, 1);
  });

  it("fades by an ancestor's opacity too, over the layers beyond it", () => {
    const result = resolvePixels([layer("white"), layer("clear", false, 0.5), layer("black")], black, parse);
    expect(result).toMatchObject({ text: rgb(0, 0, 0), background: rgb(127.5, 127.5, 127.5) });
  });

  it("is unresolved, with a reason, when nothing opaque ends up behind the text", () => {
    expect(resolvePixels([layer("white", false, 0.5)], black, parse)).toEqual({ text: null, reason: "background-unresolved" });
    expect(resolvePixels([layer("clear"), layer("half")], black, parse)).toEqual({ text: null, reason: "background-unresolved" });
  });

  it("is unresolved behind an image or an unparsable colour that shows through", () => {
    expect(resolvePixels([layer("white", true)], black, parse)).toEqual({ text: null, reason: "background-image" });
    expect(resolvePixels([layer("mystery")], black, parse)).toEqual({ text: null, reason: "background-unresolved" });
  });

  it("does not look behind an opaque layer, so what it hides cannot spoil the reading", () => {
    expect(resolvePixels([layer("white"), layer("mystery", true)], black, parse)).toMatchObject({ background: rgb(255, 255, 255) });
  });
});

describe("buildFixtureChecks", () => {
  it("reports the contract shape with every check in a fixed order", () => {
    const result = buildFixtureChecks(
      facts({ typography: { ...reading(16.4), color: "rgb(0,0,0)", backgroundStack: [] } }),
      {},
    );
    expect(result.schema).toBe("rcl-fixture-checks/v2");
    expect(result.subject).toEqual({ width: 360, height: 283 });
    expect(result.typography).toEqual({ fontFamily: "Inter", fontSize: "15px", label: "Adoption health" });
    expect(result.checks.map((entry) => entry.id)).toEqual(["render", "size", "touch", "contrast", "clip", "contain", "words", "context"]);
  });

  it("marks what does not apply instead of passing it", () => {
    expect(verdicts(buildFixtureChecks(facts(), {}))).toEqual({
      render: "pass", size: "pass", touch: "na", contrast: "na", clip: "na", contain: "pass", words: "na", context: "na",
    });
  });

  it("grades contrast by the worst measured text", () => {
    const grade = (ratio: number) => verdicts(buildFixtureChecks(facts({ textCount: 1, text: [reading(ratio)] }), {})).contrast;
    expect(grade(4.5)).toBe("pass");
    expect(grade(4.49)).toBe("warn");
    expect(grade(3)).toBe("warn");
    expect(grade(2.99)).toBe("fail");
    const worst = buildFixtureChecks(facts({ textCount: 2, text: [reading(16), reading(2.1, "Muted note")] }), {});
    expect(check(worst, "contrast")?.value).toMatchObject({ ratio: 2.1, label: "Muted note" });
  });

  it("leaves contrast unmeasured, saying why, when no background could be resolved", () => {
    const result = buildFixtureChecks(facts({ textCount: 1, textEligible: 1, text: [reading(null)] }), {});
    expect(check(result, "contrast")).toMatchObject({ verdict: "unmeasured", reason: "background-image" });
  });

  it("carries the thresholds and the sample size in the payload so no consumer restates them", () => {
    const result = buildFixtureChecks(
      facts({ textCount: 120, textEligible: 100, text: [reading(5, "a"), reading(null, "b")], targets: { total: 2, small: 0, min: 48, boxes: [] } }),
      {},
    );
    expect(check(result, "contrast")?.value).toMatchObject({ ratio: 5, pass: 4.5, warn: 3, sampled: 2, total: 100, unresolved: 1 });
    expect(check(result, "touch")?.value).toMatchObject({
      threshold: 44,
      profileThresholds: { apple: 44, material: 48, desktop: 40, absolute: 28 },
    });
  });

  it("warns, never fails, when a target is below 44 px", () => {
    const boxes = [{ x: 4, y: 8, width: 30, height: 24 }];
    const result = buildFixtureChecks(facts({ targets: { total: 3, small: 1, min: 24.4, boxes } }), {});
    expect(check(result, "touch")).toMatchObject({
      verdict: "warn",
      value: { small: 1, total: 3, min: 24, threshold: 44, targets: boxes },
    });
  });

  it("fails clipped text and reports a sample", () => {
    const result = buildFixtureChecks(facts({ textCount: 2, text: [reading(16)], clipped: [{ sample: "A heading much wider" }] }), {});
    expect(check(result, "clip")).toMatchObject({
      verdict: "fail",
      value: { clipped: 1, sample: "A heading much wider" },
    });
  });

  it("fails containment only beyond the layout slack", () => {
    expect(verdicts(buildFixtureChecks(facts({ spillX: 1 }), {})).contain).toBe("pass");
    const result = buildFixtureChecks(facts({ spillX: 139.4 }), {});
    expect(check(result, "contain")).toMatchObject({ verdict: "fail", value: { overflowX: 139 } });
  });

  it("fails containment at a viewport width when the subject reaches past the screen", () => {
    // Only a reading that states its viewport width measures this; at the natural size it is null.
    expect(check(buildFixtureChecks(facts({ viewportSpillX: 0 }), {}), "contain")).toMatchObject({ verdict: "pass", value: { overflowX: 0, viewportX: 0 } });
    expect(check(buildFixtureChecks(facts({ viewportSpillX: 1 }), {}), "contain")).toMatchObject({ verdict: "pass", value: { viewportX: 0 } });
    expect(check(buildFixtureChecks(facts({ viewportSpillX: 40.2 }), {}), "contain")).toMatchObject({ verdict: "fail", value: { overflowX: 0, viewportX: 40 } });
    expect(check(buildFixtureChecks(facts({ spillX: 30, spillSample: "span.a", viewportSpillX: 40.2, viewportSample: "div.root" }), {}), "contain")).toMatchObject({ value: { sample: "div.root" } });
    expect(check(buildFixtureChecks(facts({ spillX: 90, spillSample: "span.a", viewportSpillX: 40.2, viewportSample: "div.root" }), {}), "contain")).toMatchObject({ value: { sample: "span.a" } });
    expect(check(buildFixtureChecks(facts(), {}), "contain")?.value).toEqual({ overflowX: 0 });
  });

  it("fails an empty render unless the story declares it renders nothing", () => {
    const empty = facts({ painted: { ...painted, paintedNodes: 0, renderedWidth: 0, renderedHeight: 0 } });
    expect(verdicts(buildFixtureChecks(empty, {}))).toMatchObject({ render: "fail", size: "fail" });
    expect(verdicts(buildFixtureChecks(empty, { rendersNothing: true }))).toMatchObject({
      render: "na", size: "na", contain: "na",
    });
  });

  it("leaves every visual check unmeasured when nothing was mounted to measure", () => {
    expect(verdicts(buildFixtureChecks(facts({ measured: false }), {}))).toEqual({
      render: "fail", size: "unmeasured", touch: "unmeasured", contrast: "unmeasured", clip: "unmeasured", contain: "unmeasured", words: "unmeasured", context: "unmeasured",
    });
  });

  it("stays small enough to persist beside every story", () => {
    const busy = facts({
      targets: { total: 40, small: 12, min: 18, boxes: Array.from({ length: 12 }, (_, index) => ({ x: 1000 + index, y: 1000 + index, width: 40, height: 40 })) },
      textCount: 80,
      textEligible: 200,
      text: [reading(2.2, "x".repeat(32))],
      clipped: [{ sample: "y".repeat(32) }],
      spillX: 200,
      typography: { ...reading(2.2), color: "", backgroundStack: [] },
    });
    expect(JSON.stringify(buildFixtureChecks(busy, {})).length).toBeLessThan(1536);
  });
});

describe("words check", () => {
  const words = (overrides: Partial<StageFacts["words"]> = {}, measured = true) =>
    check(buildFixtureChecks(facts({ measured, words: { read: 0, split: [], overlong: 0, ...overrides } }), {}), "words");

  it("has nothing to judge when the subject reads no words", () => {
    expect(words()).toEqual({ id: "words", verdict: "na", reason: "no-text" });
  });

  it("passes when every word stayed whole, counting the ones too long for their room", () => {
    expect(words({ read: 5, overlong: 1 })).toEqual({ id: "words", verdict: "pass", value: { words: 5, overlong: 1 } });
  });

  it("fails a word a line split although there was room, naming the first with a shortened sample", () => {
    const result = words({ read: 12, split: ["Esc", "Tab"], overlong: 0 });
    expect(result).toEqual({ id: "words", verdict: "fail", reason: "split-word", value: { words: 12, split: 2, overlong: 0, sample: "Esc" } });
    expect(words({ read: 1, split: ["Supercalifragilisticexpialidocious-and-more"] }).value?.sample).toBe("Supercalifragilisticexpialidoci…");
  });

  it("is unmeasured when nothing was mounted to measure", () => {
    expect(words({ read: 4 }, false)).toMatchObject({ verdict: "unmeasured", reason: "no-stage" });
  });
});

describe("render fingerprint", () => {
  it("carries both fingerprints on a passing render, and only then", () => {
    const render = (overrides: Partial<StageFacts>) => buildFixtureChecks(facts(overrides), {}).checks.find((entry) => entry.id === "render");
    expect(render({ domHash: "0123456789abcdef", drawnHash: "fedcba9876543210" })).toEqual({
      id: "render", verdict: "pass", reason: "rendered", value: { domHash: "0123456789abcdef", drawnHash: "fedcba9876543210" },
    });
    expect(render({})).toEqual({ id: "render", verdict: "pass", reason: "rendered" });
    expect(render({ domHash: "0123456789abcdef", painted: { ...painted, paintedNodes: 0 } })).toMatchObject({ verdict: "fail", reason: "empty" });
    expect(render({ domHash: "0123456789abcdef", painted: { ...painted, paintedNodes: 0 } })).not.toHaveProperty("value");
  });
});

describe("context check", () => {
  const context = (overrides: Partial<NonNullable<StageFacts["context"]>> = {}) => ({ direct: false, subjects: 1, outsideText: 0, outsideBoxes: 0, sample: [], ...overrides });
  const run = (facts_: StageFacts, story = {}) => check(buildFixtureChecks(facts_, story), "context");

  it("does not apply without a subject selector (a hook, a foundation)", () => {
    expect(run(facts())).toEqual({ id: "context", verdict: "na", reason: "not-a-component" });
  });

  it("only warns when the wrapper shows no text, just painted boxes", () => {
    expect(run(facts({ context: context({ outsideBoxes: 2 }) }))).toMatchObject({ id: "context", verdict: "warn", reason: "outside-subject", value: { text: 0, boxes: 2 } });
  });

  it("does not apply when the harness mounted the bare component itself", () => {
    expect(run(facts({ context: context({ direct: true, subjects: 0 }) }))).toEqual({ id: "context", verdict: "na", reason: "harness-mounted" });
  });

  it("passes when nothing but the component is painted", () => {
    expect(run(facts({ context: context() }))).toEqual({ id: "context", verdict: "pass" });
  });

  it("fails page chrome, quoting what it found", () => {
    expect(run(facts({ context: context({ outsideText: 2, outsideBoxes: 1, sample: ["Showcase", "Specimen"] }) }))).toEqual({
      id: "context", verdict: "fail", reason: "outside-subject", value: { text: 2, boxes: 1, sample: ["Showcase", "Specimen"] },
    });
  });

  it("fails, never passes, when painted content holds none of the component's own elements", () => {
    expect(run(facts({ context: context({ subjects: 0 }) }))).toEqual({ id: "context", verdict: "fail", reason: "no-owned-root", value: { painted: painted.paintedNodes } });
  });

  it("has nothing to judge when nothing was painted", () => {
    const empty = facts({ painted: { ...painted, paintedNodes: 0, renderedWidth: 0, renderedHeight: 0 }, context: context({ subjects: 0 }) });
    expect(run(empty)).toEqual({ id: "context", verdict: "na", reason: "nothing-rendered" });
  });

  it("does not apply to a story that declares it renders nothing", () => {
    const nothing = facts({ painted: { ...painted, paintedNodes: 0, renderedWidth: 0, renderedHeight: 0 }, context: context({ subjects: 0 }) });
    expect(run(nothing, { rendersNothing: true })).toEqual({ id: "context", verdict: "na", reason: "renders-nothing" });
  });

  it("is unmeasured when nothing was mounted to measure", () => {
    expect(run(facts({ measured: false }))).toMatchObject({ verdict: "unmeasured", reason: "no-stage" });
  });
});

describe("cutLabel", () => {
  it("leaves a label that fits untouched, with its whitespace collapsed", () => {
    expect(cutLabel("Adoption   health")).toBe("Adoption health");
    expect(cutLabel("x".repeat(32))).toBe("x".repeat(32));
  });

  it("cuts on a word boundary and ends with an ellipsis inside the allowance", () => {
    const cut = cutLabel("A label far longer than its tab could ever hold");
    expect(cut).toBe("A label far longer than its…");
    expect(cut.length).toBeLessThanOrEqual(32);
    expect(cutLabel("A label far longer than its tab", 20)).toBe("A label far longer…");
  });

  it("cuts mid-word when no boundary falls in the back half of the allowance", () => {
    expect(cutLabel("Supercalifragilisticexpialidocious and more", 20)).toBe("Supercalifragilisti…");
    expect(cutLabel("Hi " + "x".repeat(40), 20)).toBe("Hi " + "x".repeat(16) + "…");
  });
});

describe("mirrorJSON", () => {
  // The pattern BAS applies to the frozen page's text
  // (playwright-driver/src/capture/redaction.ts).
  const basPhonePattern = /\b\+?\d[\d ().-]{7,}\d\b/;

  it("leaves no bare number that BAS would redact into invalid JSON", () => {
    const unrounded = {
      renderedWidth: 360,
      performance: { mountMs: 1849.3000000007451, longTasks: [55.25000000298023], measures: [{ name: "mount", duration: 3.9000000059604645 }] },
      fixtureChecks: { checks: [{ id: "contrast", value: { ratio: 3.2999999523162842, label: "Updated 2026-11-26" } }] },
    };
    expect(basPhonePattern.test(JSON.stringify(unrounded))).toBe(true);
    const mirrored = mirrorJSON(unrounded);
    // Strings may still be redacted harmlessly; only numbers break the JSON.
    const withoutStrings = mirrored.replace(/"(?:[^"\\]|\\.)*"/g, '""');
    expect(basPhonePattern.test(withoutStrings)).toBe(false);
    expect(JSON.parse(mirrored)).toMatchObject({ performance: { mountMs: 1849.3, longTasks: [55.25] }, fixtureChecks: { checks: [{ value: { ratio: 3.3 } }] } });
  });

  it("keeps the values the verdicts depend on", () => {
    expect(JSON.parse(mirrorJSON({ ratio: 4.49, width: 360, ok: true, label: "x", none: null }))).toEqual({ ratio: 4.49, width: 360, ok: true, label: "x", none: null });
  });
});

// The environment axes are plain attributes on the document root, so a minimal
// root stands in for the document here; the Chrome test proves the text scale
// really enlarges rendered text.
function documentRoot(initial: Record<string, string> = {}) {
  const style = new Map<string, string>();
  const root = {
    dir: "",
    dataset: { ...initial } as Record<string, string | undefined>,
    style: {
      setProperty: (name: string, value: string) => void style.set(name, value),
      removeProperty: (name: string) => void style.delete(name),
    },
  };
  return { doc: { documentElement: root } as unknown as Document, root, style };
}

describe("environment axes", () => {
  it("reads a bare document as light-agnostic, left-to-right, normal motion, unscaled", () => {
    expect(readEnvironment(documentRoot().doc)).toEqual({ theme: "system", dir: "ltr", motion: "normal", textScale: 1 });
  });

  it("reports the theme the host resolved", () => {
    expect(readEnvironment(documentRoot({ resolvedTheme: "dark" }).doc).theme).toBe("dark");
  });

  it("scales the root font size for 1.5 and 2 and clears it at 1", () => {
    const { doc, style } = documentRoot();
    expect(applyEnvironment(doc, { textScale: 1.5 }).textScale).toBe(1.5);
    expect(style.get("font-size")).toBe("150%");
    expect(applyEnvironment(doc, { textScale: 2 }).textScale).toBe(2);
    expect(style.get("font-size")).toBe("200%");
    expect(applyEnvironment(doc, { textScale: 1 }).textScale).toBe(1);
    expect(style.has("font-size")).toBe(false);
  });

  it("ignores scales outside the supported set instead of inventing one", () => {
    const { doc, style } = documentRoot();
    applyEnvironment(doc, { textScale: 1.5 });
    for (const textScale of [0, 3, 1.25, -1, Number.NaN]) {
      expect(applyEnvironment(doc, { textScale }).textScale).toBe(1.5);
    }
    expect(style.get("font-size")).toBe("150%");
  });

  it("switches direction and motion in place and ignores unknown values", () => {
    const { doc, root, style } = documentRoot();
    expect(applyEnvironment(doc, { dir: "rtl", motion: "reduce" })).toMatchObject({ dir: "rtl", motion: "reduce" });
    expect(root.dataset.rclDirection).toBe("rtl");
    expect(style.get("--rcl-capture-motion")).toBe("reduced");
    expect(applyEnvironment(doc, { dir: "sideways", motion: "fast" })).toMatchObject({ dir: "rtl", motion: "reduce" });
    expect(applyEnvironment(doc, { dir: "ltr", motion: "normal" })).toMatchObject({ dir: "ltr", motion: "normal" });
    expect(style.has("--rcl-capture-motion")).toBe(false);
    expect(root.dataset.rclCapture).toBeUndefined();
  });

  it("leaves an axis alone when the change does not mention it", () => {
    const { doc } = documentRoot();
    applyEnvironment(doc, { dir: "rtl", textScale: 2 });
    expect(applyEnvironment(doc, { motion: "reduce" })).toEqual({ theme: "system", dir: "rtl", motion: "reduce", textScale: 2 });
  });

  it("is stamped on the checks so a reading states the conditions it was taken under", () => {
    const environment: FixtureEnvironment = { theme: "dark", dir: "rtl", motion: "reduce", textScale: 2 };
    expect(buildFixtureChecks(facts(), {}, environment).environment).toEqual(environment);
    expect(buildFixtureChecks(facts(), {}).environment).toBeUndefined();
  });
});

describe("readings at viewport widths", () => {
  const environment: FixtureEnvironment = { theme: "system", dir: "ltr", motion: "reduce", textScale: 1 };

  it("asks only for in-range whole widths, once each, at most four", () => {
    expect(FIXTURE_READING_WIDTHS).toEqual([320, 390]);
    expect(parseReadingWidths("320,390")).toEqual([320, 390]);
    expect(parseReadingWidths(" 320 , 390,390, 50, abc, 9999, 1.5, 768, 1024, 1280")).toEqual([320, 390, 768, 1024]);
    expect(parseReadingWidths("")).toEqual([]);
    expect(parseReadingWidths(null)).toEqual([]);
  });

  it("states the width a reading was taken at, from an opened frame only", () => {
    const { doc } = documentRoot();
    expect(readEnvironment(doc).width).toBeUndefined();
    expect(applyEnvironment(doc, { width: 320 })).toMatchObject({ width: 320 });
    expect(applyEnvironment(doc, { width: 50 }).width).toBe(320);
    expect(applyEnvironment(doc, { width: 9999 }).width).toBe(320);
  });

  it("answers only the width-dependent checks, never as clean when it could not measure", () => {
    const subject = { width: 120, height: 40 };
    const silent = unmeasuredWidthReading(390, subject, environment, "width-probe-timeout");
    expect(silent.checks.map((entry) => [entry.id, entry.verdict, entry.reason])).toEqual([
      ["clip", "unmeasured", "width-probe-timeout"],
      ["contain", "unmeasured", "width-probe-timeout"],
    ]);
    expect(silent.environment?.width).toBe(390);
  });
});
