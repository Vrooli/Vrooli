import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { UNAVAILABLE_ROLLUP, UNCHECKED_ROLLUP } from "../component/fixtureEvidence";
import type { FixtureChecks } from "../component/fixtureChecks";
import type { ComponentTestReport } from "../../api/componentTests";
import type { WorkbenchStory } from "../data";
import { DEFAULT_ENVIRONMENT } from "../component/previewEnvironment";
import { useComponentPageEvidence } from "./useComponentPageEvidence";

const story = { id: "default", name: "Default" } as WorkbenchStory;

const reading = (verdict: "pass" | "fail"): FixtureChecks => ({
  reading: "natural",
  subject: { width: 10, height: 10 },
  typography: null,
  environment: null,
  verdict: null,
  checks: [{ id: "size", verdict, reason: "", value: {} }],
});

function render(partial: string[] = [], testReports: ComponentTestReport[] = []) {
  let renders = 0;
  const hook = renderHook(() => {
    renders += 1;
    return useComponentPageEvidence({
      mode: "fixtures",
      assetId: "asset-1",
      version: "1.0.0",
      stories: [story],
      selectedStory: story,
      contextReport: null,
      experience: undefined,
      testReports,
      partial,
      environment: DEFAULT_ENVIRONMENT,
    });
  });
  return { hook, renders: () => renders };
}

describe("useComponentPageEvidence", () => {
  it("does not re-render the page when a frame repeats an unchanged reading", () => {
    const { hook, renders } = render();
    act(() => hook.result.current.recordFixtureChecks("default", reading("pass")));
    const afterFirst = renders();

    act(() => hook.result.current.recordFixtureChecks("default", reading("pass")));
    expect(renders()).toBe(afterFirst);

    act(() => hook.result.current.recordFixtureChecks("default", reading("fail")));
    expect(renders()).toBe(afterFirst + 1);
    expect(hook.result.current.fitSummary).toMatchObject({ fail: 1, pass: 0 });
  });

  it("hands the bench the selected fixture's undersized target boxes", () => {
    const { hook } = render();
    expect(hook.result.current.selectedTargets).toEqual([]);
    const withTargets: FixtureChecks = {
      ...reading("pass"),
      checks: [
        {
          id: "touch",
          verdict: "warn",
          reason: "",
          value: { targets: [{ x: 1, y: 2, width: 20, height: 20 }] },
        },
      ],
    };
    act(() => hook.result.current.recordFixtureChecks("default", withTargets));
    expect(hook.result.current.selectedTargets).toEqual([{ x: 1, y: 2, width: 20, height: 20 }]);
  });

  it("reads a failed test or contract fetch as unavailable, not as nothing there", () => {
    expect(render().hook.result.current.rollup).toBe(UNCHECKED_ROLLUP);
    const failed = render(["tests", "experience"]).hook.result.current;
    expect(failed.rollup).toBe(UNAVAILABLE_ROLLUP);
    expect(failed.contract.status).toBe("unavailable");
  });

  it("adds the last test's per-width rows for the selected fixture without touching the live fit summary", () => {
    const row = (width?: number, clip = "pass") => ({
      stage: "fixture_checks",
      assetLibraryId: "lib:Card",
      version: "1.0.0",
      subject: "default",
      verdict: "passed",
      message: "",
      remediation: "",
      evidence: [
        {
          kind: "fixture-checks",
          json: JSON.stringify({
            fixtureChecks: {
              schema: "rcl-fixture-checks/v2",
              reading: width ? "width" : "natural",
              subject: { width: 10, height: 10 },
              typography: null,
              environment: { theme: "dark", dir: "ltr", motion: "normal", textScale: 1, width },
              checks: [{ id: "clip", verdict: clip }],
            },
          }),
        },
      ],
    });
    const report = {
      id: "r1",
      rootLibraryId: "lib:Card",
      rootVersion: "1.0.0",
      includeClosure: false,
      verdict: "passed",
      createdAt: "2026-11-26T10:00:00Z",
      results: [row(undefined), row(320, "fail")],
    } as ComponentTestReport;

    const { hook } = render([], [report]);
    act(() => hook.result.current.recordFixtureChecks("default", reading("pass")));

    const rows = hook.result.current.activeRows;
    expect(rows.filter((entry) => entry.group === "responsive")).toHaveLength(1);
    expect(rows.find((entry) => entry.group === "responsive")?.verdict).toBe("fail");
    // The live reading is all pass, and a width failure is not part of it.
    expect(hook.result.current.fitSummary).toMatchObject({ fail: 0, pass: 1 });
  });
});
