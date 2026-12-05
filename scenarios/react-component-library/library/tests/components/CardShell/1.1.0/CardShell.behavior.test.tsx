import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { CardShell } from "@vrooli/react-component-library/CardShell/1.1.0";

const card = () => screen.getByTestId("data-display.card-shell");

describe("CardShell", () => {
  it("shows the selection rail only in selection mode", () => {
    const { rerender } = render(<CardShell selection={{ selectionMode: false, selected: false }}>content</CardShell>);
    expect(screen.queryByLabelText("Select row")).toBeNull();
    rerender(<CardShell selection={{ selectionMode: true, selected: false }}>content</CardShell>);
    expect(screen.getByLabelText("Select row")).toBeTruthy();
  });

  it("names the selection control with the row's label", () => {
    render(<CardShell selectLabel="Select Alpha" selection={{ selectionMode: true, selected: true }}>content</CardShell>);
    expect(screen.getByRole("checkbox", { name: "Select Alpha" })).toBeChecked();
  });

  it("is not a widget when it holds controls, so nothing nests inside an interactive role", () => {
    render(
      <CardShell
        isCursor
        selection={{ selectionMode: true, selected: true }}
        actionsSlot={<button type="button">More</button>}
      >
        content
      </CardShell>,
    );
    for (const attribute of ["role", "tabindex", "aria-pressed", "aria-selected", "aria-disabled"]) {
      expect(card()).not.toHaveAttribute(attribute);
    }
    expect(card()).toHaveAttribute("data-selected", "true");
    expect(card()).toHaveAttribute("data-cursor", "true");
    expect(screen.getByRole("checkbox")).toBeTruthy();
    expect(screen.getByRole("button", { name: "More" })).toBeTruthy();
  });

  it("renders disabled reasons, disables the checkbox and keeps cursor state independent", () => {
    const toggle = vi.fn();
    render(
      <CardShell isCursor selection={{ selectionMode: true, selected: false, disabled: true, disabledReason: "Limit reached", onToggleSelect: toggle }}>
        content
      </CardShell>,
    );
    expect(screen.getByText("Limit reached")).toBeTruthy();
    expect(card()).toHaveAttribute("data-cursor", "true");
    expect(card()).toHaveAttribute("data-disabled", "true");
    expect(screen.getByRole("checkbox")).toBeDisabled();
    fireEvent.click(card());
    expect(toggle).not.toHaveBeenCalled();
  });

  it("toggles selection from the checkbox and from a click on the card, never opening the row", () => {
    const toggle = vi.fn();
    const press = vi.fn();
    render(<CardShell selection={{ selectionMode: true, selected: false, onToggleSelect: toggle }} onPress={press}>content</CardShell>);
    fireEvent.click(screen.getByRole("checkbox"));
    expect(toggle).toHaveBeenCalledTimes(1);
    fireEvent.click(card());
    expect(toggle).toHaveBeenCalledTimes(2);
    expect(press).not.toHaveBeenCalled();
  });

  it("is one button when it is only pressable, and presses from the keyboard", () => {
    const press = vi.fn();
    render(<CardShell onPress={press}>content</CardShell>);
    const button = screen.getByRole("button");
    expect(button).toHaveAttribute("tabindex", "0");
    fireEvent.keyDown(button, { key: "Enter" });
    fireEvent.keyDown(button, { key: " " });
    fireEvent.click(button);
    expect(press).toHaveBeenCalledTimes(3);
  });

  it("is not a button when a collection owns the row (interactive off)", () => {
    const press = vi.fn();
    render(<CardShell interactive={false} onPress={press}>content</CardShell>);
    expect(screen.queryByRole("button")).toBeNull();
    fireEvent.click(card());
    expect(press).not.toHaveBeenCalled();
  });
});
