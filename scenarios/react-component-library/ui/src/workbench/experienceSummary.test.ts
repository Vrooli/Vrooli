import { describe, expect, it } from "vitest";

import { translateStub as t } from "../test-utils";
import type { ComponentExperience, ComponentExperienceEvidence } from "../api/components";
import {
  contractLine,
  evidenceStatusCopy,
  claimVerdicts,
  evidenceStatusFor,
  summarizeExperience,
} from "./experienceSummary";

function experience(overrides: Partial<ComponentExperience> = {}): ComponentExperience {
  return {
    componentId: "cmp",
    libraryId: "react-component-library:Card",
    version: "1.0.0",
    contractId: "card",
    title: "Card",
    purpose: "",
    states: [{ id: "default", exampleName: "default", description: "" }],
    claims: [
      {
        id: "present",
        type: "element-present",
        statement: "Card is present.",
        tier: "machine",
        states: ["default"],
      },
    ],
    evidence: [],
    evidenceStatus: "covered",
    evidenceMessage: "",
    ...overrides,
  };
}

function capture(
  overrides: Partial<ComponentExperienceEvidence> = {},
): ComponentExperienceEvidence {
  return {
    claimId: "present",
    verdict: "passed",
    stateId: "default",
    exampleName: "default",
    captureRef: "",
    checkedAt: "2026-11-22T10:00:00Z",
    capturedVersion: "1.0.0",
    message: "",
    viewport: "phone",
    viewportWidth: 390,
    viewportHeight: 844,
    ...overrides,
  };
}

describe("summarizeExperience", () => {
  it("does not count a skipped capture as state coverage", () => {
    const summary = summarizeExperience(
      experience({
        evidenceStatus: "unmeasured",
        evidence: [capture({ verdict: "skipped", message: "capture unavailable" })],
      }),
    );
    expect(summary.stateCoverage).toMatchObject({
      total: 1,
      status: "no-passing-capture",
      captures: 1,
      message: "capture unavailable",
    });
    expect(summary.status).toBe("no-passing-capture");
  });

  it("treats a passed past-tense capture as real coverage", () => {
    const summary = summarizeExperience(experience({ evidence: [capture()] }));
    expect(summary.stateCoverage?.status).toBe("covered");
  });

  it("distinguishes partial coverage from complete coverage", () => {
    const partial = summarizeExperience(
      experience({
        states: [
          { id: "default", exampleName: "default", description: "" },
          { id: "empty", exampleName: "empty", description: "" },
        ],
        evidenceStatus: "partial",
        evidence: [capture()],
      }),
    );
    expect(partial.stateCoverage).toMatchObject({
      total: 2,
      status: "partial",
      captures: 1,
    });
  });

  it("maps the backend status instead of recomputing coverage from the rows", () => {
    // The rows would cover the state, but the backend, which owns the rule, says stale.
    const summary = summarizeExperience(
      experience({ evidenceStatus: "stale", evidence: [capture()] }),
    );
    expect(summary.status).toBe("stale");
  });

  it("never reads a status it does not know as coverage", () => {
    expect(evidenceStatusFor(experience({ evidenceStatus: "available" }))).toBe("no-capture");
    expect(
      evidenceStatusFor(experience({ evidenceStatus: "available", evidence: [capture()] })),
    ).toBe("no-passing-capture");
  });

  it("tells nothing captured from captured but not passing when the backend says unmeasured", () => {
    expect(evidenceStatusFor(experience({ evidenceStatus: "unmeasured" }))).toBe("no-capture");
    expect(
      evidenceStatusFor(
        experience({ evidenceStatus: "unmeasured", evidence: [capture({ verdict: "skipped" })] }),
      ),
    ).toBe("no-passing-capture");
  });

  it("stays truthful when the manager is unavailable", () => {
    const summary = summarizeExperience(
      experience({ evidenceStatus: "unavailable", evidence: [] }),
    );
    expect(summary.status).toBe("unavailable");
    expect(evidenceStatusFor(undefined)).toBe("not-configured");
  });

  it("does not invent coverage for a contract without states", () => {
    const summary = summarizeExperience(
      experience({ states: [], claims: [], evidenceStatus: "unmeasured" }),
    );
    expect(summary.stateCoverage).toBeNull();
    expect(summary.status).toBe("no-capture");
  });

  it("names a contract with no captures at all", () => {
    expect(summarizeExperience(experience({ evidenceStatus: "unmeasured" })).status).toBe(
      "no-capture",
    );
  });

  it("reports a capture from another version as stale and does not count it", () => {
    const summary = summarizeExperience(
      experience({
        version: "1.3.1",
        evidenceStatus: "stale",
        evidence: [capture({ capturedVersion: "1.3.0" })],
      }),
    );
    expect(summary.status).toBe("stale");
    expect(summary.stateCoverage).toMatchObject({ capturedVersion: "1.3.0" });
  });

  it("never counts a capture that recorded no version toward coverage", () => {
    const summary = summarizeExperience(
      experience({
        version: "1.3.1",
        evidenceStatus: "unmeasured",
        evidence: [capture({ capturedVersion: "" })],
      }),
    );
    expect(summary.status).toBe("no-passing-capture");
  });

  it("is unavailable, not absent, when the contract could not be loaded", () => {
    expect(summarizeExperience(undefined, { fetchFailed: true }).status).toBe("unavailable");
  });
});

