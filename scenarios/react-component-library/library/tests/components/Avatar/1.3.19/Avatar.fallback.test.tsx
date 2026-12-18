import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Avatar } from "@vrooli/react-component-library/Avatar/1.3.19";

describe("Avatar fallback initials", () => {
  it("renders initials and colours them with the text-safe primary token", () => {
    render(<Avatar name="Maya Chen" />);
    expect(screen.getByText("MC")).toBeTruthy();
    const css = Array.from(document.querySelectorAll("style")).map((node) => node.textContent ?? "").join("\n");
    expect(css).toMatch(/\[data-rcl-avatar-fallback\] \{[^}]*color: var\(--color-primary-text\)/);
    expect(css).not.toMatch(/\[data-rcl-avatar-fallback\] \{[^}]*[^-]color: var\(--color-primary\);/);
  });
});
