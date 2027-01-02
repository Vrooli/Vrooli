import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../../test-utils";
import { Alert } from "@vrooli/react-component-library/Alert/1";

describe("released Alert contract", () => {
  it("gives danger messages an assertive alert role and links their description", () => {
    renderWithProviders(<Alert tone="danger" title="Failed to load" description="The service is unavailable." />);
    const alert = screen.getByRole("alert");

    expect(screen.getByText("Failed to load")).toBeInTheDocument();
    expect(alert).toHaveAccessibleDescription("The service is unavailable.");
    expect(alert).toHaveAttribute("aria-live", "assertive");
  });

  it("uses a polite status role for non-danger messages", () => {
    renderWithProviders(<Alert tone="warning" title="Attention" description="Review the details." />);
    const alert = screen.getByRole("status");

    expect(screen.getByText("Attention")).toBeInTheDocument();
    expect(alert).toHaveAccessibleDescription("Review the details.");
    expect(alert).toHaveAttribute("aria-live", "polite");
  });
});