describe("claimVerdicts", () => {
  it("reads only captures taken on the contract's version", () => {
    const claim = (id: string) => ({
      id,
      type: "element-present",
      statement: id,
      tier: "machine",
      states: ["default"],
    });
    const verdicts = claimVerdicts(
      experience({
        version: "1.3.1",
        claims: [claim("current"), claim("old"), claim("unversioned"), claim("none")],
        evidence: [
          capture({ claimId: "current", capturedVersion: "1.3.1" }),
          capture({ claimId: "old", capturedVersion: "1.3.0" }),
          capture({ claimId: "unversioned", capturedVersion: "" }),
        ],
      }),
    );
    expect(verdicts).toEqual({
      current: "pass",
      old: "unmeasured",
      unversioned: "unmeasured",
      none: "unmeasured",
    });
  });

  it("takes the worst current capture so a passing sibling cannot hide a failure", () => {
    const verdicts = claimVerdicts(
      experience({
        evidence: [capture({ verdict: "passed" }), capture({ verdict: "failed", stateId: "x" })],
      }),
    );
    expect(verdicts.present).toBe("fail");
  });
});

describe("evidence status vocabulary", () => {
  it("names every status once", () => {
    const labels = (
      [
        "covered",
        "partial",
        "stale",
        "no-passing-capture",
        "no-capture",
        "unavailable",
        "not-configured",
      ] as const
    ).map((status) => evidenceStatusCopy(status, t));
    expect(labels).toEqual([
      "Covered",
      "Partial",
      "Stale",
      "No passing capture",
      "No capture",
      "Unavailable",
      "No contract",
    ]);
  });
});

describe("contractLine", () => {
  it("states coverage and the version it was captured on", () => {
    const summary = summarizeExperience(
      experience({ version: "1.3.0", evidence: [capture({ capturedVersion: "1.3.0" })] }),
    );
    expect(contractLine(summary, t)).toBe("Contract: all states covered · captured on v1.3.0");
  });

  it("says stale with the version that was captured", () => {
    const summary = summarizeExperience(
      experience({
        version: "1.3.1",
        evidenceStatus: "stale",
        evidence: [capture({ capturedVersion: "1.3.0" })],
      }),
    );
    expect(contractLine(summary, t)).toBe("Contract: Stale · captured on v1.3.0");
  });

  it("names a partial contract with its count", () => {
    const summary = summarizeExperience(
      experience({
        states: [
          { id: "default", exampleName: "default", description: "" },
          { id: "empty", exampleName: "empty", description: "" },
        ],
        evidenceStatus: "partial",
        evidence: [capture()],
      }),
    );
    expect(contractLine(summary, t)).toBe("Contract: Partial · captured on v1.0.0");
  });

  it("says the version is unknown when the newest capture recorded none", () => {
    const summary = summarizeExperience(
      experience({
        evidenceStatus: "unmeasured",
        evidence: [capture({ capturedVersion: "" })],
      }),
    );
    expect(contractLine(summary, t)).toBe("Contract: No passing capture · version unknown");
  });

  it("says plainly when there is no contract", () => {
    expect(contractLine(summarizeExperience(undefined), t)).toBe("No experience contract");
  });
});
