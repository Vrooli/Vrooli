/**
 * Card composition test.
 *
 * Primitive content here is intentionally synthetic (no i18n) — we are
 * exercising the structural slot contract, not user-visible copy. We
 * query by testid + role to keep the lint rule against copy-driven
 * queries happy.
 */
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { describe, expect, it } from "vitest";

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1.3.1";

describe("Card", () => {
  it("renders header, title, description, and content slots", () => {
    renderWithProviders(
      <Card data-testid="c">
        <CardHeader data-testid="c-header">
          <CardTitle data-testid="c-title">title-x</CardTitle>
          <CardDescription data-testid="c-desc">desc-x</CardDescription>
        </CardHeader>
        <CardContent data-testid="c-body">body-x</CardContent>
      </Card>,
    );
    expect(screen.getByTestId("c")).toBeInTheDocument();
    expect(screen.getByTestId("c-header")).toBeInTheDocument();
    const title = screen.getByTestId("c-title");
    expect(title.tagName).toBe("H3");
    expect(title).toHaveTextContent("title-x");
    expect(screen.getByTestId("c-desc")).toHaveTextContent("desc-x");
    expect(screen.getByTestId("c-body")).toHaveTextContent("body-x");
    expect(screen.getByTestId("c")).toHaveAttribute("data-rcl-card");
  });

  it("applies token-based surface class", () => {
    renderWithProviders(<Card data-testid="c">x</Card>);
    expect(screen.getByTestId("c")).toHaveAttribute("data-rcl-surface-elevation", "flat");
  });
});
