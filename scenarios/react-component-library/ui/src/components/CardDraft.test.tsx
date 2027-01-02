import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { Card } from "../../../library/components/Card/versions/1.4.2-draft.1/Card";

describe("Card draft test selectors", () => {
  afterEach(() => cleanup());

  it("does not assign duplicate test IDs and preserves explicit IDs", () => {
    render(
      <>
        <Card>First</Card>
        <Card>Second</Card>
        <Card data-testid="named-card">Named</Card>
      </>,
    );

    expect(screen.getByText("First").closest("[data-rcl-card]")).not.toHaveAttribute("data-testid");
    expect(screen.getByText("Second").closest("[data-rcl-card]")).not.toHaveAttribute("data-testid");
    expect(screen.getByTestId("named-card")).toHaveTextContent("Named");
  });
});
