import { describe, expect, it } from "vitest";

import { isWorkspaceRouteHref, resolveWorkspaceRoutePage } from "./workspaceRouteNavigation";

describe("workspace route navigation", () => {
  it("allows only root-relative, same-workspace links", () => {
    expect(isWorkspaceRouteHref("/settings?tab=profile")).toBe(true);
    for (const value of [
      "https://example.test/settings",
      "//example.test/settings",
      "javascript:alert(1)",
      "\\\\example.test",
      "/bad\npath",
    ]) {
      expect(isWorkspaceRouteHref(value)).toBe(false);
    }
  });

  it("matches an existing page by path and query while ignoring fragments", () => {
    const pages = [
      { id: "home", route: "/" },
      { id: "settings", route: "/settings?tab=profile" },
    ];
    expect(resolveWorkspaceRoutePage(pages, "/settings?tab=profile#security")?.id).toBe("settings");
    expect(resolveWorkspaceRoutePage(pages, "/missing")).toBeUndefined();
    expect(resolveWorkspaceRoutePage(pages, "https://example.test/settings")).toBeUndefined();
  });
});
