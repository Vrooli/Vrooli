import { describe, expect, it } from "vitest";

import { buildPairApprovalCommand } from "./commands";

describe("buildPairApprovalCommand", () => {
  it("renders the exact owner approval command with preset and words", () => {
    expect(
      buildPairApprovalCommand("req-1", ["amber", "orbit", "cedar"], "full-control"),
    ).toBe(
      "vrooli-bridge pair approve req-1 --preset full-control --confirm amber --confirm orbit --confirm cedar",
    );
  });

  it("withholds a command without explicit access and three words", () => {
    expect(buildPairApprovalCommand("req-1", ["one", "two", "three"], "")).toBe("");
    expect(buildPairApprovalCommand("req-1", ["one", "two"], "inventory")).toBe("");
    expect(buildPairApprovalCommand("req-1", ["one", "", "three"], "inventory")).toBe("");
  });

  it("quotes values that are not shell-safe", () => {
    expect(buildPairApprovalCommand("req one", ["one", "two", "three"], "operate")).toBe(
      "vrooli-bridge pair approve 'req one' --preset operate --confirm one --confirm two --confirm three",
    );
  });
});
