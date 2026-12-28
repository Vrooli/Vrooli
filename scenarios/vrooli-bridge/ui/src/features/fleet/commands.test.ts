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

  it("quotes values that are not shell-safe", () => {
    expect(buildPairApprovalCommand("req one", ["two"], "operate")).toBe(
      "vrooli-bridge pair approve 'req one' --preset operate --confirm two",
    );
  });
});
