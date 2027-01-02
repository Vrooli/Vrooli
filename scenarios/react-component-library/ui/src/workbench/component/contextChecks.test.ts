import { describe, expect, it } from "vitest";

import { translateStub as t } from "../../test-utils";
import {
  buildContextChecks,
  issueCount,
  summarizeCheckRows,
  type ContextCheckRow,
  type ContextFacts,
} from "./contextChecks";
import { REFERENCE_WIDTHS } from "./viewports";

function facts(overrides: Partial<ContextFacts> = {}): ContextFacts {
  return {
    slot: {
      label: "KPI card",
      role: "metric",
      accepts: ["metric", "chart"],
      compatible: true,
      roleMatch: "exact",
      box: { w: 555, h: 40 },
    },
    component: { kind: "metric", size: { w: 248, h: 124 } },
    overflow: REFERENCE_WIDTHS.map((width) => ({ width, scrollWidth: width })),
    safeArea: {
      on: true,
      top: 54,
      gap: 22,
      height: 844,
      safeTop: 54,
      safeBottom: 22,
    },
    squint: { on: false },
    ...overrides,
  };
}

const rowsFor = (overrides: Partial<ContextFacts> = {}) => buildContextChecks(facts(overrides), t);

const row = (rows: ContextCheckRow[], id: string): ContextCheckRow => {
  const found = rows.find((entry) => entry.id === id);
  if (!found) throw new Error(`missing row ${id}`);
  return found;
};

const ROW_IDS = ["slot", "overflow", "safeArea", "squint"];

