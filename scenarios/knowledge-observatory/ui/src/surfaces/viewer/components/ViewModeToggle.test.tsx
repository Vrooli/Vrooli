import { describe, it, expect, vi } from "vitest";
import { screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "../../../test-utils";
import { ViewModeToggle } from "./ViewModeToggle";

describe("ViewModeToggle", () => {
  it("calls onChange with selected mode", () => {
    const onChange = vi.fn();
    renderWithProviders(<ViewModeToggle mode="code" onChange={onChange} />);
    fireEvent.click(screen.getByRole("button", { name: /Preview/i }));
    expect(onChange).toHaveBeenCalledWith("preview");
  });
});
