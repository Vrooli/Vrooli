import { describe, expect, it } from "vitest";
import { isMobileLayout, sidePaneOverlay } from "../lib/layout";

describe("mobile layout", () => {
  it("keeps the mobile chrome on a rotated phone", () => {
    expect(isMobileLayout(844, 390, true)).toBe(true);
    expect(isMobileLayout(1024, 768, true)).toBe(false);
    expect(isMobileLayout(390, 844, false)).toBe(true);
  });

  it("splits the side pane beside the main pane on a phone landscape", () => {
    expect(sidePaneOverlay(true, 390)).toBe(true);
    expect(sidePaneOverlay(true, 844)).toBe(false);
    expect(sidePaneOverlay(false, 1200)).toBe(false);
  });
});
