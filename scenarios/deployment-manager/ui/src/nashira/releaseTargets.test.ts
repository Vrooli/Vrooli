import { expect, it } from "vitest";
import type { Build } from "./builds";
import { canPrepare, matchTarget, reviewedDownloads } from "./releaseTargets";

const run: Build = {
  id: "job",
  scenario: "demo",
  version: "1.2.3",
  commit: "abc",
  started_at: "now",
  devices: {},
  gaps: [],
  platforms: ["linux", "macos", "ios"],
  tracks: [
    {
      id: "linux",
      name: "Linux",
      owner: "builder",
      target: "linux-amd64",
      steps: [],
      state: "completed",
      artifacts: [{ path: "demo.AppImage", bytes: 1, sha256: "a".repeat(64) }],
    },
    {
      id: "macos",
      name: "Mac",
      owner: "builder",
      target: "mac-arm64",
      steps: [],
      state: "completed",
      artifacts: [{ path: "demo.dmg", bytes: 1, sha256: "b".repeat(64) }],
    },
  ],
};

it("requires the matching package architecture on the candidate and receipt", () => {
  expect(matchTarget(run, "linux", "linux-x64")).toBe(true);
  expect(matchTarget(run, "macos", "darwin-arm64")).toBe(true);
  expect(matchTarget(run, "macos", "darwin-x64")).toBe(false);
  expect(matchTarget(run, "linux", "linux-arm64")).toBe(false);
  expect(matchTarget(run, "linux", "linux-invalid")).toBe(false);
  expect(matchTarget(run, "ios", "darwin-arm64")).toBe(false);
  expect(canPrepare(run)).toBe(false);
  expect(canPrepare({ ...run, platforms: ["linux"] })).toBe(true);
});
it("rejects missing, foreign, mobile and repeated publication scopes", () => {
  expect(reviewedDownloads(run, ["linux"])).toEqual(["linux"]);
  for (const scope of [[], ["windows"], ["linux", "linux"], ["ios"]])
    expect(() => reviewedDownloads(run, scope)).toThrow();
});
