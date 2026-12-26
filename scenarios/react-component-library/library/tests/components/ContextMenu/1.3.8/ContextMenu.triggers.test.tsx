import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ContextMenu } from "@vrooli/react-component-library/ContextMenu/1.3.8";

const items = [{ id: "open", label: "Open", onSelect: vi.fn() }];

describe("ContextMenu trigger semantics", () => {
  it("does not claim a popup on a surface that only opens from a secondary press", () => {
    render(
      <ContextMenu title="Actions" closeLabel="Close" items={items}>
        <div data-testid="surface">Rows</div>
      </ContextMenu>,
    );
    const surface = screen.getByTestId("surface");
    expect(surface).not.toHaveAttribute("aria-haspopup");
    expect(surface).not.toHaveAttribute("aria-expanded");
    fireEvent.contextMenu(surface, { clientX: 10, clientY: 10 });
    expect(screen.getByRole("menu", { hidden: true })).toBeTruthy();
    expect(surface).not.toHaveAttribute("aria-expanded");
  });

  it("announces a popup and its state on an anchor trigger", () => {
    render(
      <ContextMenu title="Actions" closeLabel="Close" items={items} triggers={["anchor"]}>
        <button type="button">More</button>
      </ContextMenu>,
    );
    const button = screen.getByRole("button", { name: "More" });
    expect(button).toHaveAttribute("aria-haspopup", "menu");
    expect(button).toHaveAttribute("aria-expanded", "false");
  });
});
