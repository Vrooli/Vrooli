import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { HeaderFallback } from "./HeaderFallback";
import { SectionErrorState } from "./SectionErrorState";

describe("shared error states", () => {
  it("shows header failure details and lets the user retry or navigate", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    const onNavigate = vi.fn();

    renderWithProviders(
      <HeaderFallback
        errorMessage="Header data could not be loaded."
        onRetry={onRetry}
        onNavigate={onNavigate}
      />
    );

    expect(screen.getByRole("banner")).toBeDefined();
    expect(screen.getByRole("heading", { name: "Knowledge Observatory" })).toBeDefined();
    expect(screen.getByText("Header temporarily unavailable.")).toBeDefined();
    expect(screen.getByText("Header data could not be loaded.")).toBeDefined();

    await user.click(screen.getByRole("button", { name: "Retry Header" }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    for (const route of ["dashboard", "search", "graph", "metrics"] as const) {
      await user.click(screen.getByRole("button", { name: new RegExp(`^${route}$`, "i") }));
    }
    expect(onNavigate.mock.calls).toEqual([["dashboard"], ["search"], ["graph"], ["metrics"]]);
  });

  it("presents section failure context and runs the supplied recovery actions", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    const onNavigate = vi.fn();

    renderWithProviders(
      <SectionErrorState
        title="Graph View Unavailable"
        description="The graph view hit an unexpected error. Retry or return to the dashboard."
        errorMessage="Cannot read graph data"
        actions={[
          { label: "Retry Section", onClick: onRetry },
          { label: "Back to Dashboard", onClick: onNavigate, variant: "secondary" },
        ]}
        footer={<a href="/support">Get support</a>}
      />
    );

    expect(screen.getByRole("heading", { level: 2, name: "Graph View Unavailable" })).toBeDefined();
    expect(screen.getByText("The graph view hit an unexpected error. Retry or return to the dashboard.")).toBeDefined();
    expect(screen.getByText("Cannot read graph data")).toBeDefined();
    expect(screen.getByRole("link", { name: "Get support" })).toBeDefined();

    await user.click(screen.getByRole("button", { name: "Retry Section" }));
    await user.click(screen.getByRole("button", { name: "Back to Dashboard" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(onNavigate).toHaveBeenCalledTimes(1);
  });

  it("omits optional error details when none are provided", () => {
    renderWithProviders(
      <SectionErrorState
        title="Search Unavailable"
        description="Search could not be displayed."
        actions={[]}
      />
    );

    expect(screen.getByRole("heading", { name: "Search Unavailable" })).toBeDefined();
    expect(screen.getByText("Search could not be displayed.")).toBeDefined();
    expect(screen.queryByText(/error details/i)).toBeNull();
  });
});