describe("context checks", () => {
  it("reports measured passes with their evidence", () => {
    const rows = rowsFor();
    expect(row(rows, "slot")).toMatchObject({ verdict: "pass" });
    expect(row(rows, "overflow")).toMatchObject({ verdict: "pass" });
    expect(row(rows, "safeArea").verdict).toBe("pass");
    expect(rows.filter((row) => row.scored && row.verdict === "pass")).toHaveLength(3);
    expect(rows.filter((row) => row.scored)).toHaveLength(3);
  });

  it("never shows a pass for an instrument that has not run", () => {
    const rows = rowsFor({ overflow: [], safeArea: null });
    for (const id of ["overflow", "safeArea"]) {
      expect(row(rows, id).verdict).toBe("unmeasured");
    }
    expect(rows.filter((row) => row.scored && row.verdict === "pass")).toHaveLength(1);
  });

  /**
   * The P3 acceptance rule: a pass is only earned by a present, plausible
   * measurement. Each case below removes the backing measurement while leaving
   * every other fact healthy, and asserts the row drops out of "pass".
   */
  it("withholds every pass whose backing measurement is missing", () => {
    const cases: Array<{ id: string; overrides: Partial<ContextFacts> }> = [
      {
        id: "overflow",
        overrides: { overflow: [{ width: 390, scrollWidth: 390 }] },
      },
      {
        id: "overflow",
        overrides: {
          overflow: [
            { width: 390, scrollWidth: 390 },
            { width: 834, scrollWidth: 834 },
          ],
        },
      },
      { id: "safeArea", overrides: { safeArea: null } },
      {
        id: "safeArea",
        overrides: {
          safeArea: { on: true, top: 54, gap: 22, height: 0, safeTop: 54, safeBottom: 22 },
        },
      },
      {
        id: "safeArea",
        overrides: {
          safeArea: { on: false, top: 54, gap: 22, height: 844, safeTop: 54, safeBottom: 22 },
        },
      },
      {
        id: "safeArea",
        overrides: {
          safeArea: { on: true, top: 54, gap: null, height: 844, safeTop: 54, safeBottom: 22 },
        },
      },
      {
        id: "safeArea",
        overrides: {
          safeArea: { on: true, top: null, gap: 22, height: 844, safeTop: 54, safeBottom: 22 },
        },
      },
      {
        id: "slot",
        overrides: {
          slot: {
            label: "Open region",
            role: undefined,
            accepts: [],
            compatible: true,
            roleMatch: "undeclared",
            box: { w: 400, h: 40 },
          },
        },
      },
    ];

    for (const testCase of cases) {
      const rows = rowsFor(testCase.overrides);
      expect(
        row(rows, testCase.id).verdict,
        `${testCase.id} ${JSON.stringify(testCase.overrides)}`,
      ).not.toBe("pass");
    }
  });

  it("derives overflow from the measured scroll width", () => {
    const rows = rowsFor({
      overflow: REFERENCE_WIDTHS.map((width) => ({
        width,
        scrollWidth: width === 390 ? width + 8 : width,
      })),
    });
    expect(row(rows, "overflow").verdict).toBe("fail");
    expect(row(rows, "overflow").detail).toContain("390 ✗");

    const unmeasured = rowsFor({
      overflow: REFERENCE_WIDTHS.map((width) => ({ width })),
    });
    expect(row(unmeasured, "overflow").verdict).toBe("unmeasured");
  });

  it("warns when painted content comes closer to an edge than the frame keeps clear", () => {
    const under = { on: true, top: 54, height: 844, safeTop: 54, safeBottom: 22 };
    expect(row(rowsFor({ safeArea: { ...under, gap: 4 } }), "safeArea").verdict).toBe("warn");
    expect(row(rowsFor({ safeArea: { ...under, gap: 22, top: 30 } }), "safeArea").verdict).toBe(
      "warn",
    );
  });

  it("warns instead of passing an open slot that declares no accepted kinds", () => {
    const open = rowsFor({
      slot: {
        label: "Open region",
        role: "metric",
        accepts: [],
        compatible: true,
        roleMatch: "role-only",
        box: { w: 400, h: 40 },
      },
    });
    expect(row(open, "slot")).toMatchObject({ verdict: "warn" });
    expect(row(open, "slot").detail).toContain("anything");

    const unroled = rowsFor({
      slot: {
        label: "Untyped",
        role: undefined,
        accepts: ["metric"],
        compatible: true,
        roleMatch: "undeclared",
        box: { w: 400, h: 40 },
      },
    });
    expect(row(unroled, "slot").verdict).toBe("warn");
  });

  it("fails when the page declares no slot at all", () => {
    const rows = rowsFor({ slot: undefined });
    expect(row(rows, "slot")).toMatchObject({ verdict: "fail" });
    expect(row(rows, "slot").detail).toContain("no component slot");
  });

  it("warns when the slot does not declare the component's kind", () => {
    const rows = rowsFor({
      slot: {
        label: "Header action",
        role: "action",
        accepts: ["button"],
        compatible: false,
        roleMatch: "mismatch",
        box: { w: 140, h: 44 },
      },
    });
    expect(row(rows, "slot").verdict).toBe("warn");
    expect(row(rows, "slot").detail).toContain("button");
  });

  it("warns when a slot accepts the kind but does not name it as its role", () => {
    const rows = rowsFor({
      slot: {
        label: "Live component",
        role: "chart",
        accepts: ["card"],
        compatible: true,
        roleMatch: "accepted",
        box: { w: 1128, h: 112 },
      },
    });
    expect(row(rows, "slot")).toMatchObject({ verdict: "warn" });
    expect(row(rows, "slot").detail).toContain("accepts metric by kind");
  });

  it("groups placement, page health and human judgement apart from component fit", () => {
    const rows = rowsFor();
    expect(row(rows, "slot").group).toBe("placement");
    expect(row(rows, "overflow").group).toBe("page");
    expect(row(rows, "safeArea").group).toBe("page");
    expect(row(rows, "squint").group).toBe("human");
    expect(rows.some((entry) => entry.group === "fit")).toBe(false);
  });

  it("fails overflow when any reference width overflows", () => {
    const rows = rowsFor({
      overflow: REFERENCE_WIDTHS.map((width) => ({
        width,
        scrollWidth: width === 390 ? width + 4 : width,
      })),
    });
    expect(row(rows, "overflow").verdict).toBe("fail");
    expect(row(rows, "overflow").detail).toContain("390 ✗");
  });

  it("keeps the squint preview unmeasured whether blur is on or off", () => {
    for (const on of [false, true]) {
      const rows = rowsFor({ squint: { on } });
      expect(row(rows, "squint")).toMatchObject({ verdict: "unmeasured", scored: false });
      expect(row(rows, "squint").detail.length).toBeGreaterThan(0);
    }
    expect(
      rowsFor({ squint: { on: true } })
        .filter((row) => row.scored)
        .some((entry) => entry.id === "squint"),
    ).toBe(false);
    expect(
      rowsFor({ squint: { on: true } }).filter((row) => row.scored && row.verdict === "pass"),
    ).toHaveLength(3);
  });

  it("emits only the page-level checks; component fit is the harness's", () => {
    const rows = rowsFor();
    for (const entry of rows) {
      expect(["pass", "fail", "warn", "unmeasured"]).toContain(entry.verdict);
    }
    expect(rows.map((entry) => entry.id)).toEqual(ROW_IDS);
  });
});

describe("check summaries", () => {
  const rows: ContextCheckRow[] = [
    { id: "a", label: "a", detail: "", verdict: "pass", scored: true, group: "fit" },
    { id: "b", label: "b", detail: "", verdict: "warn", scored: true, group: "fit" },
    { id: "c", label: "c", detail: "", verdict: "na", scored: true, group: "fit" },
    { id: "d", label: "d", detail: "", verdict: "unmeasured", scored: true, group: "fit" },
    { id: "e", label: "e", detail: "", verdict: "unmeasured", scored: false, group: "info" },
    { id: "f", label: "f", detail: "", verdict: "fail", scored: true, group: "page" },
    { id: "g", label: "g", detail: "", verdict: "warn", scored: true, group: "page" },
  ];

  it("leaves not-applicable and unscored rows out of the fit counts", () => {
    expect(summarizeCheckRows(rows, "fit")).toEqual({ pass: 1, warn: 1, fail: 0, unmeasured: 1 });
  });

  it("answers the page-issue question once for the header and the disclosure", () => {
    expect(issueCount(rows, "page")).toBe(2);
    expect(issueCount(rows, "fit")).toBe(1);
    expect(issueCount([], "page")).toBe(0);
  });
});
