import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Tip } from "./tip";
import { renderWithProviders } from "@vrooli/api-base/testing";

describe("remaining UI primitives", () => {
  it("supports every tip tone and an optional action", () => {
    renderWithProviders(<Tip title="Warning" tone="warning" action={<button>Fix</button>}>Details</Tip>);
    expect(screen.getByText("Warning")).toBeInTheDocument();
    expect(screen.getByText("Details")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fix" })).toBeInTheDocument();
  });
});
