import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Badge, type BadgeVariant } from "../../../../primitives/Badge/versions/1.0.4/Badge";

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

  it("keeps tone compatibility and arbitrary dynamic label color", () => {
    renderWithProviders(<Badge tone="success" color="#123456">Dynamic</Badge>);
    expect(screen.getByRole("status")).toHaveAttribute("data-tone", "success");
    expect(screen.getByRole("status").style.getPropertyValue("--badge-custom-color")).toBe("#123456");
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
