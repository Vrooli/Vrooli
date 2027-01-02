import { describe, expect, it } from "vitest";
import { resolveDistribution } from "./distribution";

describe("billing declarations", () => {
  it.each([
    { desktop: true },
    { desktop: true, renderer: "web" },
    { desktop: true, renderer: "direct", meta: "apple-store" },
    { desktop: false, renderer: "web", build: "google-play" },
    { desktop: false, meta: "microsoft-store", build: "apple-store" },
    { desktop: false, meta: "" },
    { desktop: false, build: "unreviewed" },
  ])("withdraws new offers for ambiguous packaging %j", input => {
    expect(resolveDistribution(input)).toMatchObject({
      billing: "disabled", phoneAccess: false, installPrompt: false, store: undefined,
    });
  });

  it.each(["apple-store", "google-play", "microsoft-store"])("retains the matching %s manager", channel => {
    const policy = resolveDistribution({ desktop: true, renderer: channel, build: channel });
    expect(policy.billing).toBe("store");
    expect(policy.store?.url).toMatch(/^https:/);
  });

  it("recognizes the unpackaged browser and declared direct desktop", () => {
    expect(resolveDistribution({ desktop: false, meta: "vrooli-packaging-channel" }).channel).toBe("web");
    expect(resolveDistribution({ desktop: true, renderer: "direct" }).billing).toBe("web");
  });
});
