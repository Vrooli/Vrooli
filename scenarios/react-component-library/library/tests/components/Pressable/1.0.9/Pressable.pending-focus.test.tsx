import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Pressable } from "@vrooli/react-component-library/Pressable/1";

describe("Pressable 1.0.9 pending focus contract", () => {
  it("retains keyboard focus while blocking repeat activation", () => {
    const onClick = vi.fn();
    render(
      <Pressable pending retainFocusWhilePending onClick={onClick}>
        Queue changes
      </Pressable>,
    );

    const button = screen.getByRole("button", { name: "Working…" });
    button.focus();

    expect(button).toHaveFocus();
    expect(button).not.toBeDisabled();
    expect(button).toHaveAttribute("aria-disabled", "true");
    expect(button).toHaveAttribute("aria-busy", "true");

    fireEvent.click(button);

    expect(button).toHaveFocus();
    expect(onClick).not.toHaveBeenCalled();
  });
});
