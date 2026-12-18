import { describe, expect, it } from "vitest";

describe("onboarding design tokens", () => {
  it("defines canonical roles for light and dark themes", () => {
    const roles = ["--color-surface", "--color-foreground", "--color-primary", "--color-danger", "--color-warning", "--glow-primary", "--color-danger-subtle"];
    const styles = getComputedStyle(document.documentElement);
    for (const role of roles) expect(styles.getPropertyValue(role).trim()).not.toBe("");
  });

  it("keeps the surface role in both themes", () => {
    const surface = () => getComputedStyle(document.documentElement).getPropertyValue("--color-surface").trim();
    document.documentElement.setAttribute("data-theme", "light");
    expect(surface()).not.toBe("");
    document.documentElement.setAttribute("data-theme", "dark");
    expect(surface()).not.toBe("");
  });
});
