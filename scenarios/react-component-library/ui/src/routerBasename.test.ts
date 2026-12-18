import { describe, expect, it } from "vitest";
import { resolveRouterBasename } from "./routerBasename";

const proxyInfo = {
  appId: "react-component-library",
  targetScenario: "react-component-library",
  primary: { path: "/apps/react-component-library/proxy" },
};

describe("resolveRouterBasename", () => {
  it("uses the owning App Monitor proxy prefix for deep routes", () => {
    expect(resolveRouterBasename(
      "/apps/react-component-library/proxy/design",
      proxyInfo,
    )).toBe("/apps/react-component-library/proxy");
  });

  it("keeps standalone and unrelated proxy paths at the configured base", () => {
    expect(resolveRouterBasename("/design", null)).toBe("/");
    expect(resolveRouterBasename(
      "/apps/personal-planner/proxy/plan",
      proxyInfo,
    )).toBe("/");
    expect(resolveRouterBasename(
      "/apps/react-component-library/proxy/design",
      { ...proxyInfo, targetScenario: "personal-planner" },
    )).toBe("/");
  });

  it("normalizes Vite's relative base for standalone deployment", () => {
    expect(resolveRouterBasename("/design", null, "./")).toBe("/");
    expect(resolveRouterBasename("/design", null, "/hosted/rcl/")).toBe("/hosted/rcl");
  });
});
