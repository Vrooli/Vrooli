import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../../test-utils";
import { Spinner } from "@vrooli/react-component-library/Spinner/1";

describe("released Spinner contract", () => {
  it("announces loading and accepts caller sizing and attributes", () => {
    renderWithProviders(<Spinner label="Loading campaigns" className="h-12 w-12" id="campaign-spinner" />);
    const spinner = screen.getByRole("status", { name: "Loading campaigns" });

    expect(spinner).toHaveClass("h-12", "w-12");
    expect(spinner).toHaveAttribute("id", "campaign-spinner");
  });
});
