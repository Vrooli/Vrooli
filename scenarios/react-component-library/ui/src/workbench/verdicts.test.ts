import { describe, expect, it } from "vitest";

import {
  VERDICT_COPY,
  VERDICT_ICON,
  asVerdict,
  verdictLabel,
  verdictTone,
  worstVerdict,
} from "./verdicts";

describe("verdict vocabulary", () => {
  it("keeps the five evidence states", () => {
    expect(Object.keys(VERDICT_ICON).sort()).toEqual(["fail", "na", "pass", "unmeasured", "warn"]);
    expect(Object.keys(VERDICT_COPY).sort()).toEqual(Object.keys(VERDICT_ICON).sort());
  });

  it("maps every verdict to a catalog key", () => {
    for (const [verdict, copy] of Object.entries(VERDICT_COPY)) {
      expect(copy.key).toBe(`workbench.verdict.${verdict}`);
    }
  });

  it("labels not-applicable differently from not-measured", () => {
    const t = (_key: string, options?: Record<string, unknown>) => String(options?.defaultValue);
    expect(verdictLabel("na", t)).toBe("n/a");
    expect(verdictLabel("unmeasured", t)).toBe("N/M");
  });
});

describe("asVerdict", () => {
  it("translates every recorded evidence vocabulary", () => {
    expect(asVerdict("pass")).toBe("pass");
    expect(asVerdict("passed")).toBe("pass");
    expect(asVerdict("failed")).toBe("fail");
    expect(asVerdict("warned")).toBe("warn");
    expect(asVerdict("skipped")).toBe("unmeasured");
    expect(asVerdict("")).toBe("unmeasured");
    expect(asVerdict(undefined)).toBe("unmeasured");
  });

  it("reads only explicit not-applicable spellings as na", () => {
    expect(asVerdict("na")).toBe("na");
    expect(asVerdict("n/a")).toBe("na");
    expect(asVerdict("Not-Applicable")).toBe("na");
    expect(asVerdict("info")).toBe("unmeasured");
    expect(asVerdict("none")).toBe("unmeasured");
  });

  it("never lets an unknown value read as a pass", () => {
    expect(asVerdict("info")).toBe("unmeasured");
    expect(asVerdict("fresh")).toBe("unmeasured");
  });

  it("maps verdicts to one tone", () => {
    expect(verdictTone("pass")).toBe("green");
    expect(verdictTone("warn")).toBe("amber");
    expect(verdictTone("fail")).toBe("red");
    expect(verdictTone("unmeasured")).toBe("ice");
    expect(verdictTone("na")).toBe("ice");
  });
});

describe("worstVerdict", () => {
  it("is the worst measured result, then a pass, then not-measured, then n/a", () => {
    expect(worstVerdict(["pass", "warn", "fail"])).toBe("fail");
    expect(worstVerdict(["pass", "warn", "na"])).toBe("warn");
    expect(worstVerdict(["pass", "na", "unmeasured"])).toBe("pass");
    expect(worstVerdict(["na", "unmeasured"])).toBe("unmeasured");
    expect(worstVerdict(["na", "na"])).toBe("na");
    expect(worstVerdict([])).toBe("unmeasured");
  });
});
