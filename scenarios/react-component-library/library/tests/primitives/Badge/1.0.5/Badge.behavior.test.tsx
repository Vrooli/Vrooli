import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Badge, type BadgeVariant } from "../../../../primitives/Badge/versions/1.0.5/Badge";

const badgeCss = readFileSync(resolve(process.cwd(), "../library/primitives/Badge/versions/1.0.5/Badge.css"), "utf8");

const variants: BadgeVariant[] = [
  "neutral", "default", "secondary", "primary", "info", "success", "warning", "danger",
  "destructive", "error", "outline", "staged", "unstaged", "untracked", "conflict", "active", "paused", "ghost",
];

describe("Badge shared contract", () => {
  it("maps every consumer variant through the shared data contract", () => {
    variants.forEach((variant) => {
      const { unmount } = renderWithProviders(<Badge variant={variant}>{variant}</Badge>);
      expect(screen.getByRole("status", { name: `Status: ${variant}` })).toHaveAttribute("data-appearance");
      unmount();
    });
  });

  it.each(["default", "sm", "lg"] as const)("preserves the %s size", (size) => {
    renderWithProviders(<Badge size={size}>Sized</Badge>);
    expect(screen.getByRole("status")).toHaveAttribute("data-size", size);
  });

  it("keeps semantic colors and applies custom color to foreground, surface, and border", () => {
    const { rerender } = renderWithProviders(<Badge tone="success">Default</Badge>);
    expect(badgeCss).toMatch(/\[data-rcl-badge\]\s*\{\s*color:\s*var\(--badge-fg\);\s*background:\s*var\(--badge-bg\);\s*border-color:\s*var\(--badge-border\);/);
    expect(badgeCss).toMatch(/--badge-fg:\s*color-mix\(in srgb, var\(--badge-custom-color\) 50%, var\(--color-foreground\)\)/);
    expect(badgeCss).toMatch(/\[data-rcl-badge\]\[data-custom-color="true"\]\s*\{[^}]*--badge-bg:\s*color-mix\([^;]*var\(--badge-custom-color\)/);
    expect(badgeCss).toMatch(/\[data-rcl-badge\]\[data-custom-color="true"\]\s*\{[^}]*--badge-border:\s*color-mix\([^;]*var\(--badge-custom-color\)/);

    rerender(<Badge tone="success" color="#6366f1">Custom</Badge>);
    const customBadge = screen.getByRole("status");
    expect(customBadge).toHaveAttribute("data-custom-color", "true");
    expect(customBadge.style.getPropertyValue("--badge-custom-color")).toBe("#6366f1");
  });

  it("exposes click and remove as sibling accessible actions", () => {
    const onClick = vi.fn();
    const onRemove = vi.fn();
    renderWithProviders(<Badge onClick={onClick} onRemove={onRemove}>Label</Badge>);
    const group = screen.getByRole("group");
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(2);
    expect(group.querySelectorAll("button button")).toHaveLength(0);
    fireEvent.click(screen.getByRole("button", { name: "Label" }));
    expect(onClick).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(onRemove).toHaveBeenCalledTimes(1);
    expect(onClick).toHaveBeenCalledTimes(1);
  });
});
